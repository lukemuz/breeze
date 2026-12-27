package agents

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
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
	return c.during(method, params, result, func() <-chan struct{} { return nil }, nil)
}

// during is call for something that takes long. It runs signaled whenever wake
// says so.
func (c *caller) during(method string, params, result any, wake func() <-chan struct{}, signaled func() error) error {
	c.id++
	want := fmt.Sprint(c.id)
	if err := c.send(c.message(object{"id": c.id, "method": method, "params": params})); err != nil {
		return err
	}
	for {
		var m rpc
		if woken, err := c.wait(&m, wake()); err != nil {
			return err
		} else if woken {
			if err := signaled(); err != nil {
				return err
			}
			continue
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
			IsDefault       bool
			Efforts         []struct{ ReasoningEffort string } `json:"supportedReasoningEfforts"`
		}
	}
	if err := c.call("model/list", object{}, &list); err != nil {
		return nil, err
	}
	var out []Model
	for _, m := range list.Data {
		var efforts []string
		for _, level := range m.Efforts {
			efforts = append(efforts, level.ReasoningEffort)
		}
		if !m.Hidden {
			out = append(out, Model{m.ID, m.DisplayName, efforts})
		}
		if m.IsDefault {
			out = append(out, Model{Default, "Default", efforts})
		}
	}
	return out, nil
}

type codexSkill struct {
	Name, Path, Description, ShortDescription string
	Enabled                                   bool
	Interface                                 struct{ ShortDescription string }
}

func (c *caller) skills(dir string) ([]codexSkill, error) {
	var list struct {
		Data []struct{ Skills []codexSkill }
	}
	err := c.call("skills/list", object{"cwds": []string{dir}}, &list)
	var out []codexSkill
	for _, d := range list.Data {
		for _, s := range d.Skills {
			if s.Enabled {
				out = append(out, s)
			}
		}
	}
	return out, err
}

