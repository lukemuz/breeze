package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// rpc is a JSON-RPC message in either direction. Codex leaves out the version.
type rpc struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// caller numbers requests and hands everything else to a handler while it
// waits for an answer.
type caller struct {
	*pipe
	id      int
	version bool
	handle  func(rpc) error
}

func (c *caller) message(m object) object {
	if c.version {
		m["jsonrpc"] = "2.0"
	}
	return m
}

func (c *caller) call(method string, params, result any) error {
	c.id++
	want := fmt.Sprint(c.id)
	if err := c.send(c.message(object{"id": c.id, "method": method, "params": params})); err != nil {
		return err
	}
	for {
		var m rpc
		if err := c.next(&m); err != nil {
			return err
		}
		if m.Method != "" {
			if err := c.handle(m); err != nil {
				return err
			}
			continue
		}
		if string(m.ID) != want {
			continue
		}
		if m.Error != nil {
			return errors.New(m.Error.Message)
		}
		if result != nil && json.Unmarshal(m.Result, result) != nil {
			return errProtocol
		}
		return nil
	}
}

func (c *caller) reply(m rpc, result any) error {
	return c.send(c.message(object{"id": m.ID, "result": result}))
}

// refuse answers a request this client does not support. Notifications need
// no answer.
func (c *caller) refuse(m rpc) error {
	if len(m.ID) == 0 {
		return nil
	}
	return c.send(c.message(object{"id": m.ID, "error": object{"code": -32601, "message": "Unsupported by Breeze"}}))
}

func (a Agent) codex(ctx context.Context, dir string, env []string, args ...string) (*caller, error) {
	p, err := a.open(ctx, dir, env, append([]string{"app-server"}, args...)...)
	if err != nil {
		return nil, err
	}
	c := &caller{pipe: p}
	c.handle = c.refuse
	err = c.call("initialize", object{"clientInfo": object{"name": "breeze", "title": "Breeze", "version": "1"}}, nil)
	if err == nil {
		err = c.send(object{"method": "initialized"})
	}
	if err != nil {
		p.done()
		return nil, a.signIn()
	}
	return c, nil
}

func (a Agent) codexModels(ctx context.Context) ([]Model, error) {
	c, err := a.codex(ctx, "", nil)
	if err != nil {
		return nil, err
	}
	defer c.done()
	var list struct {
		Data []struct {
			ID, DisplayName string
			Hidden          bool
		}
	}
	if err := c.call("model/list", object{}, &list); err != nil {
		return nil, err
	}
	var out []Model
	for _, m := range list.Data {
		if !m.Hidden {
			out = append(out, Model{m.ID, m.DisplayName})
		}
	}
	return out, nil
}

type codexItem struct {
	Type, ID, Text, Command, Status, Server, Tool, Query string
	Output                                               string `json:"aggregatedOutput"`
	Exit                                                 *int   `json:"exitCode"`
	Arguments                                            json.RawMessage
	Changes                                              []struct {
		Path, Diff string
		Kind       struct{ Type string }
	}
}

// steps turns one item into the steps it stands for.
func (i codexItem) steps() []Step {
	failed := i.Status == "failed" || i.Status == "declined"
	switch i.Type {
	case "commandExecution":
		result := i.Output
		if i.Exit != nil {
			result = strings.TrimRight(result, "\n") + fmt.Sprintf("\n[exit %d]", *i.Exit)
		}
		return []Step{{ID: i.ID, Name: "Bash", Input: raw(object{"command": unwrap(i.Command)}), Result: result, Failed: i.Status == "declined"}}
	case "fileChange":
		var out []Step
		for n, c := range i.Changes {
			diff, name := c.Diff, "Edit"
			if c.Kind.Type == "add" && !strings.HasPrefix(diff, "@@") {
				diff, name = "+"+strings.ReplaceAll(strings.TrimSuffix(diff, "\n"), "\n", "\n+")+"\n", "Write"
			}
			out = append(out, Step{ID: fmt.Sprintf("%s-%d", i.ID, n), Name: name, Input: raw(object{"file_path": c.Path, "diff": diff}), Failed: failed})
		}
		return out
	case "mcpToolCall":
		if i.Server != serverName {
			return []Step{{ID: i.ID, Name: i.Server + ": " + i.Tool, Input: i.Arguments, Failed: failed}}
		}
	case "webSearch":
		return []Step{{ID: i.ID, Name: "WebSearch", Input: raw(object{"query": i.Query})}}
	}
	return nil
}

// unwrap shows the command itself, not the shell Codex runs it with.
func unwrap(command string) string {
	for _, shell := range []string{"/usr/bin/bash", "/bin/bash", "/usr/bin/zsh", "/bin/zsh", "bash", "zsh", "/bin/sh", "/usr/bin/sh", "sh"} {
		if rest, ok := strings.CutPrefix(command, shell+" -lc "); ok {
			if len(rest) > 1 && (rest[0] == '\'' || rest[0] == '"') && rest[len(rest)-1] == rest[0] {
				rest = rest[1 : len(rest)-1]
			}
			return rest
		}
	}
	return command
}

