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
	"github.com/lukemuz/breeze/internal/config"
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
	CompanionName string                `json:"companion_name"`
	SessionID     string                `json:"session_id"`
	Messages      []engine.ChatMessage  `json:"messages"`
	ChatBusy      bool                  `json:"chat_busy"`
	LiveDraft     string                `json:"live_draft"`
	LiveActivity  string                `json:"live_activity"`
	Approvals     []approvals.Item      `json:"approvals"`
	PendingCount  int                   `json:"pending_count"`
	Inbox         []inbox.Item          `json:"inbox"`
	Goals         []GoalView            `json:"goals"`
	Workers       []workers.WorkerInfo  `json:"workers"`
	Jobs          []workers.Job         `json:"jobs"`
	Memory        []memory.Doc          `json:"memory"`
	Artifacts     []artifacts.Meta      `json:"artifacts"`
	Settings      config.PublicSettings `json:"settings"`
	ServerTime    string                `json:"server_time"`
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
	writeJSON(w, http.StatusOK, StateResponse{
		CompanionName: settings.CompanionName,
		SessionID:     sessionID,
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

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SessionID string `json:"session_id"`
		Message   string `json:"message"`
		Sync      bool   `json:"sync"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(req.Message) == "" {
		writeError(w, http.StatusBadRequest, "message is required")
		return
	}
	if s.engine.IsBusy() {
		writeError(w, http.StatusConflict, engine.ErrBusy.Error())
		return
	}
	if !req.Sync {
		go func() { _, _ = s.engine.SendMessage(context.Background(), req.SessionID, req.Message) }()
		writeOK(w, http.StatusAccepted, nil)
		return
	}
	reply, err := s.engine.SendMessage(r.Context(), req.SessionID, req.Message)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeOK(w, http.StatusOK, map[string]any{"reply": reply})
}

func (s *Server) handleChatCancel(w http.ResponseWriter, _ *http.Request) {
	writeOK(w, http.StatusOK, map[string]any{"stopped": s.engine.CancelChat()})
}

func (s *Server) handleChatClear(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SessionID string `json:"session_id"`
	}
	_ = decodeJSON(r, &req)
	if err := s.engine.ClearSession(r.Context(), req.SessionID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeOK(w, http.StatusOK, nil)
}

func (s *Server) handleApprovalAction(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Approved bool `json:"approved"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	item, err := s.engine.Approvals.Resolve(r.PathValue("id"), req.Approved)
	if err != nil {
		status := http.StatusInternalServerError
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
		Content string `json:"content"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	doc, err := s.engine.Memory.Put(r.PathValue("key"), req.Content)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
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
