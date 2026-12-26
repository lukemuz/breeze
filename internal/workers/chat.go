package workers

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/lukemuz/breeze/internal/config"
)

// ChatAgent runs the user's installed CLI as the conversation owner. It
// never inherits a background job's workspace, edit mode or granted tools.
type ChatAgent struct {
	name, path string
	provider   config.ProviderKind
	cfg        config.WorkerConfig
}

func (m *Manager) ChatAgent(s config.Settings) (*ChatAgent, error) {
	p := s.Provider
	for _, w := range m.Detect(s) {
		if p.IsCLI() && w.ID == string(p) && w.Installed && w.Enabled && w.Chat {
			path, err := exec.LookPath(w.Binary)
			if err == nil && path == w.BinaryPath {
				cfg := s.Workers[w.ID]
				cfg.Model = cfg.EffectiveChatModel()
				if cfg.Model == "default" {
					cfg.Model = ""
				}
				return &ChatAgent{w.Name, path, p, cfg}, nil
			}
		}
	}
	return nil, errors.New("this agent is unavailable. Check installation and chat access in Settings on the host, or choose another model")
}

// Antigravity can wait indefinitely for an interactive login, even with
// stdin closed. Return actionable instructions without leaking its login URL.
type signInNotice struct {
	cancel context.CancelCauseFunc
}

func (n signInNotice) Write(b []byte) (int, error) {
	if bytes.Contains(bytes.ToLower(b), []byte("authentication required")) {
		n.cancel(errors.New("run agy login on the host computer, then retry this message"))
	}
	return len(b), nil
}

// Chat only sees explicitly supplied context. Use a separate permission
// policy even if the user allows edits for approved coding jobs.
const planSettings = `{"permissions":{"deny":["command(*)","unsandboxed(*)","read_file(*)","write_file(*)","read_url(*)","execute_url(*)","download_url(*)","mcp(*)"]}}`

var sessionID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$`)

func (a *ChatAgent) Turn(ctx context.Context, dir, resume, prompt string, stream func(string)) (answer, id string, err error) {
	ctx, cancel := context.WithTimeout(ctx, JobTimeout(a.cfg))
	defer cancel()
	args := []string{"--output-format", "stream-json", "--disable-slash-commands"}
	resumeFlag := "--resume"
	switch a.provider {
	case config.ProviderClaudeCode:
		args = append(args, "-p", "--verbose", "--include-partial-messages", "--restricted", "--tools", "", "--strict-mcp-config", "--permission-mode", "dontAsk")
	case config.ProviderAntigravity:
		args = append(args, "--input-format", "stream-json", "--no-server", "--mode", "plan", "--sandbox", "--settings", planSettings)
		resumeFlag = "--conversation"
		line, err := json.Marshal(map[string]any{"event": "user", "message": map[string]string{"content": prompt}})
		if err != nil {
			return "", "", err
		}
		prompt = string(line)
	default:
		return "", "", errors.New("unknown chat agent")
	}
	if a.cfg.Model != "" {
		args = append(args, "--model", a.cfg.Model)
	}
	if resume != "" {
		if !sessionID.MatchString(resume) {
			return "", "", errors.New("invalid saved agent session. Retry to start a fresh session")
		}
		args = append(args, resumeFlag, resume)
	}
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	cmd := exec.CommandContext(ctx, a.path, args...)
	if a.provider == config.ProviderAntigravity {
		cmd.Stderr = signInNotice{stop}
	}
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(prompt + "\n")
	prepareCommand(cmd)
	// Never include raw diagnostics in chat. They can contain local paths,
	// prompt text, authentication links or credentials.
	output, err := cmd.StdoutPipe()
	if err != nil {
		return "", "", err
	}
	if err = cmd.Start(); err != nil {
		return "", "", fmt.Errorf("could not start %s on this computer", a.name)
	}
	scanner := bufio.NewScanner(output)
	scanner.Buffer(nil, 4<<20)
	size := 0
	var result chatResult
	for scanner.Scan() {
		size += len(scanner.Bytes())
		if size > 32<<20 {
			break
		}
		if a.provider == config.ProviderAntigravity && !bytes.HasPrefix(scanner.Bytes(), []byte("{")) {
			_, _ = (signInNotice{stop}).Write(scanner.Bytes())
			continue
		}
		result.event(a.provider, scanner.Bytes(), stream)
	}
	if scanner.Err() != nil || size > 32<<20 {
		cancel()
		_ = cmd.Wait()
		return "", "", fmt.Errorf("%s returned too much output", a.name)
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		return "", "", context.Cause(ctx)
	}
	if err != nil || !sessionID.MatchString(result.id) || strings.TrimSpace(result.text) == "" || resume != "" && resume != result.id {
		return "", "", fmt.Errorf("%s did not finish. Check its version and sign-in on the host. Retry to start a fresh session with this chat", a.name)
	}
	return result.text, result.id, nil
}

type chatResult struct{ id, text string }

// Forward only assistant text deltas. The CLI's completed result, never
// its progress, tool output or thinking, becomes the saved reply.
func (r *chatResult) event(p config.ProviderKind, line []byte, stream func(string)) {
	if p == config.ProviderClaudeCode {
		var e struct {
			Type, Subtype, Result string
			ID                    string `json:"session_id"`
			Error                 bool   `json:"is_error"`
			Parent                string `json:"parent_tool_use_id"`
			Event                 struct {
				Type  string
				Delta struct{ Type, Text string }
			}
		}
		if json.Unmarshal(line, &e) != nil || e.Parent != "" {
			return
		}
		if e.Type == "stream_event" && e.Event.Type == "content_block_delta" && e.Event.Delta.Type == "text_delta" {
			stream(e.Event.Delta.Text)
		}
		if e.Type == "result" && !e.Error && e.Subtype == "success" {
			r.id, r.text = e.ID, e.Result
		}
		return
	}
	var e struct {
		Event string
		Step  struct {
			Type string `json:"step_type"`
			Text string `json:"text_delta"`
		} `json:"step_update"`
		Result struct {
			ID               string `json:"conversation_id"`
			Status, Response string
		}
	}
	if json.Unmarshal(line, &e) != nil {
		return
	}
	if e.Event == "step_update" && e.Step.Type == "agent_response" {
		stream(e.Step.Text)
	}
	if e.Event == "result" && e.Result.Status == "SUCCESS" {
		r.id, r.text = e.Result.ID, e.Result.Response
	}
}

func (a *ChatAgent) Name() string { return a.name }

type AgentModel struct{ ID, Name string }

var agentModelID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/-]{0,149}$`)

