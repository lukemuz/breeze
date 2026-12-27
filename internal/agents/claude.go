package agents

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// claudeOffer is what Claude Code says about itself before the first prompt.
type claudeOffer struct {
	Models []struct {
		Value, DisplayName    string
		SupportedEffortLevels []string
	}
	Commands []struct {
		Name, Description, MenuDescription, ArgumentHint string
		Aliases                                          []string
	}
}

func (a Agent) claudeOffer(ctx context.Context, dir string, args ...string) (claudeOffer, error) {
	args = append([]string{"--print", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose", "--no-session-persistence", "--tools", "", "--strict-mcp-config", "--permission-mode", "dontAsk"}, args...)
	p, err := a.open(ctx, dir, nil, args...)
	if err != nil {
		return claudeOffer{}, err
	}
	defer p.done()
	if err := p.send(object{"type": "control_request", "request_id": "offer", "request": object{"subtype": "initialize"}}); err != nil {
		return claudeOffer{}, err
	}
	for {
		var e struct {
			Type     string
			Response struct{ Response claudeOffer }
		}
		if err := p.next(&e); err != nil {
			return claudeOffer{}, err
		}
		if e.Type == "control_response" {
			return e.Response.Response, nil
		}
	}
}

func (a Agent) claudeModels(ctx context.Context) ([]Model, error) {
	offer, err := a.claudeOffer(ctx, "", "--restricted", "--disable-slash-commands")
	var out []Model
	for _, m := range offer.Models {
		out = append(out, Model{m.Value, m.DisplayName, m.SupportedEffortLevels})
	}
	return out, err
}

// claudeOmits are commands that would mislead here. Some set up a session in
// a terminal, but Breeze starts Claude Code again for each message. Breeze has
// its own way to clear a chat, switch models and set the effort. The rest
// change Claude Code's own settings without asking, which belongs in a terminal.
var claudeOmits = strings.Fields(`
	clear model effort fast advisor color focus rename loop mcp reload-skills reload-plugins
	agents extra-usage heapdump workflow-launch-exec
	config output-style autocompact auto-mode-setup import`)

func (a Agent) claudeCommands(ctx context.Context, dir string) ([]Command, error) {
	// Looking at the list must not run the user's hooks.
	offer, err := a.claudeOffer(ctx, dir, "--settings", `{"disableAllHooks":true}`)
	var out []Command
	for _, c := range offer.Commands {
		if !slices.Contains(claudeOmits, c.Name) {
			out = append(out, Command{Name: c.Name, Hint: c.ArgumentHint, About: cmp.Or(c.MenuDescription, c.Description), Aliases: c.Aliases})
		}
	}
	return out, err
}

type claudeEvent struct {
	Type, Subtype, Result string
	UUID                  string
	Session               string `json:"session_id"`
	Error                 bool   `json:"is_error"`
	Replay                bool   `json:"isReplay"`
	Parent                string `json:"parent_tool_use_id"`
	Event                 struct {
		Type  string
		Delta struct{ Type, Text string }
	}
	Message struct {
		Model   string
		Content json.RawMessage
	}
	ID      string `json:"request_id"`
	Request struct {
		Subtype string
		Tool    string `json:"tool_name"`
		ToolID  string `json:"tool_use_id"`
		Input   json.RawMessage
	}
}

type claudeBlock struct {
	Type, ID, Name, Text string
	Input                json.RawMessage
	ToolUseID            string `json:"tool_use_id"`
	Content              json.RawMessage
	Error                bool `json:"is_error"`
}

// plain reads tool output, which is a string or a list of text blocks.
func plain(content json.RawMessage) string {
	var s string
	if json.Unmarshal(content, &s) == nil {
		return s
	}
	var blocks []struct{ Type, Text string }
	_ = json.Unmarshal(content, &blocks)
	var parts []string
	for _, b := range blocks {
		if b.Text != "" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// keepLines keeps the lines of what a command printed for a terminal apart.
// Some print Markdown, which has its own.
func keepLines(text string) string {
	if strings.HasPrefix(text, "#") || strings.Contains(text, "\n#") || strings.Contains(text, "\n|") {
		return text
	}
	return strings.ReplaceAll(text, "\n", "  \n")
}

// messageID is a random UUID, the only kind of ID Claude Code takes.
func messageID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func (a Agent) runClaude(ctx context.Context, t Turn) (string, error) {
	auto := t.Auto()
	mode := func() string {
		if auto {
			return "auto"
		}
		return "manual"
	}
	args := []string{
		"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose", "--include-partial-messages", "--replay-user-messages",
		"--permission-mode", mode(), "--permission-prompt-tool", "stdio",
	}
	allowed := "mcp__" + serverName
	if t.Write {
		// The user's own settings, instructions, skills and servers apply, as
		// in a terminal. Breeze asks questions and keeps schedules itself.
		args = append(args, "--disallowedTools", "AskUserQuestion,CronCreate,ScheduleWakeup")
	} else {
		args = append(args, "--restricted", "--strict-mcp-config", "--disable-slash-commands", "--tools", "Read,Glob,Grep,WebSearch,WebFetch")
		allowed += ",WebSearch,WebFetch"
		for _, dir := range t.Look {
			args = append(args, "--add-dir", dir)
		}
	}
	args = append(args, "--allowedTools", allowed)
	if t.Model != "" {
		args = append(args, "--model", t.Model)
	}
	if t.Effort != "" {
		args = append(args, "--effort", t.Effort)
	}
	if t.Resume != "" {
		args = append(args, "--resume", t.Resume)
	}
	if len(t.Tools) > 0 {
		s, err := serve(ctx, t.Tools)
		if err != nil {
			return "", err
		}
		defer s.close()
		// The secret goes in a private file, because arguments are public.
		dir, err := os.MkdirTemp("", "breeze-agent-")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(dir)
		path := filepath.Join(dir, "mcp.json")
		if err := os.WriteFile(path, raw(object{"mcpServers": object{serverName: object{"type": "http", "url": s.url, "headers": object{"Authorization": "Bearer " + s.secret}}}}), 0600); err != nil {
			return "", err
		}
		args = append(args, "--mcp-config", path)
	}
	p, err := a.open(ctx, t.Dir, nil, args...)
	if err != nil {
		return "", err
	}
	defer p.done()
	// Claude repeats each message when it reads it. One it did not get to
	// before its reply ended gets a reply of its own. It repeats a command only
	// if that has an ID, and also what a command prints, under another.
	unread := map[string]bool{}
	tell := func(m Message) error {
		if m.Command == "" && strings.HasPrefix(m.Text, "/") {
			m.Text = "The user says:\n" + m.Text // Or it would run as a command.
		}
		var content []object
		if m.Text != "" {
			content = append(content, object{"type": "text", "text": m.Text})
		}
		for _, img := range m.Images {
			content = append(content, object{"type": "image", "source": object{"type": "base64", "media_type": img.MediaType, "data": img.Data}})
		}
		if m.Command != "" {
			// It looks for a command at the start of the last block.
			content = append(content, object{"type": "text", "text": m.Command})
		}
		id := messageID()
		unread[id] = true
		return p.send(object{"type": "user", "uuid": id, "message": object{"role": "user", "content": content}})
	}
	if err := tell(Message{t.Prompt, t.Images, t.Command}); err != nil {
		return "", err
	}
	// It changes when to ask in the middle of a turn.
	follow := func() error {
		if t.Auto() == auto {
			return nil
		}
		auto = !auto
		return p.send(object{"type": "control_request", "request_id": "mode", "request": object{"subtype": "set_permission_mode", "mode": mode()}})
	}
	steps := map[string]Step{}
	said, talking, more := false, false, false
	printed := "" // By a command that ends without a reply, such as /compact.
	for {
		var e claudeEvent
		signaled, err := p.wait(&e, t.More)
		if err != nil {
			return "", err
		}
		if signaled {
			more = true
			if err := follow(); err != nil {
				return "", err
			}
		}
		if more && !talking { // Let it finish the sentence.
			more = false
			m, ok, err := t.Next()
			if err == nil && ok {
				err = tell(m)
			}
			if err != nil {
				return "", err
			}
		}
		if signaled {
			continue
		}
		if e.Parent != "" {
			continue // Its helpers report to it, not to the user.
		}
		switch e.Type {
		case "stream_event":
			if e.Event.Type == "content_block_delta" && e.Event.Delta.Type == "text_delta" {
				talking = true
				t.Delta(e.Event.Delta.Text)
			}
		case "assistant", "user":
			if e.Replay {
				delete(unread, e.UUID)
				if _, out, ok := strings.Cut(plain(e.Message.Content), "<local-command-stdout>"); ok {
					out, _, _ = strings.Cut(out, "</local-command-stdout>")
					printed = strings.TrimSpace(out)
				}
				continue
			}
			talking = false
			var blocks []claudeBlock
			_ = json.Unmarshal(e.Message.Content, &blocks)
			for _, b := range blocks {
				switch b.Type {
				case "text":
					if e.Type == "assistant" && strings.TrimSpace(b.Text) != "" {
						said = true
						if e.Message.Model == "<synthetic>" {
							b.Text = keepLines(b.Text)
						}
						t.Said(b.Text)
					}
				case "tool_use":
					if strings.HasPrefix(b.Name, "mcp__"+serverName+"__") {
						continue // Breeze records its own tools.
					}
					steps[b.ID] = Step{ID: b.ID, Name: b.Name, Input: b.Input}
					t.Doing(steps[b.ID])
				case "tool_result":
					if s, ok := steps[b.ToolUseID]; ok {
						delete(steps, b.ToolUseID)
						s.Result, s.Failed = plain(b.Content), b.Error
						t.Did(s)
					}
				}
			}
		case "control_request":
			if e.Request.Subtype != "can_use_tool" || e.Request.Tool == "" || e.ID == "" {
				return "", errProtocol
			}
			ok, err := t.Approve(p.ctx, Step{ID: e.Request.ToolID, Name: e.Request.Tool, Input: e.Request.Input})
			if err == nil {
				err = follow() // The answer can cover the next steps too.
			}
			if err != nil {
				return "", err
			}
			answer := object{"behavior": "deny", "message": "The user declined this. Do not repeat it."}
			if ok {
				answer = object{"behavior": "allow", "updatedInput": e.Request.Input}
			}
			if err := p.send(object{"type": "control_response", "response": object{"subtype": "success", "request_id": e.ID, "response": answer}}); err != nil {
				return "", err
			}
		case "result":
			if e.Error || e.Subtype != "success" {
				return "", a.failed(e.Result)
			}
			if text := cmp.Or(strings.TrimSpace(e.Result), printed); !said && text != "" {
				t.Said(text)
			}
			if len(unread) == 0 {
				return e.Session, nil
			}
			said, talking, printed = false, false, ""
		}
	}
}
