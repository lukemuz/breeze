package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/lukemuz/breeze/internal/artifacts"
	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/connectors"
	"github.com/lukemuz/luft"
	"github.com/lukemuz/luft/tools/clock"
	"github.com/lukemuz/luft/tools/web"
	"slices"
)

// webToolset returns web_fetch restricted to public addresses.
func (e *Engine) webToolset() luft.Toolset {
	return web.New(web.Config{Transport: e.WebTransport}).Toolset()
}

// buildChatToolset assembles the tools available in chat. Apart from connected
// services, every chat with a model gets the same definitions in the same
// order. A tool that cannot work in this chat says so when it is called.
func (e *Engine) buildChatToolset(sessionID string, s config.Settings, selected ...connectors.Tool) luft.Toolset {
	bindings := []luft.ToolBinding{e.rememberBinding(sessionID)}
	hosted, search := e.webSearch(s)
	if search != nil {
		bindings = append(bindings, *search)
	}
	bindings = append(bindings, e.libraryBindings(sessionID)...)
	bindings = append(bindings, e.briefingBinding(sessionID))
	bindings = append(bindings, e.noteSaveBinding(sessionID), e.conversationBinding(sessionID))
	bindings = append(bindings, e.followBinding(sessionID, s))
	bindings = append(bindings, e.artifactBindings(sessionID)...)
	bindings = append(bindings, e.screenBindings(sessionID)...)
	bindings = append(bindings, e.fileBindings(sessionID)...)

	if c, err := e.chat(context.Background(), sessionID); err == nil && (c.Task == nil || !s.Provider.IsCLI()) {
		bindings = append(bindings, e.taskBinding(sessionID, s))
	}
	// Chats differ in these, so they come last.
	bindings = append(bindings, e.chatMCP(sessionID, s, selected)...)

	toolsets := []luft.Toolset{
		clock.New().Toolset(),
		e.webToolset(),
		luft.Tools(bindings...),
	}

	ts := luft.MustJoin(toolsets...).WithProviderTools(hosted...)

	return ts.Wrap(
		luft.WithPanicRecovery(),
		luft.WithResultLimit(24_000),
		luft.WithConfirmation(func(ctx context.Context, b luft.ToolBinding, input json.RawMessage) (bool, error) {
			if !b.Meta.RequiresConfirmation && !b.Meta.Destructive {
				return true, nil
			}
			title := fmt.Sprintf("Allow %s?", b.Tool.Name)
			return e.Approvals.Request(ctx, sessionID, b.Tool.Name, title, input)
		}),
	)
}

