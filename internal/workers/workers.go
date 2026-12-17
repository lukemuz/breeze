package workers

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/lukemuz/breeze/internal/config"
)

// DefaultTimeout is how long a delegated job may run when its worker has no
// limit configured. Real research or refactoring jobs take 10-30 minutes.
const DefaultTimeout = 30 * time.Minute

// MaxTimeout caps a configured limit so a job can never run unbounded.
const MaxTimeout = 4 * time.Hour

// JobTimeout returns how long one job for this worker may run.
func JobTimeout(cfg config.WorkerConfig) time.Duration {
	if cfg.TimeoutMinutes <= 0 {
		return DefaultTimeout
	}
	return min(time.Duration(cfg.TimeoutMinutes)*time.Minute, MaxTimeout)
}

func humanDuration(d time.Duration) string {
	if d%time.Hour == 0 {
		return fmt.Sprintf("%dh", d/time.Hour)
	}
	if d%time.Minute == 0 {
		return fmt.Sprintf("%dm", d/time.Minute)
	}
	return d.String()
}

// Spec describes an external CLI worker that Breeze can delegate heavy tasks to.
type Spec struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Binary      string `json:"binary"`
	Description string `json:"description"`
}

// KnownSpecs lists the supported official subscription CLI workers.
var KnownSpecs = []Spec{
	{
		ID:          "agy",
		Name:        "Antigravity CLI",
		Binary:      "agy",
		Description: "Delegates deep coding or research jobs to your local Antigravity CLI (agy -p).",
	},
	{
		ID:          "claude",
		Name:        "Claude Code",
		Binary:      "claude",
		Description: "Delegates coding, web research, or repo investigation to your local Claude Code CLI (claude -p).",
	},
	{
		ID:          "codex",
		Name:        "Codex CLI",
		Binary:      "codex",
		Description: "Delegates coding or analysis jobs to your local Codex CLI (codex exec).",
	},
}

// WorkerInfo is the UI-facing status of one CLI worker.
type WorkerInfo struct {
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	Binary          string            `json:"binary"`
	Installed       bool              `json:"installed"`
	BinaryPath      string            `json:"binary_path,omitempty"`
	Enabled         bool              `json:"enabled"`
	Mode            config.WorkerMode `json:"mode"`
	RequireApproval bool              `json:"require_approval"`
	TimeoutMinutes  int               `json:"timeout_minutes"`
	Description     string            `json:"description"`
}

// JobStatus represents a delegated worker job's lifecycle.
type JobStatus string

const (
	JobRunning  JobStatus = "running"
	JobDone     JobStatus = "done"
	JobFailed   JobStatus = "failed"
	JobCanceled JobStatus = "canceled"
)

// Job records one delegated CLI execution (or background run).
type Job struct {
	ID         string            `json:"id"`
	Worker     string            `json:"worker"`
	Mode       config.WorkerMode `json:"mode"`
	Prompt     string            `json:"prompt"`
	WorkDir    string            `json:"work_dir"`
	Status     JobStatus         `json:"status"`
	LastLog    string            `json:"last_log"`
	Summary    string            `json:"summary"`
	Error      string            `json:"error"`
	Logs       []string          `json:"logs"`
	StartedAt  string            `json:"started_at"`
	FinishedAt string            `json:"finished_at"`
}

// CommandRunner abstracts subprocess execution so tests can inject deterministic fake CLIs.
type CommandRunner func(ctx context.Context, binary string, args []string, dir string, onLine func(string)) (string, error)

// Manager detects installed CLIs, builds safe argv lists, and tracks active & past jobs.
type Manager struct {
	mu       sync.Mutex
	jobs     map[string]*Job
	cancels  map[string]context.CancelFunc
	order    []string
	runner   CommandRunner
	lookPath func(string) (string, error)
	onChange func(Job)
	// timeoutOverride replaces per-worker limits when set (tests only).
	timeoutOverride time.Duration
}

// NewManager creates a Manager using real OS subprocesses.
func NewManager(onChange func(Job)) *Manager {
	return &Manager{
		jobs:     make(map[string]*Job),
		cancels:  make(map[string]context.CancelFunc),
		runner:   defaultRunner,
		lookPath: exec.LookPath,
		onChange: onChange,
	}
}

// SetRunner overrides command execution (primarily for tests).
func (m *Manager) SetRunner(r CommandRunner, lookPath func(string) (string, error)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r != nil {
		m.runner = r
	}
	if lookPath != nil {
		m.lookPath = lookPath
	}
}

