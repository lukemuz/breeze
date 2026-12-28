// Package engine wires Breeze together: settings, memory, artifacts,
// approvals, installed agents, notifications and the luft agent loop. It exposes a
// small event bus that the HTTP server fans out over WebSocket.
package engine

import (
	"context"
	"log"
	"net/http"
	"net/url"
	"path/filepath"
	"sync"
	"time"

	"github.com/lukemuz/breeze/internal/approvals"
	"github.com/lukemuz/breeze/internal/artifacts"
	"github.com/lukemuz/breeze/internal/briefing"
	"github.com/lukemuz/breeze/internal/chatgpt"
	"github.com/lukemuz/breeze/internal/chats"
	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/connectors"
	"github.com/lukemuz/breeze/internal/inbox"
	"github.com/lukemuz/breeze/internal/memory"
	"github.com/lukemuz/breeze/internal/netguard"
	"github.com/lukemuz/breeze/internal/notebook"
	"github.com/lukemuz/breeze/internal/notify"
	"github.com/lukemuz/breeze/internal/projects"
	"github.com/lukemuz/breeze/internal/shelf"
	"github.com/lukemuz/luft"
)

// ChatMessage is the UI-friendly flattened transcript row.
type ChatMessage struct {
	Sources    map[string]string `json:"sources,omitempty"`
	Suggestion *Suggestion       `json:"suggestion,omitempty"`
	Remembered []memory.Change   `json:"remembered,omitempty"`
	Saved      []SavedChange     `json:"saved,omitempty"`
	Model      *ModelChoice      `json:"model,omitempty"`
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
	// Brief marks a message that another chat wrote to start this task.
	Brief bool `json:"brief,omitempty"`
	// Detail is set when a step has a diff or output to open.
	Detail    bool   `json:"detail,omitempty"`
	CreatedAt string `json:"created_at"`
}

// SavedChange is something a reply changed, shown with an Undo.
type SavedChange struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Action string `json:"action"`
	Target string `json:"target"`
	Title  string `json:"title"`
	Undone bool   `json:"undone,omitempty"`
}

// Versions lets the user flip between an edited or retried message's versions.
type Versions struct {
	IDs     []string `json:"ids"`
	Current int      `json:"current"`
}

// WireEvent is pushed over WebSocket /api/events to connected clients.
//
// Types: connected, token, tool_start, tool_end, turn_done, turn_error (chat,
// always tagged with SessionID); approval, artifact_updated,
// state_changed.
type WireEvent struct {
	Position  int    `json:"position,omitempty"`
	Type      string `json:"type"`
	SessionID string `json:"session_id,omitempty"`
	Text      string `json:"text,omitempty"`
	ToolName  string `json:"tool_name,omitempty"`
	Detail    string `json:"detail,omitempty"`
	Seq       int64  `json:"seq"`
	Time      string `json:"time"`
}

// Engine ties together all subsystems.
type Engine struct {
	Projects    *projects.Store
	ChatGPT     *chatgpt.Manager
	Connections *connectors.Manager
	DataDir     string
	// Shelf holds the files that belong to the user.
	Shelf     *shelf.Shelf
	Settings  *config.Store
	Memory    *memory.Store
	Notebook  *notebook.Store
	Artifacts *artifacts.Store
	Approvals *approvals.Broker
	Briefing  *briefing.Store
	summary   summaryCache
	catalog   modelCatalog
	Inbox     *inbox.Store
	Notify    *notify.Service
	notify    func(context.Context, notify.Message) (bool, error)
	Chats     *chats.Store

	agentCatalogs map[config.ProviderKind]*modelCatalog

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
	// subs holds when someone last did something on each open screen.
	subs map[chan WireEvent]time.Time
	// tasks counts the background tasks that are running.
	tasks int

	// sessionMu serializes changes to what a chat contains.
	sessionMu sync.Mutex
	// gitMu serializes commits, and making and merging separate copies.
	gitMu sync.Mutex

	ctx       context.Context
	following sync.WaitGroup
}

// New keeps everything under dataDir.
func New(dataDir string) (*Engine, error) { return Open(dataDir, filepath.Join(dataDir, "files")) }

