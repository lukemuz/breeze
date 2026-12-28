package agents

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"time"
)

type acpTool struct {
	ID       string `json:"toolCallId"`
	Name     string // Antigravity adds this to what ACP defines.
	Title    string
	Kind     string
	Status   string
	RawInput json.RawMessage
	Content  []acpContent
}

type acpContent struct {
	Type, Path, OldText, NewText string
	Content                      struct{ Type, Text string }
}

// step names a tool call after what it does, because ACP agents only give it
// a title and a kind.
func (a acpTool) step() Step {
	s := Step{ID: a.ID, Name: a.Title, Input: a.RawInput, Failed: a.Status == "failed"}
	var in struct{ Command, CommandLine, Path, FilePath, AbsolutePath, Query, URL string }
	_ = json.Unmarshal(a.RawInput, &in)
	first := func(values ...string) string {
		for _, v := range values {
			if v != "" {
				return v
			}
		}
		return a.Title
	}
	var text []string
	for _, c := range a.Content {
		if c.Type == "diff" {
			s.Name, s.Input = "Edit", raw(object{"file_path": c.Path, "old_string": c.OldText, "new_string": c.NewText})
			return s
		}
		if c.Content.Text != "" {
			text = append(text, c.Content.Text)
		}
	}
	s.Result = strings.Join(text, "\n")
	switch a.Kind {
	case "execute":
		s.Name, s.Input = "Bash", raw(object{"command": first(in.Command, in.CommandLine)})
	case "read":
		s.Name, s.Input = "Read", raw(object{"file_path": first(in.Path, in.FilePath, in.AbsolutePath)})
	case "edit":
		s.Name, s.Input = "Edit", raw(object{"file_path": first(in.Path, in.FilePath, in.AbsolutePath)})
	case "search":
		s.Name, s.Input = "Grep", raw(object{"pattern": first(in.Query)})
	case "fetch":
		s.Name, s.Input = "WebFetch", raw(object{"url": first(in.URL)})
	}
	return s
}

// own reports whether a call is for one of Breeze's tools, which ask for
// themselves. Antigravity names the server and tool, and calls it a command.
// Otherwise ACP gives only a title, so nothing less than the exact name
// counts, and never for a file or a command.
func (t Turn) own(call acpTool) bool {
	if call.Name == "call_mcp_tool" {
		var in struct{ ServerName, ToolName string }
		_ = json.Unmarshal(call.RawInput, &in)
		return in.ServerName == serverName && slices.ContainsFunc(t.Tools, func(tool Tool) bool { return tool.Name == in.ToolName })
	}
	if call.Kind == "edit" || call.Kind == "delete" || call.Kind == "move" || call.Kind == "execute" ||
		slices.ContainsFunc(call.Content, func(c acpContent) bool { return c.Type == "diff" }) {
		return false
	}
	return slices.ContainsFunc(t.Tools, func(tool Tool) bool {
		return slices.Contains([]string{"mcp__" + serverName + "__" + tool.Name, "mcp_" + serverName + "_" + tool.Name, serverName + "/" + tool.Name, serverName + ":" + tool.Name, serverName + "_" + tool.Name}, call.Title)
	})
}

// acpStarted is what an agent says about a session it opened.
type acpStarted struct {
	SessionID string
	Models    struct {
		AvailableModels []struct{ ModelID, Name string }
	}
	ConfigOptions []struct {
		ID, Category string
		Options      []struct{ Value string }
	}
}

// effort finds the setting for how hard the model thinks, and its levels.
func (s acpStarted) effort() (setting string, levels []string) {
	for _, o := range s.ConfigOptions {
		if o.Category == "thought_level" {
			for _, v := range o.Options {
				levels = append(levels, v.Value)
			}
			return o.ID, levels
		}
	}
	return "", nil
}

// acpOffer opens a session only to see what the agent offers there. It lists
// its commands a moment later, so waiting for them is a choice.
func (a Agent) acpOffer(ctx context.Context, dir string, commands bool) (s acpStarted, list []Command, err error) {
	if dir == "" {
		dir = os.TempDir() // A session needs one.
	}
	p, err := a.open(ctx, dir, nil, "acp", "--sandbox")
	if err != nil {
		return s, nil, err
	}
	defer p.done()
	c := &caller{pipe: p, version: true}
	c.handle = func(m rpc) error {
		var e struct {
			Update struct {
				Kind     string `json:"sessionUpdate"`
				Commands []struct {
					Name, Description string
					Input             struct{ Hint string }
				} `json:"availableCommands"`
			}
		}
		_ = json.Unmarshal(m.Params, &e)
		if e.Update.Kind == "available_commands_update" {
			commands = false
			for _, o := range e.Update.Commands {
				list = append(list, Command{Name: o.Name, Hint: o.Input.Hint, About: o.Description})
			}
		}
		return c.refuse(m)
	}
	if err = c.call("initialize", object{"protocolVersion": 1, "clientCapabilities": object{}}, nil); err == nil {
		err = c.call("session/new", object{"cwd": dir, "mcpServers": []object{}}, &s)
	}
	for err == nil && commands {
		var m rpc
		if err = p.next(&m); err == nil && m.Method != "" {
			err = c.handle(m)
		}
	}
	return s, list, err
}

