package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/lukemuz/breeze/internal/approvals"
	"github.com/lukemuz/breeze/internal/artifacts"
	"github.com/lukemuz/breeze/internal/chatgpt"
	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/connectors"
	"github.com/lukemuz/breeze/internal/engine"
	"github.com/lukemuz/breeze/internal/goals"
	"github.com/lukemuz/breeze/internal/inbox"
	"github.com/lukemuz/breeze/internal/memory"
	"github.com/lukemuz/breeze/internal/notify"
	"github.com/lukemuz/breeze/internal/workers"
)

// GoalView is a goal plus live runner state.
type GoalView struct {
	goals.Goal
	Running bool `json:"running"`
}

// StateResponse is the snapshot clients load on connect and on state_changed.
type StateResponse struct {
	ChatGPT        chatgpt.State           `json:"chatgpt"`
	Connections    []connectors.Connection `json:"connections"`
	MCP            []connectors.Server     `json:"mcp"`
	ConnectorError string                  `json:"connector_error,omitempty"`
	CompanionName  string                  `json:"companion_name"`
	SessionID      string                  `json:"session_id"`
	Threads        []engine.Thread         `json:"threads"`
	ChatModel      engine.ChatModel        `json:"chat_model"`
	ChatNotes      []engine.NoteRef        `json:"chat_notes"`
	Messages       []engine.ChatMessage    `json:"messages"`
	ChatBusy       bool                    `json:"chat_busy"`
	LiveDraft      string                  `json:"live_draft"`
	LiveActivity   string                  `json:"live_activity"`
	Approvals      []approvals.Item        `json:"approvals"`
	PendingCount   int                     `json:"pending_count"`
	Inbox          []inbox.Item            `json:"inbox"`
	Goals          []GoalView              `json:"goals"`
	Workers        []workers.WorkerInfo    `json:"workers"`
	Jobs           []workers.Job           `json:"jobs"`
	Memory         []memory.Doc            `json:"memory"`
	Artifacts      []artifacts.Meta        `json:"artifacts"`
	Settings       config.PublicSettings   `json:"settings"`
	ServerTime     string                  `json:"server_time"`
}