// codexCommands lists the skills Codex has, and those commands of its terminal
// app that it also offers to other apps.
func (a Agent) codexCommands(ctx context.Context, dir string) ([]Command, error) {
	c, err := a.codex(ctx, dir, nil)
	if err != nil {
		return nil, err
	}
	defer c.done()
	skills, err := c.skills(dir)
	out := []Command{
		{Name: "compact", About: "Free up context by summarizing the conversation so far"},
		{Name: "review", Hint: "[what to look at]", About: "Review the uncommitted changes, or what you describe"},
	}
	for _, s := range skills {
		out = append(out, Command{Name: s.Name, About: cmp.Or(s.Interface.ShortDescription, s.ShortDescription, s.Description)})
	}
	return out, err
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
		rest, ok := strings.CutPrefix(command, shell+" -lc ")
		if !ok {
			rest, ok = strings.CutPrefix(command, shell+" -c ")
		}
		if ok {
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
	var lastOut time.Time
	working := func() bool {
		for _, i := range changes {
			if i.Type == "mcpToolCall" || len(i.steps()) > 0 {
				return true
			}
		}
		return false
	}
	now := rules{t: t, auto: t.Auto()}
	var finished, stopped, talking, spoke bool
	var failure string
	var turn struct{ Turn struct{ ID string } }
	approve := func(m rpc, step Step) error {
		now.stopping = now.stopping || now.loosened()
		if now.stopping {
			return c.reply(m, object{"decision": "cancel"}) // This also stops the turn.
		}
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
				ID, Status string
				Error      *struct{ Message string }
			}
		}
		_ = json.Unmarshal(m.Params, &e)
		switch m.Method {
		case "turn/started":
			turn.Turn.ID = cmp.Or(turn.Turn.ID, e.Turn.ID) // Compacting does not return it.
		case "item/agentMessage/delta":
			talking = true
			t.Delta(e.Delta)
		case "item/commandExecution/outputDelta":
			if e.Delta != "" {
				item := changes[e.ItemID]
				item.Output += e.Delta
				if len(item.Output) > 2400 {
					item.Output = strings.ToValidUTF8(item.Output[len(item.Output)-1200:], "")
				}
				changes[e.ItemID] = item
				if t.Output != nil && time.Since(lastOut) >= 350*time.Millisecond {
					lastOut = time.Now()
					tail := item.Output
					if len(tail) > 1200 {
						tail = strings.ToValidUTF8(tail[len(tail)-1200:], "")
					}
					t.Output(tail)
				}
			}
		case "item/started":
			changes[e.Item.ID] = e.Item
			for _, s := range e.Item.steps() {
				t.Doing(s)
			}
		case "item/completed":
			if e.Item.Type == "agentMessage" {
				talking = false
				if strings.TrimSpace(e.Item.Text) != "" {
					spoke = true
					t.Said(e.Item.Text)
				}
			}
			delete(changes, e.Item.ID)
			for _, s := range e.Item.steps() {
				now.idle = time.Now()
				if !now.stopping || e.Item.Status != "declined" {
					t.Did(s)
				}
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
			// A new message can make it move on from a command it started.
			for _, item := range changes {
				if item.Type == "commandExecution" {
					item.Output = "(Codex did not wait for the result.)"
					for _, s := range item.steps() {
						t.Did(s)
					}
				}
			}
			clear(changes)
			stopped = now.stopping && e.Turn.Status == "interrupted"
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

	// Asking covers every edit and command, and it is the user who answers.
	// Codex would otherwise let a model of its own decide. Auto works freely
	// inside Codex's own sandbox and asks to leave it.
	policy := func() string {
		if now.auto {
			return "on-request"
		}
		return "untrusted"
	}
	params := object{"cwd": t.Dir, "approvalPolicy": policy(), "approvalsReviewer": "user"}
	const limited = "breeze"
	if t.Write {
		params["sandbox"] = "workspace-write"
	} else {
		// Its read-only sandbox can read every file the user can. This one
		// sees the system, itself and the linked folders.
		files := object{":minimal": "read", t.Dir: "read"}
		if exe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", c.cmd.Process.Pid)); err == nil {
			files[filepath.Dir(exe)] = "read"
		}
		for _, dir := range t.Look {
			files[dir] = "read"
		}
		params["config"] = object{"default_permissions": limited, "permissions": object{limited: object{"filesystem": files}}}
	}
	if t.Model != "" {
		params["model"] = t.Model
	}
	method := "thread/start"
	if t.Resume != "" {
		method = "thread/resume"
		params["threadId"], params["excludeTurns"] = t.Resume, true
	}
	var started struct {
		Thread  struct{ ID string }
		Profile struct{ ID string } `json:"activePermissionProfile"`
	}
	if err := c.call(method, params, &started); err != nil {
		return "", a.failed(err.Error())
	}
	if !t.Write && started.Profile.ID != limited {
		return "", errors.New("this version of Codex cannot be kept to a chat's folders. Update Codex, then retry")
	}
	tell := func(method string, m Message, more ...object) error {
		input := append([]object{{"type": "text", "text": m.Text}}, more...)
		for _, img := range m.Images {
			input = append(input, object{"type": "image", "url": "data:" + img.MediaType + ";base64," + img.Data})
		}
		params := object{"threadId": started.Thread.ID, "input": input}
		if method == "turn/steer" {
			params["expectedTurnId"] = turn.Turn.ID
			return c.call(method, params, nil)
		}
		finished, stopped, talking, failure = false, false, false, ""
		params["approvalPolicy"] = policy()
		if t.Effort != "" {
			params["effort"] = t.Effort // It also holds for later turns.
		}
		return c.call(method, params, &turn)
	}
	// It reads no messages while it reviews or compacts. They are answered next.
	deaf := false
	begin := func() error {
		if t.Command == "" {
			return tell("turn/start", Message{Text: t.Prompt, Images: t.Images})
		}
		background := object{"type": "message", "role": "user", "content": []object{{"type": "input_text", "text": t.Prompt}}}
		if err := c.call("thread/inject_items", object{"threadId": started.Thread.ID, "items": []object{background}}, nil); err != nil {
			return err
		}
		name, rest := strings.TrimPrefix(t.Command, "/"), ""
		if at := strings.IndexFunc(name, unicode.IsSpace); at >= 0 {
			name, rest = name[:at], strings.TrimSpace(name[at:])
		}
		switch name {
		case "compact":
			deaf = true
			return c.call("thread/compact/start", object{"threadId": started.Thread.ID}, nil)
		case "review":
			deaf = true
			target := object{"type": "uncommittedChanges"}
			if rest != "" {
				target = object{"type": "custom", "instructions": rest}
			}
			return c.call("review/start", object{"threadId": started.Thread.ID, "target": target}, &turn)
		}
		skills, err := c.skills(t.Dir)
		if err != nil {
			return err
		}
		at := slices.IndexFunc(skills, func(s codexSkill) bool { return s.Name == name })
		if at < 0 {
			return errors.New("there is no skill called " + name)
		}
		return tell("turn/start", Message{Text: strings.TrimSpace("$" + name + " " + rest), Images: t.Images}, object{"type": "skill", "name": name, "path": skills[at].Path})
	}
	if err := begin(); err != nil {
		return "", a.failed(err.Error())
	}
	for !finished || stopped {
		if stopped {
			now.again()
			if err := tell("turn/start", Message{Text: goOn}); err != nil {
				return "", a.failed(err.Error())
			}
			continue
		}
		var more <-chan struct{}
		if !talking { // Let it finish the sentence.
			more = now.wake(working())
		}
		var m rpc
		signaled, err := c.wait(&m, more)
		if err != nil {
			return "", err
		}
		if signaled && now.stop(working()) {
			now.stopping = true
			if err := c.call("turn/interrupt", object{"threadId": started.Thread.ID, "turnId": turn.Turn.ID}, nil); err != nil && !finished {
				return "", a.failed("could not start asking first. Send a message to continue")
			}
			continue
		}
		if signaled && deaf {
			continue
		}
		if signaled {
			m, ok, err := t.Next()
			if err != nil {
				return "", err
			}
			if ok && tell("turn/steer", m) != nil {
				// It just finished, so this is a new question.
				if err := tell("turn/start", m); err != nil {
					return "", a.failed(err.Error())
				}
			}
			continue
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
	if t.Command != "" && !spoke {
		t.Said(quiet(t.Command))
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
