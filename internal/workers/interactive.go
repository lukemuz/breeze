package workers

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/lukemuz/breeze/internal/config"
)

// Permission is called only when the CLI asks its host for a decision.
// Even in auto mode a prompt that reaches the host needs a human answer.
type Permission func(context.Context, string, string) (bool, error)

type wireObject = map[string]any

type agentPipe struct {
	ctx       context.Context
	in        *json.Encoder
	out       *bufio.Scanner
	remaining int
	approve   Permission
	stream    func(string)
}

var errProtocol = errors.New("the installed agent did not finish the session. Check its version, sign-in and permission mode, then retry")

func (p *agentPipe) next(event any) error {
	for p.out.Scan() {
		line := p.out.Bytes()
		p.remaining -= len(line)
		if p.remaining < 0 {
			return errProtocol
		}
		if len(line) > 0 && line[0] == '{' && json.Unmarshal(line, event) == nil {
			return nil
		}
	}
	return errProtocol
}

func (p *agentPipe) send(message any) error {
	if p.ctx.Err() != nil || p.in.Encode(message) != nil {
		return errProtocol
	}
	return nil
}

// WorkspaceTurn keeps stdin open while the model works, so permission
// requests can be answered in the same process and session that issued them.
func (a *ChatAgent) WorkspaceTurn(parent context.Context, dir, resume, prompt string, project, auto bool, approve Permission, stream func(string)) (string, string, error) {
	if resume != "" && !sessionID.MatchString(resume) || approve == nil {
		return "", "", errProtocol
	}
	ctx, cancel := context.WithTimeout(parent, JobTimeout(a.cfg))
	defer cancel()
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	var args []string
	switch a.provider {
	case config.ProviderClaudeCode:
		mode := "manual"
		if auto {
			mode = "auto"
		}
		args = []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose", "--include-partial-messages", "--permission-mode", mode, "--permission-prompt-tool", "stdio", "--safe-mode", "--strict-mcp-config", "--disable-slash-commands"}
		if !project {
			args = append(args, "--tools", "Read,Glob,Grep")
		}
		if a.cfg.Model != "" {
			args = append(args, "--model", a.cfg.Model)
		}
		if resume != "" {
			args = append(args, "--resume", resume)
		}
	case config.ProviderAntigravity:
		args = []string{"acp", "--sandbox", "--include-default-customizations=false"}
	default:
		return "", "", errProtocol
	}
	cmd := exec.CommandContext(ctx, a.path, args...)
	cmd.Dir = dir
	if a.provider == config.ProviderAntigravity {
		cmd.Stderr = signInNotice{stop}
	}
	prepareCommand(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return "", "", errProtocol
	}
	defer in.Close()
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", "", errProtocol
	}
	if err = cmd.Start(); err != nil {
		return "", "", fmt.Errorf("could not start %s", a.name)
	}
	defer func() {
		_ = in.Close()
		stop(nil)
		_ = cmd.Wait()
	}()
	closeOnCancel := context.AfterFunc(ctx, func() { _ = out.Close() })
	defer closeOnCancel()
	p := agentPipe{ctx: ctx, in: json.NewEncoder(in), out: bufio.NewScanner(out), remaining: 32 << 20, approve: approve, stream: stream}
	p.out.Buffer(nil, 4<<20)
	var text, id string
	if a.provider == config.ProviderClaudeCode {
		text, id, err = p.claude(prompt)
	} else {
		mode := "default"
		if auto {
			mode = "auto"
		} else if !project {
			mode = "plan"
		}
		text, id, err = p.antigravity(dir, resume, prompt, mode, a.cfg.Model)
	}
	if ctx.Err() != nil {
		return "", "", context.Cause(ctx)
	}
	if err != nil {
		return "", "", err
	}
	if !sessionID.MatchString(id) || resume != "" && id != resume || strings.TrimSpace(text) == "" {
		return "", "", errProtocol
	}
	return text, id, nil
}

func (p *agentPipe) claude(prompt string) (string, string, error) {
	if err := p.send(wireObject{"type": "user", "message": wireObject{"role": "user", "content": prompt}}); err != nil {
		return "", "", err
	}
	var result chatResult
	for {
		var raw json.RawMessage
		if err := p.next(&raw); err != nil {
			return "", "", err
		}
		var event struct {
			Type    string
			ID      string `json:"request_id"`
			Request struct {
				Subtype string
				Tool    string `json:"tool_name"`
				Input   json.RawMessage
			}
		}
		if json.Unmarshal(raw, &event) != nil {
			return "", "", errProtocol
		}
		switch event.Type {
		case "control_request":
			r := event.Request
			if r.Subtype != "can_use_tool" || r.Tool == "" || event.ID == "" || len(r.Input) == 0 {
				return "", "", errProtocol
			}
			ok, err := p.approve(p.ctx, r.Tool, string(r.Input))
			if err != nil {
				return "", "", err
			}
			decision := wireObject{"behavior": "deny", "message": "The user declined this action."}
			if ok {
				decision = wireObject{"behavior": "allow", "updatedInput": r.Input}
			}
			if err := p.send(wireObject{"type": "control_response", "response": wireObject{"subtype": "success", "request_id": event.ID, "response": decision}}); err != nil {
				return "", "", err
			}
		case "stream_event", "result":
			result.event(config.ProviderClaudeCode, raw, p.stream)
			if event.Type == "result" {
				return result.text, result.id, nil
			}
		}
	}
}