func (s *Server) goalViews() []GoalView {
	running := s.engine.Runner.RunningIDs()
	gs := s.engine.Goals.List()
	out := make([]GoalView, 0, len(gs))
	for _, g := range gs {
		out = append(out, GoalView{Goal: g, Running: running[g.ID]})
	}
	return out
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	sessionID := r.URL.Query().Get("session")
	if sessionID == "" {
		sessionID = engine.MainSession
	}
	settings := s.engine.Settings.Get()
	msgs, busy, draft, activity := s.engine.Messages(r.Context(), sessionID)
	docs, _ := s.engine.Memory.List()
	arts, _ := s.engine.Artifacts.List()
	services, servers, problem := s.engine.Connections.Snapshot()
	writeJSON(w, http.StatusOK, StateResponse{
		ChatGPT:     s.engine.ChatGPT.State(),
		Connections: services, MCP: servers, ConnectorError: problem,
		CompanionName: settings.CompanionName,
		SessionID:     sessionID,
		Threads:       s.engine.Threads(r.Context()),
		ChatModel:     s.engine.ChatModel(r.Context(), sessionID),
		ChatNotes:     s.engine.ChatNotes(r.Context(), sessionID),
		Messages:      msgs,
		ChatBusy:      busy,
		LiveDraft:     draft,
		LiveActivity:  activity,
		Approvals:     s.engine.Approvals.ListAll(),
		PendingCount:  len(s.engine.Approvals.ListPending()),
		Inbox:         s.engine.Inbox.Active(),
		Goals:         s.goalViews(),
		Workers:       s.engine.Workers.Detect(settings),
		Jobs:          s.engine.Workers.ListJobs(),
		Memory:        docs,
		Artifacts:     arts,
		Settings:      settings.Public(),
		ServerTime:    time.Now().UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleEventsWS(w http.ResponseWriter, r *http.Request) {
	if origin := r.Header.Get("Origin"); origin != "" && !s.originAllowed(r, origin) {
		writeError(w, http.StatusForbidden, "origin not allowed; start breezed with -allow-origin "+origin)
		return
	}
	ws, err := upgradeWebSocket(w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	defer ws.Close()

	events, unsub := s.engine.Subscribe()
	defer unsub()

	done := make(chan struct{})
	go func() {
		defer close(done)
		ws.DrainReadLoop()
	}()

	hello, _ := json.Marshal(engine.WireEvent{Type: "connected", Time: time.Now().UTC().Format(time.RFC3339)})
	if err := ws.WriteText(hello); err != nil {
		return
	}
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-done:
			return
		case <-r.Context().Done():
			return
		case ev := <-events:
			b, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			if err := ws.WriteText(b); err != nil {
				return
			}
		case <-ping.C:
			if err := ws.WritePing([]byte("hb")); err != nil {
				return
			}
		}
	}
}

func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	var req struct{ Action, Revision string }
	if decodeJSON(r, &req) != nil || req.Action != "discover" && req.Action != "disconnect" {
		writeError(w, 400, "choose discovery or disconnect")
		return
	}
	if err := connectors.Configure(r.Context(), s.engine.DataDir, r.PathValue("server"), req.Revision, req.Action == "disconnect"); err != nil {
		writeError(w, 409, err.Error())
		return
	}
	s.engine.GoalChanged("")
	writeOK(w, 200, nil)
}

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	var req struct {
		MCP         []string            `json:"mcp"`
		SessionID   string              `json:"session_id"`
		Message     string              `json:"message"`
		Attachments []engine.Attachment `json:"attachments"`
		Sync        bool                `json:"sync"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(req.Message) == "" && len(req.Attachments) == 0 {
		writeError(w, http.StatusBadRequest, "message or attachment is required")
		return
	}
	if s.engine.SessionBusy(req.SessionID) {
		writeError(w, http.StatusConflict, engine.ErrBusy.Error())
		return
	}
	chatReq := engine.ChatRequest{
		SessionID:   req.SessionID,
		Text:        req.Message,
		Tools:       req.MCP,
		Attachments: req.Attachments,
	}
	if !req.Sync {
		if err := s.engine.StartChatRequest(context.Background(), chatReq); err != nil {
			code := http.StatusBadRequest
			if errors.Is(err, engine.ErrBusy) {
				code = http.StatusConflict
			}
			writeError(w, code, err.Error())
			return
		}
		writeOK(w, http.StatusAccepted, nil)
		return
	}
	reply, err := s.engine.SendChatRequest(r.Context(), chatReq)
	if errors.Is(err, engine.ErrBusy) {
		writeError(w, 409, err.Error())
		return
	}
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeOK(w, http.StatusOK, map[string]any{"reply": reply})
}

func (s *Server) handleThreads(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.engine.Threads(r.Context()))
	case http.MethodPost:
		var req struct {
			Title   string   `json:"title"`
			NoteIDs []string `json:"note_ids"`
		}
		if r.ContentLength != 0 {
			_ = decodeJSON(r, &req)
		}
		t, err := s.engine.CreateThread(r.Context(), req.Title, req.NoteIDs...)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeOK(w, http.StatusCreated, map[string]any{"thread": t})
	case http.MethodPatch:
		var req struct {
			Title string `json:"title"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		turnError(w, s.engine.RenameThread(r.Context(), r.PathValue("id"), req.Title), http.StatusOK)
	case http.MethodDelete:
		err := s.engine.DeleteThread(r.Context(), r.PathValue("id"))
		if err != nil {
			code := http.StatusBadRequest
			if errors.Is(err, engine.ErrBusy) {
				code = http.StatusConflict
			} else if errors.Is(err, engine.ErrSession) {
				code = http.StatusNotFound
			}
			writeError(w, code, err.Error())
			return
		}
		writeOK(w, http.StatusOK, nil)
	}
}