func (e *Engine) artifactBindings(session string) []luft.ToolBinding {
	type artListIn struct{}
	artListTool, artListFn := luft.NewTypedTool(
		"artifact_list",
		"List saved artifacts: small apps and pages such as trackers, planners, calculators and games.",
		luft.Object(),
		func(_ context.Context, _ artListIn) (string, error) {
			items, err := e.Artifacts.List()
			if err != nil {
				return "", err
			}
			items = slices.DeleteFunc(items, func(a artifacts.Meta) bool { return !e.artifactIn(session, a) })
			b, _ := json.MarshalIndent(items, "", "  ")
			return string(b), nil
		},
	)

	type artReadIn struct {
		Slug string `json:"slug"`
	}
	artReadTool, artReadFn := luft.NewTypedTool(
		"artifact_read",
		"Read an artifact's metadata, HTML source and persisted JSON data.",
		luft.Object(luft.String("slug", "Artifact slug", luft.Required())),
		func(_ context.Context, in artReadIn) (string, error) {
			art, err := e.Artifacts.Get(in.Slug)
			if err == nil && !e.artifactIn(session, art.Meta) {
				return "", errLibrary
			}
			if err != nil {
				return "", err
			}
			data, _ := e.Artifacts.GetData(in.Slug)
			out, _ := json.Marshal(map[string]any{"meta": art.Meta, "data": json.RawMessage(data), "html": art.HTML})
			return string(out), nil
		},
	)

	type artWriteIn struct {
		Slug          string `json:"slug"`
		Title         string `json:"title"`
		Description   string `json:"description,omitempty"`
		HTML          string `json:"html"`
		RefreshPrompt string `json:"refresh_prompt,omitempty"`
	}
	artWriteTool, artWriteFn := luft.NewTypedTool(
		"artifact_write",
		"Create an artifact, or replace all of its HTML. Use artifact_edit for a small change. Artifacts run in a sandbox with NO network access: inline all CSS and JS, no external scripts, fonts or images (data: URIs are fine). "+
			"For task views always use the shared data API `await breeze.getTasks()` (array of {line,text,due?,done}, empty until the user shares a note above the app) and `await breeze.setTaskDone(line, boolean)` (user confirmation required). Display task strings with textContent. Never duplicate shared tasks in app data. For app-specific state: `await breeze.getData()` returns the saved JSON object, `await breeze.setData(obj)` saves it, `await breeze.readMemory('profile')` requests approval for the user's profile as text. "+
			"Default style: responsive, readable on a phone, with CSS variables for both themes. The host sets data-theme=\"light\" or \"dark\" on <html>. Dark: #0d0e11 background, #15171c cards, #ececef text. Light: #f8f7f4 background, #ffffff cards, #26241d text. Accent #f59e0b, used sparingly. Write dates in words, not as 2027-01-31.",
		luft.Object(
			luft.String("slug", "Short URL-safe slug, e.g. trip-planner", luft.Required()),
			luft.String("title", "Human-readable title", luft.Required()),
			luft.String("description", "One-line summary"),
			luft.String("html", "Complete standalone HTML document", luft.Required()),
			luft.String("refresh_prompt", "Optional instructions for refreshing this artifact later"),
		),
		func(ctx context.Context, in artWriteIn) (string, error) {
			slug := artifacts.SanitizeSlug(cmp.Or(in.Slug, in.Title))
			if old, err := e.Artifacts.Get(slug); err == nil && !e.artifactIn(session, old.Meta) {
				return "", errLibrary
			}
			art, err := e.changeArtifact(ctx, session, slug, "html", func() (artifacts.Meta, error) {
				a, err := e.Artifacts.Put(artifacts.Meta{Slug: slug, Title: in.Title, Description: in.Description, RefreshPrompt: in.RefreshPrompt, Chat: session, Folder: e.scope(session)}, in.HTML)
				return a.Meta, err
			})
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("Saved artifact %q (slug=%s) as the file %s. The user can open it from this chat.", art.Title, art.Slug, art.File), nil
		},
	)

	type artEditIn struct {
		Slug  string           `json:"slug"`
		Edits []artifacts.Edit `json:"edits"`
	}
	text := func(about string) luft.SchemaProperty { return luft.SchemaProperty{Type: "string", Description: about} }
	artEditTool, artEditFn := luft.NewTypedTool(
		"artifact_edit",
		"Change parts of an artifact's HTML. Faster than artifact_write, and it leaves the rest alone. Read the artifact first unless its current HTML is in this conversation. Put everything one request needs into one call, because each call becomes a version the user can step back to.",
		luft.Object(
			luft.String("slug", "Artifact slug", luft.Required()),
			luft.Array("edits", "Replacements, made in order", luft.SchemaProperty{
				Type:     "object",
				Required: []string{"before", "after"},
				Properties: map[string]luft.SchemaProperty{
					"before": text("Exact text to replace. It must occur once."),
					"after":  text("Text to put in its place"),
				},
			}, luft.Required()),
		),
		func(ctx context.Context, in artEditIn) (string, error) {
			art, err := e.Artifacts.Get(in.Slug)
			if err == nil && !e.artifactIn(session, art.Meta) {
				return "", errLibrary
			}
			if err != nil {
				return "", errNoArtifact
			}
			html, err := artifacts.Apply(art.HTML, in.Edits)
			if err != nil {
				return "", err
			}
			if _, err := e.changeArtifact(ctx, session, in.Slug, "html", func() (artifacts.Meta, error) {
				a, err := e.Artifacts.Put(artifacts.Meta{Slug: in.Slug, Chat: session, Folder: e.scope(session)}, html)
				return a.Meta, err
			}); err != nil {
				return "", err
			}
			return fmt.Sprintf("Changed artifact %q.", in.Slug), nil
		},
	)

	type artDataWriteIn struct {
		Slug string          `json:"slug"`
		Data json.RawMessage `json:"data"`
	}
	artDataWriteTool, artDataWriteFn := luft.NewTypedTool(
		"artifact_data_write",
		"Replace an artifact's persisted JSON state without rewriting its HTML.",
		luft.Object(
			luft.String("slug", "Artifact slug", luft.Required()),
			luft.String("data", "JSON object (as a string) to persist", luft.Required()),
		),
		func(ctx context.Context, in artDataWriteIn) (string, error) {
			raw := in.Data
			var asStr string
			if err := json.Unmarshal(raw, &asStr); err == nil && json.Valid([]byte(asStr)) {
				raw = json.RawMessage(asStr)
			}
			art, err := e.Artifacts.Get(in.Slug)
			if err == nil && !e.artifactIn(session, art.Meta) {
				return "", errLibrary
			}
			if err != nil {
				return "", errNoArtifact
			}
			if _, err := e.changeArtifact(ctx, session, in.Slug, "data", func() (artifacts.Meta, error) {
				return art.Meta, e.Artifacts.PutData(in.Slug, raw)
			}); err != nil {
				return "", err
			}
			return fmt.Sprintf("Updated data for artifact %q.", in.Slug), nil
		},
	)

	return []luft.ToolBinding{
		{Tool: artListTool, Func: artListFn, Meta: luft.ToolMetadata{Source: "artifacts", ReadOnly: true}},
		{Tool: artReadTool, Func: artReadFn, Meta: luft.ToolMetadata{Source: "artifacts", ReadOnly: true}},
		{Tool: artWriteTool, Func: artWriteFn, Meta: luft.ToolMetadata{Source: "artifacts", Filesystem: true}},
		{Tool: artEditTool, Func: artEditFn, Meta: luft.ToolMetadata{Source: "artifacts", Filesystem: true}},
		{Tool: artDataWriteTool, Func: artDataWriteFn, Meta: luft.ToolMetadata{Source: "artifacts", Filesystem: true}},
	}
}

var errNoArtifact = errors.New("no such artifact. Create it with artifact_write first")

// apartFromData keeps linked folders out of settings, chats, notes and other
// Breeze storage, even when someone links their home folder.
func (e *Engine) apartFromData(dir string) bool {
	root, err := realDir(dir)
	if err != nil {
		return false
	}
	// Notes are hidden from the commands that run in a folder, because some
	// are private. So no such folder may hold them.
	for _, own := range []string{e.DataDir, e.Shelf.Root} {
		data, err := realDir(own)
		if err != nil {
			return false
		}
		for _, pair := range [][2]string{{root, data}, {data, root}} {
			rel, err := filepath.Rel(pair[0], pair[1])
			if err != nil || filepath.IsLocal(rel) {
				return false
			}
		}
	}
	return true
}

func realDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}
