// Package goals implements standing responsibilities that Breeze keeps working
// on between conversations: a goal has an objective, a Markdown notes file that
// acts as its working memory, a schedule, a tool allowlist and a run log.
//
// The package owns storage, scheduling and outcome handling. The actual model
// call is supplied by the caller as an Executor, which keeps this package free
// of any provider or prompt details.
package goals

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Status is a goal's lifecycle state.
type Status string

const (
	StatusWaiting   Status = "waiting_approval"
	StatusWorking   Status = "working"
	StatusActive    Status = "active"
	StatusPaused    Status = "paused"
	StatusNeedsUser Status = "needs_user"
	StatusDone      Status = "done"
	StatusFailed    Status = "failed"
)

// Valid reports whether s is a known status.
func (s Status) Valid() bool {
	switch s {
	case StatusWaiting, StatusWorking, StatusActive, StatusPaused, StatusNeedsUser, StatusDone, StatusFailed:
		return true
	}
	return false
}

// Outcome is what a run reports.
type Outcome string

const (
	OutcomeApproval   Outcome = "approval"
	OutcomeProgress   Outcome = "progress"
	OutcomeNothingNew Outcome = "nothing_new"
	OutcomeNeedsUser  Outcome = "needs_user"
	OutcomeDone       Outcome = "done"
	OutcomeBlocked    Outcome = "blocked"
	// OutcomeError is recorded by the runner when the executor fails or the
	// model never files a report. Models cannot report it themselves.
	OutcomeError Outcome = "error"
)

// ReportableOutcomes are the values a model may pass to goal_report.
var ReportableOutcomes = []Outcome{OutcomeProgress, OutcomeNothingNew, OutcomeNeedsUser, OutcomeDone, OutcomeBlocked}

// Tool names a goal may be granted. "clock" and the goal_report tool are always available.
const (
	ToolWeb    = "web"    // web_fetch (public addresses only)
	ToolMemory = "memory" // memory_read
)

// KnownTools lists the grantable tools in M1.
var KnownTools = []string{ToolWeb, ToolMemory}

// Duration marshals as a Go duration string ("1h30m0s") and also accepts a
// bare number of minutes when unmarshalling.
type Duration time.Duration

// D returns the time.Duration value.
func (d Duration) D() time.Duration { return time.Duration(d) }

// Human formats the duration for people and prompts: "6h", "30m", "1d", "1w".
func (d Duration) Human() string {
	td := time.Duration(d)
	if td <= 0 {
		return "0m"
	}
	units := []struct {
		size time.Duration
		name string
	}{{7 * 24 * time.Hour, "w"}, {24 * time.Hour, "d"}, {time.Hour, "h"}, {time.Minute, "m"}}
	for _, u := range units {
		if td%u.size == 0 {
			return fmt.Sprintf("%d%s", td/u.size, u.name)
		}
	}
	return td.Round(time.Minute).String()
}

func (d Duration) MarshalJSON() ([]byte, error) {
	return json.Marshal(time.Duration(d).String())
}

func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		parsed, err := ParseInterval(s)
		if err != nil {
			return err
		}
		*d = Duration(parsed)
		return nil
	}
	var mins float64
	if err := json.Unmarshal(b, &mins); err != nil {
		return fmt.Errorf("duration must be a string like \"2h\" or a number of minutes")
	}
	*d = Duration(time.Duration(mins * float64(time.Minute)))
	return nil
}

// ParseInterval parses Go durations plus "d" (days) and "w" (weeks) suffixes,
// e.g. "90m", "2h", "1d", "2w".
func ParseInterval(s string) (time.Duration, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return 0, nil
	}
	for suffix, unit := range map[string]time.Duration{"d": 24 * time.Hour, "w": 7 * 24 * time.Hour} {
		if strings.HasSuffix(s, suffix) {
			n, err := strconv.ParseFloat(strings.TrimSuffix(s, suffix), 64)
			if err != nil {
				return 0, fmt.Errorf("invalid interval %q", s)
			}
			return time.Duration(n * float64(unit)), nil
		}
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("invalid interval %q (use e.g. 30m, 2h, 1d)", s)
	}
	return d, nil
}

// Budget caps how much work a goal may do.
type Budget struct {
	MaxRunsPerDay   int `json:"max_runs_per_day"`
	MaxTokensPerDay int `json:"max_tokens_per_day,omitempty"`
	MaxIter         int `json:"max_iter"`
}

// Defaults applied when fields are zero.
const (
	DefaultMaxRunsPerDay = 48
	DefaultMaxIter       = 6
	DefaultMinInterval   = time.Hour
	DefaultMaxInterval   = 24 * time.Hour
	FloorInterval        = 5 * time.Minute
	// FailAfterErrors consecutive errors move a goal to StatusFailed.
	FailAfterErrors = 3
)