func (s *Server) handleChatCancel(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SessionID string `json:"session_id"`
	}
	if r.ContentLength != 0 && decodeJSON(r, &req) != nil {
		writeError(w, 400, "invalid session")
		return
	}
	writeOK(w, 200, map[string]any{"stopped": s.engine.CancelChat(req.SessionID)})
}

func (s *Server) handleChatClear(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SessionID string `json:"session_id"`
	}
	if r.ContentLength != 0 && decodeJSON(r, &req) != nil {
		writeError(w, 400, "invalid session")
		return
	}
	chatResponse(w, map[string]bool{"ok": true}, s.engine.ClearSession(r.Context(), req.SessionID))
}

func (s *Server) handleArchives(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id, session := r.PathValue("id"), q.Get("session")
	switch {
	case r.Method == "POST":
		chatResponse(w, map[string]bool{"ok": true}, s.engine.ResumeArchive(r.Context(), session, id))
	case id != "":
		messages, err := s.engine.ArchiveMessages(r.Context(), session, id)
		chatResponse(w, messages, err)
	default:
		list, err := s.engine.Archives(r.Context(), session, q.Get("q"))
		chatResponse(w, list, err)
	}
}

func (s *Server) handleRestore(w http.ResponseWriter, r *http.Request) {
	t, err := s.engine.RestoreArchive(r.Context(), r.PathValue("id"))
	chatResponse(w, map[string]any{"thread": t}, err)
}

func chatResponse(w http.ResponseWriter, body any, err error) {
	switch {
	case err == nil:
		writeJSON(w, 200, body)
	case errors.Is(err, engine.ErrBusy):
		writeError(w, 409, err.Error())
	case errors.Is(err, engine.ErrSession):
		writeError(w, 404, err.Error())
	default:
		writeError(w, 500, err.Error())
	}
}

func (s *Server) handleApprovalAction(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Approved *bool   `json:"approved"`
		Edit     *string `json:"edit"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Approved == nil {
		writeError(w, 400, "approval decision required")
		return
	}
	item, err := s.engine.Approvals.ResolveEdit(r.PathValue("id"), *req.Approved, req.Edit)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, approvals.ErrNotFound) {
			status = http.StatusNotFound
		}
		writeError(w, status, err.Error())
		return
	}
	writeOK(w, http.StatusOK, map[string]any{"item": item})
}

func (s *Server) handleInboxDismiss(w http.ResponseWriter, r *http.Request) {
	if err := s.engine.Inbox.Dismiss(r.PathValue("id")); err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeOK(w, http.StatusOK, nil)
}

func (s *Server) handleJobCancel(w http.ResponseWriter, r *http.Request) {
	if err := s.engine.Workers.Cancel(r.PathValue("id")); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, http.StatusOK, nil)
}

func (s *Server) handleWorkerRun(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Worker  string `json:"worker"`
		Prompt  string `json:"prompt"`
		WorkDir string `json:"work_dir"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Worker == "" || strings.TrimSpace(req.Prompt) == "" {
		writeError(w, http.StatusBadRequest, "worker and prompt are required")
		return
	}
	job, err := s.engine.StartWorkerJob(req.Worker, req.Prompt, req.WorkDir, "")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, http.StatusAccepted, map[string]any{"job": job})
}

func (s *Server) handleMemoryGet(w http.ResponseWriter, r *http.Request) {
	doc, err := s.engine.Memory.Get(r.PathValue("key"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

func (s *Server) handleMemoryPut(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Content  string `json:"content"`
		Revision string `json:"revision"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	doc, err := s.engine.Memory.Put(r.PathValue("key"), req.Content, req.Revision)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, memory.ErrConflict) {
			status = http.StatusConflict
		}
		writeError(w, status, err.Error())
		return
	}
	s.engine.NotesChanged()
	writeOK(w, http.StatusOK, map[string]any{"doc": doc})
}

func (s *Server) handleNotifyTest(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := s.engine.Notify.Test(ctx); err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, notify.ErrNotConfigured) {
			status = http.StatusBadRequest
		}
		writeError(w, status, err.Error())
		return
	}
	writeOK(w, http.StatusOK, nil)
}
