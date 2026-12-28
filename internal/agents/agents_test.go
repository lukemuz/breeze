//go:build !windows

package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/agents/agentstest"
	"github.com/lukemuz/breeze/internal/config"
)

func TestMain(m *testing.M) {
	agentstest.Main()
	os.Exit(m.Run())
}

var kinds = []config.ProviderKind{config.ProviderClaudeCode, config.ProviderCodex, config.ProviderAntigravity}

type seen struct {
	asked, did []Step
	said       []string
	draft      string
	called     string
}

func (s *seen) turn(allow bool) Turn {
	return Turn{
		Approve: func(_ context.Context, step Step) (bool, error) { s.asked = append(s.asked, step); return allow, nil },
		Delta:   func(t string) { s.draft += t },
		Said:    func(t string) { s.said = append(s.said, t) },
		Doing:   func(Step) {},
		Did:     func(step Step) { s.did = append(s.did, step) },
		Tools: []Tool{{Name: "save", Description: "Save", Schema: json.RawMessage(`{"type":"object"}`), Call: func(_ context.Context, in json.RawMessage) (string, error) {
			s.called = string(in)
			return "Saved it", nil
		}}},
	}
}

func TestAgents(t *testing.T) {
	log := agentstest.Install(t)
	for _, kind := range kinds {
		t.Run(string(kind), func(t *testing.T) {
			a, err := Find(kind)
			if err != nil {
				t.Fatal(err)
			}
			models, err := a.Models(t.Context())
			if i := slices.IndexFunc(models, func(m Model) bool { return m.ID == Default }); i >= 0 {
				if len(models[i].Efforts) != 2 {
					t.Fatal(models)
				}
				models = slices.Delete(models, i, i+1)
			} else {
				t.Fatal("does not say what its default can do", models)
			}
			if err != nil || len(models) != 2 {
				t.Fatal(models, err)
			}

			dir := t.TempDir()
			var s seen
			turn := s.turn(true)
			turn.Dir, turn.Write, turn.Model = dir, true, models[1].ID
			turn.Images = []Image{{"image/png", "aGk="}}
			turn.Prompt = "Context\nCurrent user message:\nedit a.txt hello\nrun go test ./...\ntool save {\"x\":1}"
			id, err := a.Run(t.Context(), turn)
			if err != nil || id != "session-"+string(kind) {
				t.Fatal(id, err)
			}
			if b, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(b) != "hello\n" {
				t.Fatalf("%q", b)
			}
			if len(s.asked) != 2 || s.asked[0].Name != "Edit" || !strings.Contains(string(s.asked[0].Input), "hello") || s.asked[1].Name != "Bash" || !strings.Contains(string(s.asked[1].Input), `"go test ./..."`) {
				t.Fatalf("%+v", s.asked)
			}
			if len(s.did) != 2 || s.did[0].Name != "Edit" || s.did[0].Failed || s.did[1].Name != "Bash" {
				t.Fatalf("%+v", s.did)
			}
			if s.called != `{"x":1}` || strings.Join(s.said, "|") != "Looking.|"+string(kind)+" answer. Saved it" || strings.Contains(s.draft, "REPLAYED") {
				t.Fatalf("%+v", s)
			}
			run := agentstest.Last(t, log, string(kind))
			if run.Images != 1 || run.Dir != dir || len(run.Leaked) > 0 || !slices.Equal(run.Tools, []string{"save"}) {
				t.Fatalf("%+v", run)
			}
			if kind != config.ProviderCodex && !slices.Contains(run.Args, models[1].ID) {
				t.Fatal("wrong model", run.Args)
			}

			// A declined step changes nothing, and the session continues.
			s = seen{}
			turn = s.turn(false)
			turn.Dir, turn.Write, turn.Auto, turn.Resume = dir, true, func() bool { return true }, id
			turn.Prompt = "Current user message:\nedit b.txt no"
			if _, err := a.Run(t.Context(), turn); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(dir, "b.txt")); err == nil || len(s.did) != 1 || !s.did[0].Failed {
				t.Fatalf("%+v", s.did)
			}
			auto := agentstest.Last(t, log, string(kind))
			if auto.Resumed != id || auto.Mode == run.Mode {
				t.Fatalf("%+v", auto)
			}

			// Without write access, the agent starts in a reading mode.
			s = seen{}
			turn = s.turn(false)
			turn.Dir, turn.Look, turn.Prompt = dir, []string{"/some/project"}, "Hi"
			if _, err := a.Run(t.Context(), turn); err != nil {
				t.Fatal(err)
			}
			look := agentstest.Last(t, log, string(kind))
			switch args := strings.Join(look.Args, " "); kind {
			case config.ProviderClaudeCode:
				if !strings.Contains(args, "--restricted") || !strings.Contains(args, "--add-dir /some/project") || !strings.Contains(args, "--tools Read,Glob,Grep") {
					t.Fatal(args)
				}
			case config.ProviderCodex:
				if !slices.Contains(look.Reads, "/some/project") || !slices.Contains(look.Reads, dir) || slices.Contains(look.Reads, "/") || look.Reviewer != "user" {
					t.Fatalf("%+v", look)
				}
			case config.ProviderAntigravity:
				if look.Mode != "plan" || !strings.Contains(args, "--add-dir /some/project") {
					t.Fatal(look.Mode, args)
				}
			}
		})
	}
}

