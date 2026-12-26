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
				return &ChatAgent{w.Name, path, p, s.Workers[w.ID]}, nil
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
	if bytes.Contains(b, []byte("Authentication required")) {
		n.cancel(errors.New("open Antigravity on the host, run agy login and retry this message"))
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
		if a.provider == config.ProviderAntigravity && bytes.HasPrefix(scanner.Bytes(), []byte("Authentication required")) {
			_, _ = (signInNotice{stop}).Write(scanner.Bytes())
			break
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