// Models requests catalog metadata only. Do not expose raw CLI diagnostics,
// which can contain authentication links, paths or account information.
func (a *ChatAgent) Models(ctx context.Context) ([]AgentModel, error) {
	unavailable := fmt.Errorf("Could not list %s models. Check sign-in on the host and reopen the picker.", a.name)
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	switch a.provider {
	case config.ProviderAntigravity:
		cmd = exec.CommandContext(ctx, a.path, "models")
	case config.ProviderClaudeCode:
		cmd = exec.CommandContext(ctx, a.path, "--print", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose", "--restricted", "--no-session-persistence", "--tools", "", "--strict-mcp-config", "--permission-mode", "dontAsk", "--disable-slash-commands")
		cmd.Stdin = strings.NewReader(`{"type":"control_request","request_id":"models","request":{"subtype":"initialize"}}` + "\n")
	default:
		return nil, unavailable
	}
	prepareCommand(cmd)
	out, err := cmd.Output()
	if err != nil {
		return nil, unavailable
	}
	var models []AgentModel
	seen := map[string]bool{"default": true}
	add := func(id, name string) {
		name = strings.TrimSpace(name)
		if !agentModelID.MatchString(id) || seen[id] || name == "" || len(name) > 160 || strings.ContainsAny(name, "\x1b\t\r\n") {
			return
		}
		seen[id] = true
		models = append(models, AgentModel{id, name})
	}
	for line := range strings.SplitSeq(string(out), "\n") {
		if a.provider == config.ProviderAntigravity {
			if id, name, ok := strings.Cut(strings.TrimSpace(line), "\t"); ok {
				add(id, name)
			}
			continue
		}
		var event struct {
			Type     string
			Response struct {
				RequestID string `json:"request_id"`
				Response  struct {
					Models []struct{ Value, DisplayName string }
				}
			}
		}
		if json.Unmarshal([]byte(line), &event) == nil && event.Type == "control_response" && event.Response.RequestID == "models" {
			for _, model := range event.Response.Response.Models {
				add(model.Value, model.DisplayName)
			}
		}
	}
	if len(models) == 0 {
		return nil, unavailable
	}
	return models, nil
}