// Open initializes all subsystems. Notes and pages are ordinary files under
// files, and everything else is private under dataDir.
func Open(dataDir, files string) (*Engine, error) {
	cfgStore, err := config.OpenStore(dataDir)
	if err != nil {
		return nil, err
	}
	folders := projects.Open(dataDir)
	shelves, err := shelf.Open(files, dataDir, func(folder string) string {
		p, _ := folders.Get(folder)
		return p.Title
	})
	if err != nil {
		return nil, err
	}
	book, err := notebook.Open(dataDir, shelves)
	if err != nil {
		return nil, err
	}
	memStore, err := memory.Open(dataDir, book)
	if err != nil {
		return nil, err
	}
	history, err := chats.Open(filepath.Join(dataDir, "chats.db"), describeMessage)
	if err != nil {
		return nil, err
	}
	artStore, err := artifacts.Open(dataDir, shelves, func(chat string) string {
		c, _ := history.Get(context.Background(), chat)
		return c.Folder
	})
	if err != nil {
		return nil, err
	}

	e := &Engine{
		turns:        make(map[string]*chatTurn),
		Projects:     folders,
		Shelf:        shelves,
		Chats:        history,
		ChatGPT:      chatgpt.New(dataDir),
		Connections:  connectors.NewManager(dataDir),
		DataDir:      dataDir,
		Briefing:     briefing.Open(dataDir),
		Settings:     cfgStore,
		Memory:       memStore,
		Notebook:     book,
		Artifacts:    artStore,
		WebTransport: netguard.PublicOnlyTransport(),
		subs:         make(map[chan WireEvent]time.Time),
		agentCatalogs: map[config.ProviderKind]*modelCatalog{
			config.ProviderClaudeCode: {}, config.ProviderCodex: {}, config.ProviderAntigravity: {},
		},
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
		e.mu.Lock()
		if t := e.turns[item.SessionID]; t != nil {
			t.touched = time.Now()
			t.acted = t.acted || item.Status == approvals.StatusApproved
		}
		e.mu.Unlock()
		if item.Status == approvals.StatusPending && !e.present() {
			e.push(notify.Message{Title: "Breeze needs your OK", Body: item.Title, Urgent: true, Path: approvalPath(item)})
		}
	})
	e.notify = e.Notify.Send
	return e, nil
}

// Start launches background loops until ctx is canceled.
func (e *Engine) Start(ctx context.Context) {
	e.mu.Lock()
	e.ctx = ctx
	e.mu.Unlock()
	e.endLostTasks(ctx)
	e.cleanCopies(ctx)
	go e.runFollows(ctx)
	go e.runSummaries(ctx)
}

// Wait returns once every running check has ended.
func (e *Engine) Wait() { e.following.Wait() }

func (e *Engine) context() context.Context {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.ctx == nil {
		return context.Background()
	}
	return e.ctx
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
	e.subs[ch] = time.Now()
	e.mu.Unlock()
	return ch, func() {
		e.mu.Lock()
		delete(e.subs, ch)
		e.mu.Unlock()
	}
}

// presence is how long after someone last touched the app they still count as
// looking at it. A desktop can show the app all day with nobody there.
const presence = 2 * time.Minute

// Touch records that someone is using the screen behind a subscription.
func (e *Engine) Touch(sub <-chan WireEvent) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for ch := range e.subs {
		if ch == sub {
			e.subs[ch] = time.Now()
		}
	}
}

// present reports whether someone is using the app right now. It only stays
// connected while it is on screen.
func (e *Engine) present() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, last := range e.subs {
		if time.Since(last) < presence {
			return true
		}
	}
	return false
}

func chatPath(session string) string { return "/?chat=" + url.QueryEscape(session) }

func approvalPath(item approvals.Item) string {
	if item.SessionID != "" {
		return "/?chat=" + url.QueryEscape(item.SessionID) + "&approval=" + url.QueryEscape(item.ID)
	}
	return "/?view=today&approval=" + url.QueryEscape(item.ID)
}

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

// Changed tells open clients to reload.
func (e *Engine) Changed() { e.publish(WireEvent{Type: "state_changed"}) }

func (e *Engine) NotesChanged() { e.publish(WireEvent{Type: "notes_changed"}) }