// Detect inspects PATH for all known CLI workers and merges current config toggles.
func (m *Manager) Detect(settings config.Settings) []WorkerInfo {
	m.mu.Lock()
	lp := m.lookPath
	m.mu.Unlock()

	out := make([]WorkerInfo, 0, len(KnownSpecs))
	for _, spec := range KnownSpecs {
		path, err := lp(spec.Binary)
		cfg := settings.Workers[spec.ID]
		if cfg.Mode == "" {
			cfg.Mode = config.WorkerModeReadOnly
		}
		out = append(out, WorkerInfo{
			ID:              spec.ID,
			Name:            spec.Name,
			Binary:          spec.Binary,
			Installed:       err == nil && path != "",
			BinaryPath:      path,
			Enabled:         cfg.Enabled,
			Mode:            cfg.Mode,
			RequireApproval: cfg.RequireApproval,
			TimeoutMinutes:  int(JobTimeout(cfg) / time.Minute),
			Description:     spec.Description,
		})
	}
	return out
}

// BuildArgs constructs official non-interactive headless argv for each supported CLI.
func BuildArgs(workerID, prompt string, cfg config.WorkerConfig) (string, []string, error) {
	prompt = SafePrompt(prompt)
	switch workerID {
	case "agy":
		args := []string{
			"-p", prompt,
			"--output-format", "stream-json",
			"--sandbox",
			"--disable-slash-commands",
		}
		switch cfg.Mode {
		case config.WorkerModeAcceptEdits:
			args = append(args, "--mode", "accept-edits")
		default:
			args = append(args, "--mode", "plan")
		}
		if cfg.Model != "" {
			args = append(args, "--model", cfg.Model)
		}
		return "agy", args, nil

	case "claude":
		args := []string{
			"-p", prompt,
			"--output-format", "stream-json",
			"--verbose",
			"--no-session-persistence",
		}
		switch cfg.Mode {
		case config.WorkerModeAcceptEdits:
			args = append(args, "--permission-mode", "acceptEdits")
		default:
			// dontAsk + explicit read/research allowlist prevents headless hangs or plan-mode spinning.
			args = append(args,
				"--permission-mode", "dontAsk",
				"--allowedTools", "Read,Glob,Grep,WebSearch,WebFetch",
			)
		}
		if cfg.Model != "" {
			args = append(args, "--model", cfg.Model)
		}
		return "claude", args, nil

	case "codex":
		args := []string{"exec", prompt, "--json"}
		switch cfg.Mode {
		case config.WorkerModeAcceptEdits:
			args = append(args, "--sandbox", "workspace-write")
		default:
			args = append(args, "--sandbox", "read-only")
		}
		if cfg.Model != "" {
			args = append(args, "--model", cfg.Model)
		}
		return "codex", args, nil

	default:
		return "", nil, fmt.Errorf("unknown worker %q", workerID)
	}
}

// SafePrompt keeps a prompt from being parsed as a command-line flag by the
// worker CLI (e.g. a prompt-injected "--dangerously-bypass-..." string).
func SafePrompt(prompt string) string {
	if strings.HasPrefix(strings.TrimLeft(prompt, " \t\r\n"), "-") {
		return "Task: " + strings.TrimLeft(prompt, " \t\r\n")
	}
	return prompt
}

func newJobID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "job_" + hex.EncodeToString(b[:])
}

