package engine

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"

	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/connectors"
	"github.com/lukemuz/breeze/internal/goals"
	"github.com/lukemuz/breeze/internal/legacy"
	"github.com/lukemuz/breeze/internal/netguard"
	"github.com/lukemuz/breeze/internal/notebook"
	"github.com/lukemuz/luft"
)

// Keep a fingerprint rather than copying the note into a goal record.
func (e *Engine) SelectPassage(g *goals.Goal, text string) error {
	if len(text) > 32000 || strings.TrimSpace(text) == "" {
		return errors.New("select up to 32 KB of Markdown")
	}
	_, n, err := e.goalContext(*g)
	if err != nil {
		return err
	}
	start := strings.Index(n.Body, text)
	if start < 0 || n.ID == "" {
		return errors.New("select an exact passage from the linked note")
	}
	g.PassageStart = start
	g.PassageSize = len(text)
	g.PassageHash = fmt.Sprintf("%x", sha256.Sum256([]byte(text)))
	return nil
}

func passage(g goals.Goal, body string) (string, error) {
	i, size := g.PassageStart, g.PassageSize
	if i >= 0 && size > 0 && size <= 32000 && i <= len(body)-size {
		text := body[i : i+size]
		if fmt.Sprintf("%x", sha256.Sum256([]byte(text))) == g.PassageHash {
			return text, nil
		}
	}
	return "", errors.New("the shared passage moved or changed. Select it again in a new goal")
}

// The settings snapshot used for authorization is also used to build the
// client, so changing providers during a run cannot redirect its context.
func (e *Engine) goalContext(g goals.Goal) (config.Settings, notebook.Note, error) {
	cfg := e.Settings.Get()
	var n notebook.Note
	fail := func(msg string) (config.Settings, notebook.Note, error) { return cfg, n, errors.New(msg) }
	if g.Comparison != nil && g.Profile != "compare" {
		return fail("comparison requires compare mode")
	}
	switch g.Profile {
	case "compare":
		if err := legacy.ValidateComparison(g); err != nil {
			return cfg, n, err
		}
	case "", "default":
	case "local":
		cfg.Provider = config.ProviderLocal
		u, err := url.Parse(cfg.LocalBaseURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || !net.ParseIP(u.Hostname()).IsLoopback() {
			return fail("local goals require a loopback model URL such as http://127.0.0.1:11434")
		}
		if g.Worker != "" || g.HasTool(goals.ToolWeb) || g.Source != "" {
			return fail("local goals cannot use web or CLI workers")
		}
	case "chatgpt":
		cfg.Provider = config.ProviderChatGPT
	case "openrouter":
		cfg.Provider = config.ProviderOpenRouter
	case "watch":
		if g.Source == "" || g.Worker != "" || g.NoteID != "" || g.HasTool(goals.ToolMemory) {
			return fail("a change monitor only uses its public source URL")
		}
	default:
		return fail("unknown model profile")
	}
	if g.Budget.MaxRunsPerDay < 0 || g.Budget.MaxTokensPerDay < 0 || g.Budget.MaxIter < 0 {
		return fail("goal limits cannot be negative")
	}
	if g.Source != "" && (!netguard.ValidWebURL(g.Source) || !g.HasTool(goals.ToolWeb)) {
		return fail("enable Web and specify a public http(s) URL without credentials")
	}
	if g.App != "" {
		if g.Profile == "local" || g.Profile == "watch" || cfg.Provider == config.ProviderMock {
			return fail("app access requires an AI goal outside demo and local-only modes")
		}
		if _, _, err := e.Artifacts.Snapshot(g.App); err != nil {
			return fail("linked app unavailable")
		}
	}
	if len(g.MCP) > 0 {
		if g.Profile == "local" || g.Profile == "watch" || g.Profile == "compare" || cfg.Provider == config.ProviderMock {
			return fail("MCP tools require an AI goal outside demo and local-only modes")
		}
		if _, err := e.Connections.Resolve(g.MCP); err != nil {
			return cfg, n, err
		}
	}
	if g.Connector != "" {
		if g.Profile == "local" || g.Profile == "watch" || cfg.Provider == config.ProviderMock {
			return fail("connectors require an AI goal outside demo and local-only modes")
		}
		if _, err := connectors.Get(e.DataDir, g.Connector); err != nil {
			return cfg, n, err
		}
	}
	if g.Worker != "" {
		w, ok := cfg.Workers[g.Worker]
		if !ok || !w.Enabled {
			return fail("selected worker is disabled")
		}
		if cfg.Provider == config.ProviderMock {
			return fail("switch to a real provider to delegate goal actions")
		}
	}
	if g.NoteID != "" {
		var err error
		n, err = e.Notebook.Get(g.NoteID)
		if err != nil {
			return cfg, n, err
		}
		if n.Archived {
			return fail("the linked note is archived")
		}
		switch n.Access {
		case "selected", "general":
		case "local":
			if g.Profile != "local" {
				return fail("this note only permits a local goal")
			}
		default:
			return fail("this note is private. Change access before sharing with a goal")
		}
		if g.Project != n.Project {
			return fail("the linked note changed projects. Create a new goal for it")
		}
	}
	if g.PassageHash != "" || g.PassageSize != 0 || g.PassageStart != 0 {
		if _, err := passage(g, n.Body); err != nil {
			return cfg, n, err
		}
	}
	return cfg, n, nil
}

func (e *Engine) ValidateGoal(g goals.Goal) error {
	_, _, err := e.goalContext(g)
	return err
}

// GitHub's release JSON includes volatile counters and large asset lists.
// A release monitor should react to changes in the published release itself.
func isReleaseURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Hostname(), "api.github.com") {
		return false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	return len(parts) == 5 && parts[0] == "repos" && parts[3] == "releases" && parts[4] == "latest"
}