type acpMessage struct {
	ID     json.RawMessage
	Method string
	Params struct {
		Session string `json:"sessionId"`
		Update  struct {
			Kind    string `json:"sessionUpdate"`
			Content struct{ Type, Text string }
		}
		Tool    json.RawMessage `json:"toolCall"`
		Options []struct{ Kind, OptionID string }
	}
	Result struct {
		Session string `json:"sessionId"`
		Stop    string `json:"stopReason"`
	}
	Error json.RawMessage
}

func (p *agentPipe) acpPermission(m acpMessage) error {
	var call struct{ Title string }
	if json.Unmarshal(m.Params.Tool, &call) != nil || call.Title == "" {
		return errProtocol
	}
	var allow, deny string
	for _, o := range m.Params.Options {
		switch o.Kind {
		case "allow_once":
			allow = o.OptionID
		case "reject_once":
			deny = o.OptionID
		}
	}
	outcome := wireObject{"outcome": "cancelled"}
	if allow != "" {
		yes, err := p.approve(p.ctx, call.Title, string(m.Params.Tool))
		if err != nil {
			return err
		}
		choice := deny
		if yes {
			choice = allow
		}
		if choice != "" {
			outcome = wireObject{"outcome": "selected", "optionId": choice}
		}
	}
	return p.send(wireObject{"jsonrpc": "2.0", "id": m.ID, "result": wireObject{"outcome": outcome}})
}

func (p *agentPipe) antigravity(dir, resume, prompt, mode, model string) (string, string, error) {
	var answer strings.Builder
	var session string
	id := 0
	call := func(method string, params wireObject) error {
		id++
		if err := p.send(wireObject{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
			return err
		}
		for {
			var m acpMessage
			if err := p.next(&m); err != nil {
				return err
			}
			switch m.Method {
			case "":
				if string(m.ID) != fmt.Sprint(id) || len(m.Error) > 0 {
					return errProtocol
				}
				if method == "session/new" {
					session = m.Result.Session
				}
				if method == "session/resume" {
					if m.Result.Session != "" && m.Result.Session != resume {
						return errProtocol
					}
					session = resume
				}
				if method == "session/prompt" && m.Result.Stop != "end_turn" {
					return errProtocol
				}
				return nil
			case "session/update":
				u := m.Params.Update
				if method == "session/prompt" && m.Params.Session == session && u.Kind == "agent_message_chunk" && u.Content.Type == "text" {
					answer.WriteString(u.Content.Text)
					p.stream(u.Content.Text)
				}
			case "session/request_permission":
				if method != "session/prompt" || m.Params.Session != session || len(m.ID) == 0 {
					return errProtocol
				}
				if err := p.acpPermission(m); err != nil {
					return err
				}
			default:
				if len(m.ID) > 0 {
					if err := p.send(wireObject{"jsonrpc": "2.0", "id": m.ID, "error": wireObject{"code": -32601, "message": "Unsupported client method"}}); err != nil {
						return err
					}
				}
			}
		}
	}
	if err := call("initialize", wireObject{"protocolVersion": 1, "clientCapabilities": wireObject{}}); err != nil {
		return "", "", err
	}
	params := wireObject{"cwd": dir, "mcpServers": []string{}}
	method := "session/new"
	if resume != "" {
		params["sessionId"] = resume
		method = "session/resume"
	}
	if err := call(method, params); err != nil {
		return "", "", err
	}
	if !sessionID.MatchString(session) {
		return "", "", errProtocol
	}
	if err := call("session/set_mode", wireObject{"sessionId": session, "modeId": mode}); err != nil {
		return "", "", errors.New("Antigravity could not select the requested permission mode")
	}
	if model != "" {
		if err := call("session/set_model", wireObject{"sessionId": session, "modelId": model}); err != nil {
			return "", "", errors.New("Antigravity could not select this model. Try another model")
		}
	}
	if err := call("session/prompt", wireObject{"sessionId": session, "prompt": []wireObject{{"type": "text", "text": prompt}}}); err != nil {
		return "", "", err
	}
	return answer.String(), session, nil
}