func TestCommands(t *testing.T) {
	log := agentstest.Install(t)
	for kind, names := range map[config.ProviderKind]string{
		config.ProviderClaudeCode:  "compact check", // Without those that make no sense here.
		config.ProviderCodex:       "compact review check",
		config.ProviderAntigravity: "compact check",
	} {
		t.Run(string(kind), func(t *testing.T) {
			a, err := Find(kind)
			if err != nil {
				t.Fatal(err)
			}
			list, err := a.Commands(t.Context(), t.TempDir())
			var got []string
			for _, c := range list {
				got = append(got, c.Name)
			}
			if err != nil || strings.Join(got, " ") != names || list[len(list)-1].About != "Check a file" {
				t.Fatalf("%+v %v", list, err)
			}
			run := func(command, prompt string) (agentstest.Run, string) {
				t.Helper()
				var s seen
				turn := s.turn(true)
				turn.Dir, turn.Write, turn.Prompt, turn.Command = t.TempDir(), true, prompt, command
				if _, err := a.Run(t.Context(), turn); err != nil {
					t.Fatal(err)
				}
				return agentstest.Last(t, log, string(kind)), strings.Join(s.said, "|")
			}
			answers := map[string]string{"/check a.txt": "Ran /check a.txt", "/compact": "Compacted"}
			if kind == config.ProviderCodex {
				answers["/review"] = "Reviewed uncommittedChanges"
			}
			for command, answer := range answers {
				if last, said := run(command, "Background"); last.Command != command || !strings.HasPrefix(last.Prompt, "Background") || !strings.HasPrefix(said, answer) {
					t.Fatalf("%s: %+v %q", command, last, said)
				}
			}
			if kind != config.ProviderClaudeCode {
				return
			}
			if _, said := run("/check a.txt", "Background"); said != "Ran /check a.txt  \nwithout a model" {
				t.Fatalf("lost the lines of a printed answer: %q", said)
			}
			if last, _ := run("", "/clear"); last.Command != "" {
				t.Fatal("ran text as a command")
			}
			if c := list[1]; c.Hint != "<path>" || !c.Is("/check") || !c.Is("/check\na.txt") || !c.Is("/inspect a.txt") || c.Is("/checks") || c.Is("check") {
				t.Fatalf("%+v", c)
			}
			if _, err := a.Commands(t.Context(), t.TempDir()); err != nil {
				t.Fatal(err)
			}
			if args := strings.Join(agentstest.Last(t, log, string(kind)).Args, " "); !strings.Contains(args, "disableAllHooks") || strings.Contains(args, "--disable-slash-commands") {
				t.Fatal(args)
			}
		})
	}
}