func (a Agent) acpModels(ctx context.Context) ([]Model, error) {
	s, _, err := a.acpOffer(ctx, "", false)
	_, levels := s.effort()
	out := []Model{{ID: Default, Name: "Default", Efforts: levels}}
	for _, m := range s.Models.AvailableModels {
		model := Model{ID: m.ModelID, Name: m.Name}
		if base, _ := SplitEffort(a.Kind, m.ModelID); base != "" {
			for _, level := range levels {
				if slices.ContainsFunc(s.Models.AvailableModels, func(o struct{ ModelID, Name string }) bool { return o.ModelID == base+"-"+level }) {
					model.Efforts = append(model.Efforts, level)
				}
			}
		}
		out = append(out, model)
	}
	if len(out) == 1 && err == nil {
		err = errProtocol
	}
	return out, err
}

func (a Agent) acpCommands(ctx context.Context, dir string) ([]Command, error) {
	_, list, err := a.acpOffer(ctx, dir, true)
	// Breeze keeps schedules itself, and this one would end with the reply.
	return slices.DeleteFunc(list, func(c Command) bool { return c.Name == "schedule" }), err
}

func (a Agent) runACP(ctx context.Context, t Turn) (string, error) {
	args := []string{"acp", "--sandbox"}
	if !t.Write {
		args = append(args, "--include-default-customizations=false")
		for _, dir := range t.Look {
			args = append(args, "--add-dir", dir)
		}
	}
	p, err := a.open(ctx, t.Dir, nil, args...)
	if err != nil {
		return "", err
	}
	defer p.done()
	c := &caller{pipe: p, version: true}
	var said strings.Builder
	spoke := false
	flush := func() {
		if strings.TrimSpace(said.String()) != "" {
			spoke = true
			t.Said(said.String())
		}
		said.Reset()
	}
	tools := map[string]acpTool{}
	now := rules{t: t, auto: t.Auto()}
	busy := func() bool { return len(tools) > 0 || said.Len() > 0 }
	prompting := false
	started := acpStarted{SessionID: t.Resume}
	cancel := func() error {
		now.stopping = true
		return c.send(c.message(object{"method": "session/cancel", "params": object{"sessionId": started.SessionID}}))
	}
	c.handle = func(m rpc) error {
		var e struct {
			Update struct {
				Kind string `json:"sessionUpdate"`
				acpTool
				Content json.RawMessage
			}
			Tool    json.RawMessage `json:"toolCall"`
			Options []struct{ Kind, OptionID string }
		}
		_ = json.Unmarshal(m.Params, &e)
		// An update holds only what changed since the last one.
		merge := func(data json.RawMessage) acpTool {
			var id struct {
				ID string `json:"toolCallId"`
			}
			_ = json.Unmarshal(data, &id)
			call := tools[id.ID]
			_ = json.Unmarshal(data, &call)
			tools[id.ID] = call
			return call
		}
		switch m.Method {
		case "session/update":
			if !prompting {
				return nil // The earlier conversation, replayed.
			}
			switch e.Update.Kind {
			case "agent_message_chunk":
				var text struct{ Type, Text string }
				if json.Unmarshal(e.Update.Content, &text) == nil && text.Type == "text" {
					said.WriteString(text.Text)
					t.Delta(text.Text)
				}
			case "tool_call", "tool_call_update":
				var wrapped struct{ Update json.RawMessage }
				_ = json.Unmarshal(m.Params, &wrapped)
				call := merge(wrapped.Update)
				ended := call.Status == "completed" || call.Status == "failed"
				if ended {
					delete(tools, call.ID)
					now.idle = time.Now()
				}
				if t.own(call) {
					return nil // Breeze records its own tools.
				}
				if e.Update.Kind == "tool_call" {
					flush()
					t.Doing(call.step())
				}
				if ended && (!now.stopping || call.Status != "failed") {
					t.Did(call.step())
				}
			}
		case "session/request_permission":
			call := merge(e.Tool)
			var allow, deny string
			for _, o := range e.Options {
				switch o.Kind {
				case "allow_once":
					allow = o.OptionID
				case "reject_once":
					deny = o.OptionID
				}
			}
			own := t.own(call)
			if !own && now.loosened() {
				if err := cancel(); err != nil {
					return err
				}
			}
			choice := deny
			if now.stopping {
				choice = ""
			} else if allow != "" {
				ok, err := own, error(nil)
				if !ok {
					ok, err = t.Approve(c.ctx, call.step())
				}
				if err != nil {
					return err
				}
				if ok {
					choice = allow
				}
			}
			outcome := object{"outcome": "cancelled"}
			if choice != "" {
				outcome = object{"outcome": "selected", "optionId": choice}
			}
			return c.reply(m, object{"outcome": outcome})
		default:
			return c.refuse(m)
		}
		return nil
	}
	var hello struct {
		Agent struct {
			MCP    struct{ HTTP bool }  `json:"mcpCapabilities"`
			Prompt struct{ Image bool } `json:"promptCapabilities"`
			Meta   struct {
				Antigravity struct{ SystemPrompt struct{ Append bool } }
			} `json:"_meta"`
		} `json:"agentCapabilities"`
	}
	if err := c.call("initialize", object{"protocolVersion": 1, "clientCapabilities": object{}}, &hello); err != nil {
		return "", a.signIn()
	}
	if len(t.Images) > 0 && !hello.Agent.Prompt.Image {
		return "", errors.New("this agent cannot read images. Pick another model or remove the photo")
	}
	servers := []object{}
	if len(t.Tools) > 0 && hello.Agent.MCP.HTTP {
		s, err := serve(ctx, t.Tools)
		if err != nil {
			return "", err
		}
		defer s.close()
		servers = append(servers, object{"type": "http", "name": serverName, "url": s.url, "headers": []object{{"name": "Authorization", "value": "Bearer " + s.secret}}})
	}
	params := object{"cwd": t.Dir, "mcpServers": servers}
	prompt := []object{{"type": "text", "text": t.Prompt}}
	if t.Command != "" {
		command := object{"type": "text", "text": t.Command}
		if hello.Agent.Meta.Antigravity.SystemPrompt.Append {
			// It runs a command only if there is nothing else in the message.
			params["_meta"] = object{"antigravity": object{"systemPrompt": object{"append": t.Prompt}}}
			prompt = []object{command}
		} else {
			prompt = append(prompt, command)
		}
	}
	for _, img := range t.Images {
		prompt = append(prompt, object{"type": "image", "mimeType": img.MediaType, "data": img.Data})
	}
	method := "session/new"
	if t.Resume != "" {
		method, params["sessionId"] = "session/resume", t.Resume
	}
	if err := c.call(method, params, &started); err != nil {
		return "", a.failed(err.Error())
	}
	session := started.SessionID
	setMode := func() error {
		mode := "default"
		if !t.Write {
			mode = "plan"
		} else if now.auto {
			mode = "auto"
		}
		if err := c.call("session/set_mode", object{"sessionId": session, "modeId": mode}, nil); err != nil {
			return a.failed("could not select its " + mode + " mode")
		}
		return nil
	}
	if err := setMode(); err != nil {
		return "", err
	}
	if t.Model != "" {
		if err := c.call("session/set_model", object{"sessionId": session, "modelId": t.Model}, nil); err != nil {
			return "", a.failed("could not select this model")
		}
	}
	if t.Effort != "" {
		setting, _ := started.effort()
		if err := c.call("session/set_config_option", object{"sessionId": session, "configId": setting, "value": t.Effort}, nil); err != nil {
			return "", a.failed("could not set the effort")
		}
	}
	prompting = true
	var end struct{ StopReason string }
	for {
		if err := c.during("session/prompt", object{"sessionId": session, "prompt": prompt}, &end, func() <-chan struct{} { return now.wake(busy()) }, func() error {
			if now.stop(busy()) {
				return cancel()
			}
			return nil
		}); err != nil {
			return "", a.failed(err.Error())
		}
		if !now.stopping || end.StopReason != "cancelled" {
			break
		}
		flush()
		clear(tools)
		now.again()
		if err := setMode(); err != nil {
			return "", err
		}
		prompt = []object{{"type": "text", "text": goOn}}
	}
	if end.StopReason != "end_turn" {
		return "", a.failed("stopped early (" + end.StopReason + ")")
	}
	flush()
	if t.Command != "" && !spoke {
		t.Said(quiet(t.Command))
	}
	return session, nil
}