// StartBackground launches a delegated worker job asynchronously and returns the initial Job immediately.
// onDone (optional) is invoked once the job finishes, fails, or is canceled.
func (m *Manager) StartBackground(workerID, prompt, workDir string, cfg config.WorkerConfig, onDone func(Job, error)) (Job, error) {
	bin, args, err := BuildArgs(workerID, prompt, cfg)
	if err != nil {
		return Job{}, err
	}

	m.mu.Lock()
	lp := m.lookPath
	runner := m.runner
	timeout := JobTimeout(cfg)
	if m.timeoutOverride > 0 {
		timeout = m.timeoutOverride
	}
	m.mu.Unlock()

	if _, err := lp(bin); err != nil {
		return Job{}, fmt.Errorf("worker %q (%s) is not installed on PATH", workerID, bin)
	}
	if workDir == "" {
		workDir = "."
	}
	absDir, _ := filepath.Abs(workDir)

	jobCtx, cancel := context.WithTimeout(context.Background(), timeout)
	job := &Job{
		ID:        newJobID(),
		Worker:    workerID,
		Mode:      cfg.Mode,
		Prompt:    prompt,
		WorkDir:   absDir,
		Status:    JobRunning,
		LastLog:   fmt.Sprintf("Starting %s...", workerID),
		StartedAt: time.Now().UTC().Format(time.RFC3339),
	}

	m.mu.Lock()
	m.jobs[job.ID] = job
	m.cancels[job.ID] = cancel
	m.order = append(m.order, job.ID)
	cb := m.onChange
	initialSnap := cloneJob(job)
	m.mu.Unlock()

	if cb != nil {
		cb(initialSnap)
	}

	go func() {
		defer func() {
			cancel()
			m.mu.Lock()
			delete(m.cancels, job.ID)
			m.mu.Unlock()
		}()

		onLine := func(line string) {
			summaryLine := extractStreamSnippet(line)
			if summaryLine == "" {
				return
			}
			m.mu.Lock()
			job.LastLog = summaryLine
			job.Logs = append(job.Logs, summaryLine)
			if len(job.Logs) > 30 {
				job.Logs = job.Logs[len(job.Logs)-30:]
			}
			snap := cloneJob(job)
			cb := m.onChange
			m.mu.Unlock()
			if cb != nil {
				cb(snap)
			}
		}

		output, runErr := runner(jobCtx, bin, args, absDir, onLine)

		m.mu.Lock()
		job.FinishedAt = time.Now().UTC().Format(time.RFC3339)
		if runErr != nil {
			switch {
			case errors.Is(jobCtx.Err(), context.DeadlineExceeded):
				job.Status = JobFailed
				job.Error = fmt.Sprintf("stopped at the %s time limit (change it in Settings → Coding CLIs)", humanDuration(timeout))
				job.LastLog = job.Error
			case errors.Is(jobCtx.Err(), context.Canceled):
				job.Status = JobCanceled
				job.Error = "canceled by user"
				job.LastLog = "Canceled"
			default:
				job.Status = JobFailed
				job.Error = runErr.Error()
				job.LastLog = truncate(runErr.Error(), 180)
			}
			if output != "" {
				job.Summary = truncate(strings.TrimSpace(output), 8000)
			}
		} else {
			job.Status = JobDone
			job.Summary = truncate(strings.TrimSpace(output), 8000)
			job.LastLog = "Completed"
		}
		finalSnap := cloneJob(job)
		cb := m.onChange
		m.mu.Unlock()

		if cb != nil {
			cb(finalSnap)
		}
		if onDone != nil {
			onDone(finalSnap, runErr)
		}
	}()

	return initialSnap, nil
}

// Run executes a delegated worker job synchronously until completion or cancellation.
func (m *Manager) Run(ctx context.Context, workerID, prompt, workDir string, cfg config.WorkerConfig) (Job, error) {
	doneCh := make(chan struct{})
	var finalJob Job
	var finalErr error

	started, err := m.StartBackground(workerID, prompt, workDir, cfg, func(j Job, runErr error) {
		finalJob = j
		finalErr = runErr
		close(doneCh)
	})
	if err != nil {
		return Job{}, err
	}

	select {
	case <-doneCh:
		return finalJob, finalErr
	case <-ctx.Done():
		_ = m.Cancel(started.ID)
		<-doneCh
		return finalJob, ctx.Err()
	}
}

// Cancel stops a running job if active.
func (m *Manager) Cancel(id string) error {
	m.mu.Lock()
	cancel, ok := m.cancels[id]
	m.mu.Unlock()
	if !ok {
		return fmt.Errorf("job %q is not running", id)
	}
	cancel()
	return nil
}

// CancelAll stops every running job (used on shutdown).
func (m *Manager) CancelAll() {
	m.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(m.cancels))
	for _, c := range m.cancels {
		cancels = append(cancels, c)
	}
	m.mu.Unlock()
	for _, c := range cancels {
		c()
	}
}

// ListJobs returns jobs newest first.
func (m *Manager) ListJobs() []Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Job, 0, len(m.jobs))
	for _, j := range m.jobs {
		out = append(out, cloneJob(j))
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].StartedAt > out[j].StartedAt
	})
	return out
}

func cloneJob(j *Job) Job {
	cp := *j
	if len(j.Logs) > 0 {
		cp.Logs = append([]string(nil), j.Logs...)
	}
	return cp
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "\n...(truncated)"
}