// Evidence is produced by the tool, never by the model.
type Evidence struct {
	CheckedAt string `json:"checked_at,omitempty"`
	Request   string `json:"request_digest,omitempty"`
	URL       string `json:"url"`
	Digest    string `json:"digest,omitempty"`
	Preview   string `json:"preview,omitempty"`
	Error     string `json:"error,omitempty"`
}

// Action is a single-use proposal. A running action is never replayed after restart.
type Action struct {
	Original          string    `json:"original,omitempty"`
	Previous          string    `json:"previous,omitempty"`
	Verification      string    `json:"verification,omitempty"`
	AppRevision       string    `json:"app_revision,omitempty"`
	Before            string    `json:"before,omitempty"`
	Tool              string    `json:"tool,omitempty"`
	Target            string    `json:"target,omitempty"`
	ID                string    `json:"id"`
	Kind              string    `json:"kind"`
	Input             string    `json:"input"`
	State             string    `json:"state"`
	Mode              string    `json:"mode,omitempty"`
	Folder            string    `json:"folder,omitempty"`
	Revision          string    `json:"revision,omitempty"`
	ConnectorRevision string    `json:"connector_revision,omitempty"`
	Result            string    `json:"result,omitempty"`
	JobID             string    `json:"job_id,omitempty"`
	At                time.Time `json:"at"`
}

// CoverageGap preserves the missed deadline independently of later reports.
type CoverageGap struct {
	RunID    string     `json:"run_id"`
	Due      time.Time  `json:"due"`
	Attempt  time.Time  `json:"attempt"`
	Previous *time.Time `json:"previous,omitempty"`
	Reason   string     `json:"reason"`
}

