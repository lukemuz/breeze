// Package engine wires Breeze together: settings, memory, artifacts, goals,
// approvals, CLI workers, notifications and the luft agent loop. It exposes a
// small event bus that the HTTP server fans out over WebSocket.
package engine

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"path/filepath"
	"sync"
	"time"

	"github.com/lukemuz/breeze/internal/agenda"
	"github.com/lukemuz/breeze/internal/approvals"
	"github.com/lukemuz/breeze/internal/artifacts"
	"github.com/lukemuz/breeze/internal/briefing"
	"github.com/lukemuz/breeze/internal/chatgpt"
	"github.com/lukemuz/breeze/internal/chats"
	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/connectors"
	"github.com/lukemuz/breeze/internal/goals"
	"github.com/lukemuz/breeze/internal/inbox"
	"github.com/lukemuz/breeze/internal/memory"
	"github.com/lukemuz/breeze/internal/netguard"
	"github.com/lukemuz/breeze/internal/notebook"
	"github.com/lukemuz/breeze/internal/notify"
	"github.com/lukemuz/breeze/internal/projects"
	"github.com/lukemuz/breeze/internal/workers"
	"github.com/lukemuz/luft"
)

// ChatMessage is the UI-friendly flattened transcript row.
type ChatMessage struct {
	Suggestion *Suggestion     `json:"suggestion,omitempty"`
	Remembered []memory.Change `json:"remembered,omitempty"`
	Model      *ModelChoice    `json:"model,omitempty"`
	// Versions are the wordings of this user message, oldest first. Replies
	// are the answers to it, each named by its first message.
	Versions    *Versions        `json:"versions,omitempty"`
	Replies     *Versions        `json:"replies,omitempty"`
	ID          string           `json:"id"`
	Role        string           `json:"role"` // "user" | "assistant" | "activity"
	Body        string           `json:"body"`
	Attachments []ChatAttachment `json:"attachments,omitempty"`
	ToolName    string           `json:"tool_name,omitempty"`
	Target      string           `json:"target,omitempty"`
	ToolError   bool             `json:"tool_error,omitempty"`
	CreatedAt   string           `json:"created_at"`
}

// Versions lets the user flip between an edited or retried message's versions.
type Versions struct {
	IDs     []string `json:"ids"`
	Current int      `json:"current"`
}

// WireEvent is pushed over WebSocket /api/events to connected clients.
//
// Types: connected, token, tool_start, tool_end, turn_done, turn_error (chat,
// always tagged with SessionID); approval, job, artifact_updated,
// goal_run (Detail = "started" | "finished"), state_changed.
type WireEvent struct {
	Type      string `json:"type"`
	SessionID string `json:"session_id,omitempty"`
	GoalID    string `json:"goal_id,omitempty"`
	Text      string `json:"text,omitempty"`
	ToolName  string `json:"tool_name,omitempty"`
	Detail    string `json:"detail,omitempty"`
	Seq       int64  `json:"seq"`
	Time      string `json:"time"`
}

// Engine ties together all subsystems.
type Engine struct {
	Agenda      *agenda.Store
	Projects    *projects.Store
	ChatGPT     *chatgpt.Manager
	Connections *connectors.Manager
	DataDir     string
	Settings    *config.Store
	Memory      *memory.Store
	Notebook    *notebook.Store
	Artifacts   *artifacts.Store
	Approvals   *approvals.Broker
	Workers     *workers.Manager
	Goals       *goals.Store
	Runner      *goals.Runner
	Briefing    *briefing.Store
	summary     summaryCache
	catalog     modelCatalog
	Inbox       *inbox.Store
	Notify      *notify.Service
	notify      func(context.Context, notify.Message) (bool, error)
	Chats       *chats.Store

	// WebTransport is used by the model's web_fetch tool. It refuses
	// non-public addresses by default; tests may replace it.
	WebTransport http.RoundTripper
	// SearchTransport reaches the fixed search services. Nil uses the default.
	SearchTransport http.RoundTripper

	mu             sync.Mutex
	turns          map[string]*chatTurn
	noSearch       map[ModelChoice]bool
	customProvider luft.Provider
	seq            int64
	subs           map[chan WireEvent]struct{}
	jobPublished   map[string]jobPublishState

	// sessionMu serializes changes to what a chat contains.
	sessionMu sync.Mutex
}

type jobPublishState struct {
	at     time.Time
	status workers.JobStatus
}