func releaseText(raw string) (string, error) {
	var r struct {
		Tag       string `json:"tag_name"`
		Name      string `json:"name"`
		Link      string `json:"html_url"`
		Published string `json:"published_at"`
		Body      string `json:"body"`
	}
	if err := json.Unmarshal([]byte(raw), &r); err != nil || r.Tag == "" {
		return "", errors.New("cannot read GitHub release. Check repository name and release size")
	}
	return strings.Join([]string{r.Tag, r.Name, r.Published, r.Link, r.Body}, "\n"), nil
}

// A receipt covers the actual text returned by the web tool. Ignore tool
// headers such as byte counts when deciding if the information changed.
type sources struct {
	required []string
	mu       sync.Mutex
	items    []goals.Evidence
}

func (s *sources) wrap(fn luft.ToolFunc) luft.ToolFunc {
	return func(ctx context.Context, raw json.RawMessage) (string, error) {
		var args struct {
			URL string `json:"url"`
		}
		_ = json.Unmarshal(raw, &args)
		item := goals.Evidence{URL: args.URL}
		var result string
		var err error
		if !netguard.ValidWebURL(args.URL) {
			item.URL = ""
			err = errors.New("a valid public URL is required")
		} else {
			result, err = fn(ctx, raw)
		}
		if err == nil {
			header, body, ok := strings.Cut(result, "\n\n")
			if ok && isReleaseURL(args.URL) {
				body, err = releaseText(body)
				if err == nil {
					result = header + "\n\n" + body
				}
			}
			body = strings.Join(strings.Fields(body), " ")
			if err == nil && (!ok || body == "" || !strings.Contains(header, "\nStatus: 2")) {
				err = errors.New("no usable source text")
			} else if err == nil {
				item.Digest = fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
				item.Preview = oneLine(body, 210)
			}
		}
		if err != nil {
			item.Error = oneLine(err.Error(), 180)
		}
		s.mu.Lock()
		s.items = append(s.items, item)
		s.mu.Unlock()
		return result, err
	}
}

func (s *sources) verify(rep goals.Report) error {
	if rep.Outcome == goals.OutcomeNeedsUser || rep.Outcome == goals.OutcomeBlocked {
		return nil
	}
	if len(s.items) == 0 {
		return errors.New("unverified check. No source was read")
	}
	for _, v := range s.items {
		if v.Error != "" {
			return fmt.Errorf("source check failed. %s", v.Error)
		}
	}
	for _, prefix := range s.required {
		hit := false
		for _, v := range s.items {
			if strings.HasPrefix(v.URL, prefix) {
				hit = true
				break
			}
		}
		if !hit {
			return fmt.Errorf("unverified check. No read from %s", strings.TrimSuffix(strings.TrimPrefix(prefix, "mcp://@"), "/"))
		}
	}
	return nil
}

func (e *Engine) runMonitor(ctx context.Context, g goals.Goal, fetch luft.ToolFunc, src *sources) (goals.RunOutput, error) {
	raw, _ := json.Marshal(map[string]any{"url": g.Source, "max_length": 200000})
	out := goals.RunOutput{Model: "change monitor", ToolCalls: []string{"web_fetch"}}
	result, err := fetch(ctx, raw)
	out.Evidence = src.items
	if err != nil {
		return out, err
	}
	header, _, _ := strings.Cut(result, "\n\n")
	if strings.Contains(header, "Pagination:") || strings.Contains(header, "Note: response body exceeded") {
		return out, errors.New("source was truncated. Monitor a shorter URL or feed")
	}
	first := src.items[0]
	digest := goals.SummaryHash(first.URL + " " + first.Digest)
	out.Report = goals.Report{Outcome: goals.OutcomeProgress, Summary: "Change detected. " + first.Preview}
	if g.LastDigest == "" {
		out.Report.Summary = "Baseline saved. " + first.Preview
	} else if g.LastDigest == digest {
		out.Report = goals.Report{Outcome: goals.OutcomeNothingNew, Summary: "Source unchanged."}
	}
	return out, nil
}