// Goal is a standing responsibility.
type Goal struct {
	MCP           []string     `json:"mcp,omitempty"`
	HasMCPHistory bool         `json:"has_mcp_history,omitempty"`
	Inquiry       *Inquiry     `json:"inquiry,omitempty"`
	Comparison    *Comparison  `json:"comparison,omitempty"`
	PassageHash   string       `json:"passage_hash,omitempty"`
	PassageStart  int          `json:"passage_start,omitempty"`
	PassageSize   int          `json:"passage_size,omitempty"`
	DeferredFrom  *time.Time   `json:"deferred_from,omitempty"`
	LastGap       *CoverageGap `json:"last_gap,omitempty"`
	App           string       `json:"app,omitempty"`
	ID            string       `json:"id"`
	Title         string       `json:"title"`
	Objective     string       `json:"objective"`
	DoneWhen      string       `json:"done_when,omitempty"`
	Status        Status       `json:"status"`
	Tools         []string     `json:"tools"`
	DailyAt       string       `json:"daily_at,omitempty"`
	MinInterval   Duration     `json:"min_interval"`
	MaxInterval   Duration     `json:"max_interval"`
	NextRunAt     time.Time    `json:"next_run_at"`
	Budget        Budget       `json:"budget"`

	NoteID       string     `json:"note_id,omitempty"`
	Project      string     `json:"project,omitempty"`
	Profile      string     `json:"profile,omitempty"`
	Source       string     `json:"source,omitempty"`
	Worker       string     `json:"worker,omitempty"`
	Connector    string     `json:"connector,omitempty"`
	TokensToday  int        `json:"tokens_today"`
	Action       *Action    `json:"action,omitempty"`
	LastVerified *time.Time `json:"last_verified,omitempty"`
	LastDigest   string     `json:"last_digest,omitempty"`

	// Question is the open question for the user when Status is needs_user.
	Question string `json:"question,omitempty"`

	LastRun          *RunRecord `json:"last_run,omitempty"`
	LastSurfaced     string     `json:"last_surfaced,omitempty"`
	LastSurfacedAt   time.Time  `json:"last_surfaced_at,omitempty"`
	LastSurfacedHash string     `json:"last_surfaced_hash,omitempty"`

	ConsecutiveErrors int    `json:"consecutive_errors"`
	RunsToday         int    `json:"runs_today"`
	RunsDay           string `json:"runs_day,omitempty"`

	CreatedBy string    `json:"created_by"` // "user" | "assistant" | "migration"
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// PrivateContext prevents exposing information from a scoped goal in unrelated
// conversations and phone pushes, even after its tool grants are removed.
func (g Goal) PrivateContext() bool {
	return g.NoteID != "" || g.HasRestrictedSources()
}

// HasRestrictedSources identifies grants that remain private even if the
// goal's linked notebook document is separately available to Main Chat.
func (g Goal) HasRestrictedSources() bool {
	return g.HasMCPHistory || len(g.MCP) > 0 || g.App != "" || g.Connector != "" || g.Profile == "compare" || g.Profile == "local"
}

// HasTool reports whether the goal has been granted tool.
func (g Goal) HasTool(tool string) bool {
	for _, t := range g.Tools {
		if t == tool {
			return true
		}
	}
	return false
}

func (g *Goal) applyDefaults() {
	g.HasMCPHistory = g.HasMCPHistory || len(g.MCP) > 0
	if g.Status == "" {
		g.Status = StatusActive
	}
	if g.MinInterval <= 0 {
		g.MinInterval = Duration(DefaultMinInterval)
	}
	if g.MinInterval.D() < FloorInterval {
		g.MinInterval = Duration(FloorInterval)
	}
	if g.MaxInterval <= 0 {
		g.MaxInterval = Duration(max(DefaultMaxInterval, g.MinInterval.D()))
	}
	if g.MaxInterval < g.MinInterval {
		g.MaxInterval = g.MinInterval
	}
	if g.Budget.MaxRunsPerDay <= 0 {
		g.Budget.MaxRunsPerDay = DefaultMaxRunsPerDay
	}
	if g.Budget.MaxIter <= 0 {
		g.Budget.MaxIter = DefaultMaxIter
	}
	if g.Tools == nil {
		g.Tools = []string{}
	}
	g.Tools = normalizeTools(g.Tools)
}

func normalizeTools(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, t := range in {
		t = strings.TrimSpace(strings.ToLower(t))
		ok := false
		for _, k := range KnownTools {
			if t == k {
				ok = true
			}
		}
		if ok && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

// Report is what the model files through the goal_report tool.
type Report struct {
	Action      string  `json:"action,omitempty"`
	Input       string  `json:"input,omitempty"`
	Outcome     Outcome `json:"outcome"`
	Summary     string  `json:"summary"`
	NotesAppend string  `json:"notes_append,omitempty"`
	Question    string  `json:"question,omitempty"`
	NextCheck   string  `json:"next_check,omitempty"`
}

// Validate checks a model-filed report.
func (r Report) Validate() error {
	ok := false
	for _, o := range ReportableOutcomes {
		if r.Outcome == o {
			ok = true
		}
	}
	if !ok {
		return fmt.Errorf("outcome must be one of progress, nothing_new, needs_user, done, blocked (got %q)", r.Outcome)
	}
	if r.Outcome == OutcomeNeedsUser && strings.TrimSpace(r.Question) == "" {
		return fmt.Errorf("question is required when outcome is needs_user")
	}
	if r.Outcome != OutcomeNothingNew && strings.TrimSpace(r.Summary) == "" {
		return fmt.Errorf("summary is required unless outcome is nothing_new")
	}
	return nil
}

// RunRecord is one line of runs.jsonl.
type RunRecord struct {
	Offers           []Offer    `json:"offers,omitempty"`
	ScheduledFor     *time.Time `json:"scheduled_for,omitempty"`
	DelayReason      string     `json:"delay_reason,omitempty"`
	PreviousVerified *time.Time `json:"previous_verified,omitempty"`
	Evidence         []Evidence `json:"evidence,omitempty"`
	Action           *Action    `json:"action,omitempty"`
	ContextRevision  string     `json:"context_revision,omitempty"`
	ID               string     `json:"id"`
	GoalID           string     `json:"goal_id"`
	Trigger          string     `json:"trigger"` // "schedule" | "manual" | "answer"
	StartedAt        time.Time  `json:"started_at"`
	FinishedAt       time.Time  `json:"finished_at"`
	Model            string     `json:"model,omitempty"`
	Outcome          Outcome    `json:"outcome"`
	Summary          string     `json:"summary,omitempty"`
	Question         string     `json:"question,omitempty"`
	ToolCalls        []string   `json:"tool_calls,omitempty"`
	Surfaced         bool       `json:"surfaced"`
	Error            string     `json:"error,omitempty"`
	InputTokens      int        `json:"input_tokens,omitempty"`
	OutputTokens     int        `json:"output_tokens,omitempty"`
	NextRunAt        time.Time  `json:"next_run_at,omitempty"`
}

// RunInput is everything an Executor needs for one run.
type RunInput struct {
	Goal    Goal
	Notes   string
	Recent  []RunRecord // oldest first, at most RecentRuns
	Trigger string
	Now     time.Time
}

// RunOutput is what an Executor returns on success.
type RunOutput struct {
	Offers          []Offer
	Evidence        []Evidence
	Action          *Action
	ContextRevision string
	Report          Report
	Model           string
	ToolCalls       []string
	InputTokens     int
	OutputTokens    int
}

// Executor performs one model-driven run of a goal. It must return an error
// (never a fabricated report) when the provider is unconfigured or the model
// fails to file a valid report.
type Executor func(ctx context.Context, in RunInput) (RunOutput, error)

// RecentRuns is how many previous runs are passed to the executor.
const RecentRuns = 5
