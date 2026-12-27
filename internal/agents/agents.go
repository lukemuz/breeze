// Package agents talks to the coding agents installed on this computer. Each
// keeps its own tools, sign-in and history. Breeze adds the tools they lack
// and records what they do.
package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/shell"
)

// Agent is one command line agent.
type Agent struct {
	Kind config.ProviderKind `json:"id"`
	Name string              `json:"name"`
	path string
}

var known = []Agent{
	{Kind: config.ProviderClaudeCode, Name: "Claude Code"},
	{Kind: config.ProviderCodex, Name: "Codex"},
	{Kind: config.ProviderAntigravity, Name: "Antigravity"},
}

// Installed lists the agents on this computer's PATH.
func Installed() []Agent {
	out := []Agent{} // The screens read a list, also when it is empty.
	for _, a := range known {
		if path, err := exec.LookPath(string(a.Kind)); err == nil {
			a.path = path
			out = append(out, a)
		}
	}
	return out
}

func Find(kind config.ProviderKind) (Agent, error) {
	for _, a := range Installed() {
		if a.Kind == kind {
			return a, nil
		}
	}
	return Agent{}, errors.New("this agent is not installed on the computer that runs Breeze. Choose another model")
}

// Name returns what people call an agent.
func Name(kind config.ProviderKind) string {
	for _, a := range known {
		if a.Kind == kind {
			return a.Name
		}
	}
	return string(kind)
}

func (a Agent) signIn() error {
	how := map[config.ProviderKind]string{config.ProviderClaudeCode: "claude", config.ProviderCodex: "codex login", config.ProviderAntigravity: "agy login"}[a.Kind]
	return fmt.Errorf("%s could not start a session. Run %q in a terminal on this computer to check its sign-in, then retry", a.Name, how)
}

// command prepares an agent without Breeze's own credentials, and without
// the marks of a session Breeze may itself have been started from.
func (a Agent) command(ctx context.Context, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, a.path, args...)
	cmd.Dir = dir
	shell.Group(cmd)
	for _, kv := range cmd.Environ() {
		name, _, _ := strings.Cut(strings.ToUpper(kv), "=")
		if strings.HasPrefix(name, "BREEZE_") || name == "OPENROUTER_API_KEY" || name == "CLAUDECODE" || strings.HasPrefix(name, "CLAUDE_CODE_") && name != "CLAUDE_CODE_OAUTH_TOKEN" {
			continue
		}
		cmd.Env = append(cmd.Env, kv)
	}
	return cmd
}

// Model is one choice an agent offers. Default leaves it to the agent.
type Model struct {
	ID, Name string
	// Efforts are the levels of how hard it can think, lowest first.
	Efforts []string
}

const Default = "default"

var modelID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/\[\]-]{0,149}$`)

// Models asks an agent what it offers. No prompt is sent. Default is in the
// list only if the agent says what it can do.
func (a Agent) Models(ctx context.Context) ([]Model, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var list []Model
	var err error
	switch a.Kind {
	case config.ProviderClaudeCode:
		list, err = a.claudeModels(ctx)
	case config.ProviderCodex:
		list, err = a.codexModels(ctx)
	case config.ProviderAntigravity:
		list, err = a.acpModels(ctx)
	}
	seen := map[string]bool{}
	models := list[:0]
	for _, m := range list {
		m.Name = strings.TrimSpace(m.Name)
		if !modelID.MatchString(m.ID) || seen[m.ID] || m.Name == "" || len(m.Name) > 160 || strings.ContainsAny(m.Name, "\x1b\t\r\n") {
			continue
		}
		seen[m.ID] = true
		models = append(models, m)
	}
	if err != nil || len(models) == 0 {
		// Raw diagnostics can hold paths, account details or sign-in links.
		return nil, fmt.Errorf("could not list %s models. Check its sign-in on this computer", a.Name)
	}
	return models, nil
}

// Command is something an agent does when a message starts with its name.
type Command struct {
	Name string `json:"name"`
	// Hint shows what can follow the name.
	Hint    string   `json:"hint,omitempty"`
	About   string   `json:"about"`
	Aliases []string `json:"-"`
}

var commandName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,79}$`)

// Is reports whether text runs this command, with or without arguments.
func (c Command) Is(text string) bool {
	name, ok := strings.CutPrefix(text, "/")
	if at := strings.IndexFunc(name, unicode.IsSpace); at >= 0 {
		name = name[:at]
	}
	return ok && (name == c.Name || slices.Contains(c.Aliases, name))
}