// New initializes all subsystems under dataDir.
func New(dataDir, workspaceRoot string) (*Engine, error) {
	cfgStore, err := config.OpenStore(dataDir, workspaceRoot)
	if err != nil {
		return nil, err
	}
	memStore, err := memory.Open(dataDir)
	if err != nil {
		return nil, err
	}
	book, err := notebook.Open(dataDir)
	if err != nil {
		return nil, err
	}
	artStore, err := artifacts.Open(dataDir)
	if err != nil {
		return nil, err
	}
	goalStore, err := goals.OpenStore(dataDir)
	if err != nil {
		return nil, err
	}

	e := &Engine{
		turns:        make(map[string]*chatTurn),
		Agenda:       &agenda.Store{Dir: dataDir},
		Projects:     projects.Open(dataDir),
		ChatGPT:      chatgpt.New(dataDir),
		Connections:  connectors.NewManager(dataDir),
		DataDir:      dataDir,
		Briefing:     briefing.Open(dataDir),
		Settings:     cfgStore,
		Memory:       memStore,
		Notebook:     book,
		Artifacts:    artStore,
		Goals:        goalStore,
		WebTransport: netguard.PublicOnlyTransport(),
		subs:         make(map[chan WireEvent]struct{}),
		jobPublished: make(map[string]jobPublishState),
	}

	inboxStore, err := inbox.Open(dataDir, func() { e.publish(WireEvent{Type: "state_changed"}) })
	if err != nil {
		return nil, err
	}
	e.Inbox = inboxStore
	if e.Notify, err = notify.New(dataDir, func() config.NotifySettings { return e.Settings.Get().Notify }); err != nil {
		return nil, err
	}

	e.Approvals = approvals.NewBroker(func(item approvals.Item) {
		e.publish(WireEvent{
			Type:      "approval",
			SessionID: item.SessionID,
			ToolName:  item.Tool,
			Text:      item.Title,
			Detail:    string(item.Status),
		})
		if item.Status == approvals.StatusPending && item.SessionID != "" && !e.watched() {
			e.push(notify.Message{Title: "Breeze needs your OK", Body: item.Title, Urgent: true, Path: chatPath(item.SessionID)})
		}
	})
	e.notify = e.Notify.Send
	e.Workers = workers.OpenManager(dataDir, e.onJobChange)
	e.Runner = goals.NewRunner(goalStore, e.executeGoal, e.onGoalEvent)

	for _, g := range e.Goals.List() {
		if g.Status == goals.StatusWorking && g.Action != nil {
			if err := e.finishAction(g.ID, g.Action.ID, "interrupted", "Breeze restarted during the action. Check for partial changes before resuming.", ""); err != nil {
				return nil, err
			}
		}
	}
	if e.Chats, err = chats.Open(filepath.Join(dataDir, "chats.db"), describeMessage); err != nil {
		return nil, err
	}
	if err := e.importSessions(context.Background()); err != nil {
		return nil, fmt.Errorf("import chats: %w", err)
	}
	if err := e.seedWelcome(); err != nil {
		return nil, err
	}
	return e, nil
}

// Start launches background loops (the goal scheduler) until ctx is canceled.
func (e *Engine) Start(ctx context.Context) {
	e.Runner.Start(ctx)
	go e.runSummaries(ctx)
}

// SetCustomProvider injects a Provider (used by tests or custom local providers).
func (e *Engine) SetCustomProvider(p luft.Provider) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.customProvider = p
}

// Subscribe returns a channel of live WireEvents and an unsubscribe function.
func (e *Engine) Subscribe() (<-chan WireEvent, func()) {
	ch := make(chan WireEvent, 256)
	e.mu.Lock()
	e.subs[ch] = struct{}{}
	e.mu.Unlock()
	return ch, func() {
		e.mu.Lock()
		delete(e.subs, ch)
		e.mu.Unlock()
	}
}

// watched reports whether the app is open in front of someone. The app only
// stays connected while it is on screen.
func (e *Engine) watched() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.subs) > 0
}

func chatPath(session string) string { return "/?chat=" + url.QueryEscape(session) }

// push notifies the user's devices in the background.
func (e *Engine) push(m notify.Message) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if _, err := e.notify(ctx, m); err != nil {
			log.Printf("breezed: notify: %v", err)
		}
	}()
}

// publish fans an event out to subscribers. Slow subscribers drop events;
// clients detect gaps via Seq and refetch state.
func (e *Engine) publish(ev WireEvent) {
	e.mu.Lock()
	e.seq++
	ev.Seq = e.seq
	ev.Time = time.Now().UTC().Format(time.RFC3339)
	subs := make([]chan WireEvent, 0, len(e.subs))
	for ch := range e.subs {
		subs = append(subs, ch)
	}
	e.mu.Unlock()

	for _, ch := range subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

// onJobChange throttles per-line job progress to at most ~2 events/second per
// job, but always publishes status changes.
func (e *Engine) onJobChange(job workers.Job) {
	now := time.Now()
	e.mu.Lock()
	last, seen := e.jobPublished[job.ID]
	if seen && last.status == job.Status && now.Sub(last.at) < 500*time.Millisecond {
		e.mu.Unlock()
		return
	}
	if job.Status == workers.JobRunning {
		e.jobPublished[job.ID] = jobPublishState{at: now, status: job.Status}
	} else {
		delete(e.jobPublished, job.ID)
	}
	e.mu.Unlock()
	e.publish(WireEvent{
		Type:     "job",
		ToolName: job.Worker,
		Text:     job.Prompt,
		Detail:   string(job.Status),
	})
}

// seedWelcome adds a starter notice on a fresh install.
func (e *Engine) seedWelcome() error {
	if len(e.Goals.List()) == 0 && len(e.Inbox.Active()) == 0 {
		_, _ = e.Inbox.Add(inbox.Item{
			Kind:  "notice",
			Title: "Breeze is ready",
			Body:  "Give Breeze a **goal**, something to keep working on while you're away, like *\"watch the Godot changelog and tell me when a new version ships\"*. Pick a model under Settings. Check Today for updates.",
		})
	}
	return nil
}
func (e *Engine) NotesChanged() { e.publish(WireEvent{Type: "notes_changed"}) }
