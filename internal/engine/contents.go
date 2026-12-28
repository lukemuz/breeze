package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/lukemuz/breeze/internal/artifacts"
	"github.com/lukemuz/breeze/internal/projects"
	"github.com/lukemuz/breeze/internal/shelf"
	"github.com/lukemuz/luft"
)

// Item is one file or directory, the way a file manager lists it.
type Item struct {
	Name     string    `json:"name"`
	Dir      bool      `json:"dir,omitempty"`
	Modified time.Time `json:"modified"`
	// What Breeze opens for it, if it is more than a file.
	Note   string `json:"note,omitempty"`
	Page   string `json:"page,omitempty"`
	Folder string `json:"folder,omitempty"`
}

// Place is a directory with what is in it.
type Place struct {
	Path string `json:"path"`
	// Linked is a directory the user added. The others hold notes and pages.
	Linked bool   `json:"linked"`
	Items  []Item `json:"items"`
	More   int    `json:"more,omitempty"`
}

const maxItems = 300

// ShortPath is where a folder is on this computer, with ~ for home.
func (e *Engine) ShortPath(p projects.Project) string {
	if p.Root != "" {
		return shelf.Short(p.Root)
	}
	return shelf.Short(e.Shelf.Dir(p.Name))
}

// Contents lists the real files of a folder. path is a subdirectory of a
// linked folder.
func (e *Engine) Contents(folder, path string) ([]Place, error) {
	if err := e.checkFolder(folder); err != nil {
		return nil, err
	}
	places := []Place{}
	if p, err := e.Projects.Get(folder); err == nil && p.Root != "" {
		// Preview decides what may be seen, and rejects unsafe paths.
		seen, err := e.Preview(folder, path)
		if err != nil {
			return nil, err
		}
		if seen.Revision != "" {
			return nil, errFile
		}
		dir := filepath.Join(p.Root, filepath.FromSlash(path))
		place := Place{Path: shelf.Short(dir), Linked: true, Items: []Item{}}
		for _, f := range seen.Entries {
			if info, err := os.Lstat(filepath.Join(dir, f.Name)); err == nil {
				place.Items = append(place.Items, Item{Name: f.Name, Dir: f.Dir, Modified: info.ModTime().UTC()})
			}
		}
		places = append(places, place)
	} else if path != "" {
		return nil, errRoot
	}
	if path == "" {
		own, err := e.ownFiles(folder)
		if err != nil {
			return nil, err
		}
		if len(places) == 0 || len(own.Items) > 0 {
			places = append(places, own)
		}
	}
	for i := range places {
		if n := len(places[i].Items); n > maxItems {
			places[i].Items, places[i].More = places[i].Items[:maxItems], n-maxItems
		}
	}
	return places, nil
}

func (e *Engine) ownFiles(folder string) (Place, error) {
	notes, err := e.Notebook.List()
	if err != nil {
		return Place{}, err
	}
	pages, err := e.Artifacts.List()
	if err != nil {
		return Place{}, err
	}
	noteOf, pageOf := map[string]string{}, map[string]string{}
	for _, n := range notes {
		if n.Project == folder {
			noteOf[n.File] = n.ID
		}
	}
	for _, a := range pages {
		if a.Folder == folder {
			pageOf[a.File] = a.Slug
		}
	}
	dir := e.Shelf.Dir(folder)
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Place{}, errRoot
	}
	place := Place{Path: shelf.Short(dir), Items: []Item{}}
	for _, f := range entries {
		info, err := f.Info()
		if err != nil || !shelf.Visible(f.Name()) || !f.IsDir() && !f.Type().IsRegular() {
			continue
		}
		// A page's saved data goes along with the page.
		if base, ok := strings.CutSuffix(f.Name(), ".json"); ok && pageOf[base+".html"] != "" {
			continue
		}
		it := Item{Name: f.Name(), Dir: f.IsDir(), Modified: info.ModTime().UTC(), Note: noteOf[f.Name()], Page: pageOf[f.Name()]}
		if it.Dir && folder == "" {
			it.Folder = e.Shelf.Folder(f.Name())
		}
		place.Items = append(place.Items, it)
	}
	slices.SortStableFunc(place.Items, func(a, b Item) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		return cmp.Or(b.Modified.Compare(a.Modified), cmp.Compare(a.Name, b.Name))
	})
	return place, nil
}