func TestPermissionsChangeDuringATurn(t *testing.T) {
	log := agentstest.Install(t)
	for _, kind := range kinds {
		for _, auto := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s to auto %v", kind, auto), func(t *testing.T) {
				a, err := Find(kind)
				if err != nil {
					t.Fatal(err)
				}
				var s seen
				turn, more := s.turn(true), make(chan struct{}, 1)
				now := !auto
				turn.Dir, turn.Write, turn.More = t.TempDir(), true, more
				turn.Auto = func() bool { return now }
				turn.Next = func() (Message, bool, error) { return Message{}, false, nil }
				turn.Prompt = "Current user message:\ntry one\ntry two\ntry three"
				asked, approve, did := 1, turn.Approve, turn.Did
				if auto {
					turn.Approve = func(ctx context.Context, step Step) (bool, error) {
						now = true
						return approve(ctx, step)
					}
				} else {
					asked = 2
					turn.Prompt = "Current user message:\ntry one\nthink\ntry two\ntry three"
					turn.Did = func(step Step) {
						if now {
							now = false
							more <- struct{}{}
						}
						did(step)
					}
				}
				if _, err := a.Run(t.Context(), turn); err != nil {
					t.Fatal(err)
				}
				run := agentstest.Last(t, log, string(kind))
				if len(s.asked) != asked || strings.Join(run.Ran, " ") != "one two three" || len(s.did) != 3 {
					t.Fatalf("asked %+v\ndid %+v\n%+v", s.asked, s.did, run)
				}
				for _, step := range s.did {
					if step.Failed {
						t.Fatalf("%+v", step)
					}
				}
				if s.said[len(s.said)-1] != string(kind)+" answer" {
					t.Fatal(s.said)
				}
			})
		}
	}
}

func TestAgentProblems(t *testing.T) {
	agentstest.Install(t)
	for _, kind := range kinds {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			a, err := Find(kind)
			if err != nil {
				t.Fatal(err)
			}
			run := func(ctx context.Context, what string) error {
				var s seen
				turn := s.turn(true)
				turn.Dir, turn.Prompt = t.TempDir(), "Current user message:\n"+what
				_, err := a.Run(ctx, turn)
				return err
			}
			if err := run(t.Context(), "fail"); err == nil || !strings.HasPrefix(err.Error(), a.Name) {
				t.Fatal(err)
			}
			if err := run(t.Context(), "signin"); err == nil || !strings.Contains(err.Error(), "sign-in") || strings.Contains(err.Error(), "private") {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
			defer cancel()
			began := time.Now()
			if err := run(ctx, "hang"); err != context.DeadlineExceeded || time.Since(began) > 4*time.Second {
				t.Fatal(err, time.Since(began))
			}
		})
	}
	if _, err := (Agent{}).Run(t.Context(), Turn{Resume: "--dangerous"}); err == nil {
		t.Fatal("a session name may not be a flag")
	}
}

func TestToolServerNeedsItsSecret(t *testing.T) {
	s, err := serve(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	for _, change := range []func(*http.Request){
		func(r *http.Request) {},
		func(r *http.Request) { r.Header.Set("Authorization", "Bearer wrong") },
		func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+s.secret); r.Host = "example.com" },
		func(r *http.Request) {
			r.Header.Set("Authorization", "Bearer "+s.secret)
			r.Header.Set("Origin", "https://example.com")
		},
	} {
		r, _ := http.NewRequest("POST", s.url, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		change(r)
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusUnauthorized {
			t.Fatal(res.StatusCode)
		}
	}
}

// The user's project may itself be called breeze.
func TestOnlyBreezeToolsSkipApproval(t *testing.T) {
	turn := Turn{Tools: []Tool{{Name: "save"}}}
	for title, want := range map[string]bool{
		"mcp__breeze__save": true, "breeze/save": true,
		"/home/me/breeze/save": false, "cat ~/breeze/save": false, "breeze": false, "mcp__breeze__other": false, "save": false,
	} {
		if turn.own(acpTool{Title: title, Kind: "other"}) != want {
			t.Error(title)
		}
	}
	for _, kind := range []string{"edit", "execute", "delete", "move"} {
		if turn.own(acpTool{Title: "breeze/save", Kind: kind}) {
			t.Error(kind)
		}
	}
	if turn.own(acpTool{Title: "breeze/save", Content: []acpContent{{Type: "diff"}}}) {
		t.Error("diff")
	}
	// Antigravity's own words for a call to a tool, and for commands.
	for input, want := range map[string]bool{
		`{"ServerName":"breeze","ToolName":"save","Arguments":{}}`:  true,
		`{"ServerName":"breeze","ToolName":"other","Arguments":{}}`: false,
		`{"ServerName":"mail","ToolName":"save","Arguments":{}}`:    false,
	} {
		if turn.own(acpTool{Name: "call_mcp_tool", Title: "MCP Tool save", Kind: "execute", RawInput: json.RawMessage(input)}) != want {
			t.Error(input)
		}
		if turn.own(acpTool{Name: "run_command", Title: "MCP Tool save", Kind: "execute", RawInput: json.RawMessage(input)}) {
			t.Error("a command counted as a Breeze tool")
		}
	}
}