// extractStreamSnippet parses human-readable progress from Claude Code, Antigravity, and Codex JSONL streams.
func extractStreamSnippet(line string) string {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return ""
	}
	if !strings.HasPrefix(trimmed, "{") {
		return truncate(trimmed, 220)
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		return truncate(trimmed, 220)
	}

	evType, _ := obj["type"].(string)
	switch evType {
	case "rate_limit_event", "user":
		return ""
	case "system":
		if sub, _ := obj["subtype"].(string); sub == "init" {
			if model, _ := obj["model"].(string); model != "" {
				return fmt.Sprintf("Initialized (%s)", model)
			}
			return "Initialized"
		}
		return ""
	case "result":
		if r, _ := obj["result"].(string); strings.TrimSpace(r) != "" {
			return "Done: " + truncate(strings.TrimSpace(r), 180)
		}
		return "Completed"
	case "assistant":
		if msg, ok := obj["message"].(map[string]any); ok {
			if blocks, ok := msg["content"].([]any); ok {
				for _, raw := range blocks {
					blk, ok := raw.(map[string]any)
					if !ok {
						continue
					}
					bType, _ := blk["type"].(string)
					if bType == "tool_use" {
						name, _ := blk["name"].(string)
						if name != "" {
							return "Using tool: " + name
						}
					}
					if bType == "text" {
						if txt, _ := blk["text"].(string); strings.TrimSpace(txt) != "" {
							return truncate(strings.TrimSpace(txt), 180)
						}
					}
				}
			}
		}
		return ""
	}

	// Codex / Antigravity generic shapes
	if item, ok := obj["item"].(map[string]any); ok {
		if txt, _ := item["text"].(string); strings.TrimSpace(txt) != "" {
			return truncate(strings.TrimSpace(txt), 180)
		}
		if cmd, _ := item["command"].(string); strings.TrimSpace(cmd) != "" {
			return "Running: " + truncate(strings.TrimSpace(cmd), 140)
		}
	}
	for _, key := range []string{"result", "text", "delta"} {
		if s, ok := obj[key].(string); ok && strings.TrimSpace(s) != "" {
			return truncate(strings.TrimSpace(s), 180)
		}
	}
	if name, ok := obj["tool_name"].(string); ok && name != "" {
		return "Using tool: " + name
	}
	return ""
}

func extractFinalTextFromLine(line string) (isResult bool, text string) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return false, ""
	}
	if !strings.HasPrefix(trimmed, "{") {
		return false, trimmed
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		return false, trimmed
	}
	if r, ok := obj["result"].(string); ok && strings.TrimSpace(r) != "" {
		return true, r
	}
	// Claude nested assistant text
	if evType, _ := obj["type"].(string); evType == "assistant" {
		if msg, ok := obj["message"].(map[string]any); ok {
			if blocks, ok := msg["content"].([]any); ok {
				var parts []string
				for _, raw := range blocks {
					if blk, ok := raw.(map[string]any); ok && blk["type"] == "text" {
						if t, _ := blk["text"].(string); t != "" {
							parts = append(parts, t)
						}
					}
				}
				if len(parts) > 0 {
					return false, strings.Join(parts, "\n")
				}
			}
		}
	}
	// Codex item.text
	if item, ok := obj["item"].(map[string]any); ok {
		if t, ok := item["text"].(string); ok && strings.TrimSpace(t) != "" {
			return false, t
		}
	}
	if t, ok := obj["text"].(string); ok && strings.TrimSpace(t) != "" {
		return false, t
	}
	return false, ""
}

func defaultRunner(ctx context.Context, binary string, args []string, dir string, onLine func(string)) (string, error) {
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir = dir
	configureProcess(cmd)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", err
	}

	var mu sync.Mutex
	var lastResult string
	var textParts []string
	var stderrBuf strings.Builder

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for sc.Scan() {
			line := sc.Text()
			if onLine != nil {
				onLine(line)
			}
			isRes, txt := extractFinalTextFromLine(line)
			if txt == "" {
				continue
			}
			mu.Lock()
			if isRes {
				lastResult = txt
			} else {
				textParts = append(textParts, txt)
			}
			mu.Unlock()
		}
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(&stderrBuf, io.LimitReader(stderr, 32*1024))
	}()

	wg.Wait()
	waitErr := cmd.Wait()

	mu.Lock()
	out := lastResult
	if out == "" {
		out = strings.Join(textParts, "\n")
	}
	mu.Unlock()

	if waitErr != nil {
		errMsg := strings.TrimSpace(stderrBuf.String())
		if errMsg != "" {
			return out, fmt.Errorf("%w: %s", waitErr, errMsg)
		}
		return out, waitErr
	}
	return out, nil
}