const showTool = "show"

// screenBindings let the user get anything on screen by asking for it.
func (e *Engine) screenBindings(session string) []luft.ToolBinding {
	type showIn struct {
		Kind   string `json:"kind"`
		ID     string `json:"id"`
		Folder string `json:"folder,omitempty"`
	}
	show, showFn := luft.NewTypedTool(
		showTool,
		"Put something on the user's screen, when they ask to see or open it. The screen then shows it, so do not repeat what is in it.",
		luft.Object(
			luft.String("kind", "artifact, note, folder or file", luft.Required()),
			luft.String("id", "The artifact's slug, the note's ID, the folder's name (empty for the root folder), or the relative path of a file in a linked folder.", luft.Required()),
			luft.String("folder", "For kind=file, the linked folder name. Defaults to the folder this chat works in."),
		),
		func(_ context.Context, in showIn) (string, error) {
			switch in.Kind {
			case "artifact":
				if art, err := e.Artifacts.Get(in.ID); err != nil || !e.artifactIn(session, art.Meta) {
					return "", errLibrary
				}
			case "note":
				if _, err := e.scopedNote(session, in.ID); err != nil {
					return "", err
				}
			case "folder":
				if scope := e.scope(session); scope != "" && scope != in.ID {
					return "", errLibrary
				}
				if err := e.checkFolder(in.ID); err != nil {
					return "", err
				}
			case "file":
				folder := cmp.Or(in.Folder, e.place(session))
				if scope := e.scope(session); scope != "" && scope != folder && e.place(session) != folder {
					return "", errLibrary
				}
				view, err := e.Preview(folder, in.ID)
				if err != nil || view.Revision == "" {
					return "", errFile
				}
				in.Folder = folder
			default:
				return "", errors.New("kind is artifact, note, folder or file")
			}
			detail, _ := json.Marshal(in)
			e.publish(WireEvent{Type: "show", SessionID: session, Detail: string(detail)})
			return "It is on the screen now.", nil
		},
	)
	type pinIn struct {
		Slug   string `json:"slug"`
		Pinned bool   `json:"pinned"`
	}
	pin, pinFn := luft.NewTypedTool(
		"artifact_pin",
		"Keep an artifact on the start screen, or take it off. Use it only when the user asks for that. The file stays in its folder either way.",
		luft.Object(
			luft.String("slug", "Artifact slug", luft.Required()),
			luft.Boolean("pinned", "Whether it is on the start screen", luft.Required()),
		),
		func(_ context.Context, in pinIn) (string, error) {
			art, err := e.Artifacts.Get(in.Slug)
			if err != nil || !e.artifactIn(session, art.Meta) {
				return "", errLibrary
			}
			if _, err := e.Artifacts.SetPinned(in.Slug, in.Pinned); err != nil {
				return "", err
			}
			e.Changed()
			if in.Pinned {
				return "Pinned to the start screen.", nil
			}
			return "Taken off the start screen.", nil
		},
	)
	return []luft.ToolBinding{
		{Tool: show, Func: showFn, Meta: luft.ToolMetadata{Source: "screen", ReadOnly: true}},
		{Tool: pin, Func: pinFn, Meta: luft.ToolMetadata{Source: "artifacts", Filesystem: true}},
	}
}

// shownArtifact reads the target of a call to show, for the record of the reply.
func shownArtifact(input json.RawMessage) string {
	var in struct{ Kind, ID string }
	if json.Unmarshal(input, &in) != nil || in.Kind != "artifact" {
		return ""
	}
	return artifacts.SanitizeSlug(in.ID)
}