// Commands asks an agent which of its own commands work in dir. No prompt is
// sent.
func (a Agent) Commands(ctx context.Context, dir string) ([]Command, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var list []Command
	var err error
	switch a.Kind {
	case config.ProviderClaudeCode:
		list, err = a.claudeCommands(ctx, dir)
	case config.ProviderCodex:
		list, err = a.codexCommands(ctx, dir)
	case config.ProviderAntigravity:
		list, err = a.acpCommands(ctx, dir)
	}
	if err != nil {
		return nil, fmt.Errorf("could not list the commands of %s", a.Name)
	}
	seen := map[string]bool{}
	out := []Command{} // The screens read a list, also when it is empty.
	for _, c := range list {
		if commandName.MatchString(c.Name) && !seen[c.Name] {
			seen[c.Name] = true
			out = append(out, c)
		}
	}
	return out, nil
}

// quiet is the answer to a command that ended without one.
func quiet(command string) string {
	if (Command{Name: "compact"}).Is(command) {
		return "Compacted"
	}
	return "Done"
}

// SplitEffort splits the ID of a model that thinks at one level only. For
// Antigravity, each level is a model of its own.
func SplitEffort(kind config.ProviderKind, id string) (base, level string) {
	at := strings.LastIndex(id, "-")
	if kind != config.ProviderAntigravity || at < 0 || !slices.Contains([]string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}, id[at+1:]) {
		return "", ""
	}
	return id[:at], id[at+1:]
}

// Turn is one message to an agent.
type Turn struct {
	// Dir is where the agent works. Write lets it change files there, with
	// its own permission rules. Otherwise it can only look.
	Dir   string
	Write bool
	// Auto reports whether the agent may decide on more by itself in Dir. The
	// user can change it while the agent works, which More signals too.
	Auto func() bool
	// Look lists other directories it may read.
	Look []string
	// Resume continues an earlier session.
	Resume string
	Model  string
	// Effort is one of the model's levels, or empty to leave it to the agent.
	Effort string
	Prompt string
	Images []Image
	// Command is one of the agent's own, as the user wrote it. Prompt is then
	// only the background to it.
	Command string
	// Tools are Breeze's own, offered next to the agent's.
	Tools []Tool

	// More signals that the user sent something while the agent works. Next
	// then returns it, once, for the agent to read. An agent that cannot be
	// told never calls Next.
	More <-chan struct{}
	Next func() (Message, bool, error)

	// Approve answers the agent's permission requests.
	Approve func(context.Context, Step) (bool, error)
	// Delta receives text as it is written. Said receives each finished
	// passage and Did each step, in order. Doing announces a step. Output
	// receives periodic live command output tails when available.
	Delta  func(string)
	Said   func(string)
	Doing  func(Step)
	Did    func(Step)
	Output func(string)
}

type Image struct{ MediaType, Data string }

type Message struct {
	Text    string
	Images  []Image
	Command string
}

// Step is one use of an agent's own tools. Names and arguments follow Claude
// Code, whichever agent it was.
type Step struct {
	ID, Name string
	Input    json.RawMessage
	Result   string
	Failed   bool
}

// maxTurn bounds one reply. Real work on a large project can take an hour.
const maxTurn = 3 * time.Hour

var sessionID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$`)

var errProtocol = errors.New("the agent ended without finishing. Check that it is up to date and signed in, then retry")

// Run sends one message and returns the session to continue from.
func (a Agent) Run(ctx context.Context, t Turn) (session string, err error) {
	if t.Resume != "" && !sessionID.MatchString(t.Resume) {
		return "", errors.New("this session cannot be continued. Retry to start a new one")
	}
	if t.Model == Default {
		t.Model = ""
	}
	if !t.Write || t.Auto == nil {
		t.Auto = func() bool { return false }
	}
	limited, cancel := context.WithTimeout(ctx, maxTurn)
	defer cancel()
	switch a.Kind {
	case config.ProviderClaudeCode:
		session, err = a.runClaude(limited, t)
	case config.ProviderCodex:
		session, err = a.runCodex(limited, t)
	case config.ProviderAntigravity:
		session, err = a.runACP(limited, t)
	default:
		err = errProtocol
	}
	if ctx.Err() != nil {
		return "", context.Cause(ctx)
	}
	if err != nil {
		return "", err
	}
	if !sessionID.MatchString(session) {
		return "", errProtocol
	}
	return session, nil
}