const toolSecret = "AGENT_TOOLS_TOKEN"

func (a Agent) runCodex(ctx context.Context, t Turn) (string, error) {
	var env, args []string
	if len(t.Tools) > 0 {
		s, err := serve(ctx, t.Tools)
		if err != nil {
			return "", err
		}
		defer s.close()
		env = append(env, toolSecret+"="+s.secret)
		args = append(args, "-c", fmt.Sprintf(`mcp_servers.%s={url=%q,bearer_token_env_var=%q,default_tools_approval_mode="approve"}`, serverName, s.url, toolSecret))
	}
	c, err := a.codex(ctx, t.Dir, env, args...)
	if err != nil {
		return "", err
	}
	defer c.done()

	changes := map[string]codexItem{}
	var finished bool
	var failure string
	approve := func(m rpc, step Step) error {
		ok, err := t.Approve(c.ctx, step)
		if err != nil {
			return err
		}
		decision := "decline"
		if ok {
			decision = "accept"
		}
		return c.reply(m, object{"decision": decision})
	}
	c.handle = func(m rpc) error {
		var e struct {
			Delta, Command, ItemID, Reason string
			Item                           codexItem
			Turn                           struct {
				Status string
				Error  *struct{ Message string }
			}
		}
		_ = json.Unmarshal(m.Params, &e)
		switch m.Method {
		case "item/agentMessage/delta":
			t.Delta(e.Delta)
		case "item/started":
			changes[e.Item.ID] = e.Item
			for _, s := range e.Item.steps() {
				t.Doing(s)
			}
		case "item/completed":
			if e.Item.Type == "agentMessage" && strings.TrimSpace(e.Item.Text) != "" {
				t.Said(e.Item.Text)
			}
			for _, s := range e.Item.steps() {
				t.Did(s)
			}
		case "item/commandExecution/requestApproval":
			command := e.Command
			if command == "" {
				command = changes[e.ItemID].Command
			}
			return approve(m, Step{ID: e.ItemID, Name: "Bash", Input: raw(object{"command": unwrap(command), "description": e.Reason})})
		case "item/fileChange/requestApproval":
			// One decision covers every file in the change.
			var paths, diffs []string
			for _, s := range changes[e.ItemID].steps() {
				var in struct {
					Path string `json:"file_path"`
					Diff string
				}
				_ = json.Unmarshal(s.Input, &in)
				paths, diffs = append(paths, in.Path), append(diffs, in.Path+"\n"+in.Diff)
			}
			return approve(m, Step{ID: e.ItemID, Name: "Edit", Input: raw(object{"file_path": strings.Join(paths, ", "), "diff": strings.Join(diffs, "\n")})})
		case "turn/completed":
			finished = true
			if e.Turn.Status != "completed" {
				failure = "stopped early"
				if e.Turn.Error != nil {
					failure = e.Turn.Error.Message
				}
			}
		default:
			return c.refuse(m)
		}
		return nil
	}

	// Asking covers every edit and command. Auto works freely inside Codex's
	// own sandbox and asks to leave it.
	policy, sandbox := "untrusted", "workspace-write"
	if t.Auto {
		policy = "on-request"
	}
	if !t.Write {
		sandbox = "read-only"
	}
	params := object{"cwd": t.Dir, "approvalPolicy": policy, "sandbox": sandbox}
	if t.Model != "" {
		params["model"] = t.Model
	}
	method := "thread/start"
	if t.Resume != "" {
		method = "thread/resume"
		params["threadId"], params["excludeTurns"] = t.Resume, true
	}
	var started struct{ Thread struct{ ID string } }
	if err := c.call(method, params, &started); err != nil {
		return "", a.failed(err.Error())
	}
	input := []object{{"type": "text", "text": t.Prompt}}
	for _, img := range t.Images {
		input = append(input, object{"type": "image", "url": "data:" + img.MediaType + ";base64," + img.Data})
	}
	if err := c.call("turn/start", object{"threadId": started.Thread.ID, "input": input}, nil); err != nil {
		return "", a.failed(err.Error())
	}
	for !finished {
		var m rpc
		if err := c.next(&m); err != nil {
			return "", err
		}
		if m.Method != "" {
			if err := c.handle(m); err != nil {
				return "", err
			}
		}
	}
	if failure != "" {
		return "", a.failed(failure)
	}
	return started.Thread.ID, nil
}

// failed passes on an agent's own explanation, such as a usage limit.
func (a Agent) failed(why string) error {
	why = strings.Join(strings.Fields(why), " ")
	if why == "" {
		return errProtocol
	}
	if len(why) > 300 {
		why = strings.ToValidUTF8(why[:300], "") + "…"
	}
	return fmt.Errorf("%s: %s", a.Name, why)
}
