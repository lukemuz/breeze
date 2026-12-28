package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/lukemuz/breeze/internal/agents"
	"github.com/lukemuz/breeze/internal/approvals"
	"github.com/lukemuz/breeze/internal/artifacts"
	"github.com/lukemuz/breeze/internal/chatgpt"
	"github.com/lukemuz/breeze/internal/chats"
	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/connectors"
	"github.com/lukemuz/breeze/internal/desktop"
	"github.com/lukemuz/breeze/internal/engine"
	"github.com/lukemuz/breeze/internal/inbox"
	"github.com/lukemuz/breeze/internal/projects"
)

type artifactView struct {
	artifacts.Meta
	Folder string `json:"folder,omitempty"`
}

// StateResponse is the snapshot clients load on connect and on state_changed.
type StateResponse struct {
	LibraryPath string `json:"library_path,omitempty"`
	// FilesPath is the folder that holds notes, pages and new folders.
	FilesPath      string                  `json:"files_path"`
	CanOpenFolders bool                    `json:"can_open_folders"`
	DesktopVersion string                  `json:"desktop_version,omitempty"`
	Desktop        *desktopView            `json:"desktop,omitempty"`
	Device         string                  `json:"device,omitempty"`
	ChatGPT        chatgpt.State           `json:"chatgpt"`
	Connections    []connectors.Connection `json:"connections"`
	MCP            []connectors.Server     `json:"mcp"`
	ConnectorError string                  `json:"connector_error,omitempty"`
	CompanionName  string                  `json:"companion_name"`
	SessionID      string                  `json:"session_id"`
	Threads        []engine.Thread         `json:"threads"`
	ChatModel      engine.ChatModel        `json:"chat_model"`
	ChatNotes      []engine.NoteRef        `json:"chat_notes"`
	ChatFollow     *engine.ChatFollow      `json:"chat_follow,omitempty"`
	ChatAllowed    []string                `json:"chat_allowed,omitempty"`
	Messages       []engine.ChatMessage    `json:"messages"`
	ChatBusy       bool                    `json:"chat_busy"`
	LiveDraft      string                  `json:"live_draft"`
	LiveActivity   string                  `json:"live_activity"`
	LiveOutput     string                  `json:"live_output,omitempty"`
	Waiting        []engine.ChatMessage    `json:"waiting"`
	Approvals      []approvals.Item        `json:"approvals"`
	PendingCount   int                     `json:"pending_count"`
	Inbox          []inbox.Item            `json:"inbox"`
	Agents         []agents.Agent          `json:"agents"`
	ChatAuto       bool                    `json:"chat_auto"`
	// AboutMe is the note about the user, or empty while there is none.
	AboutMe    string                `json:"about_me"`
	Artifacts  []artifactView        `json:"artifacts"`
	Settings   config.PublicSettings `json:"settings"`
	ServerTime string                `json:"server_time"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	sessionID := r.URL.Query().Get("session")
	if sessionID == "" {
		sessionID = engine.MainSession
	}
	settings := s.engine.Settings.Get()
	msgs, busy, draft, activity := s.engine.Messages(r.Context(), sessionID)
	arts, _ := s.engine.Artifacts.List()
	threads := s.engine.Threads(r.Context())
	folders := make(map[string]string, len(threads))
	for _, thread := range threads {
		folders[thread.ID] = thread.Folder
	}
	views := make([]artifactView, 0, len(arts))
	for _, art := range arts {
		folder, ok := folders[art.Chat]
		if art.Chat == "" || art.Folder != "" {
			folder = art.Folder
		} else if !ok {
			// Archived conversations still own their documents.
			if owner, err := s.engine.Chats.Get(r.Context(), art.Chat); err == nil {
				folder = owner.Folder
				folders[art.Chat] = folder
			}
		}
		views = append(views, artifactView{art, folder})
	}
	services, servers, problem := s.engine.Connections.Snapshot()
	decisions := s.engine.Approvals.ListAll()
	if device(r).ID != "" {
		for i := range decisions {
			decisions[i].CanAlways, decisions[i].CanAuto = false, false
		}
	}
	var libraryPath string
	if s.desktop != nil && device(r).ID == "" && s.desktop.Local(r) {
		libraryPath, _ = s.engine.FolderPath("", false)
	}
	writeJSON(w, http.StatusOK, StateResponse{
		LibraryPath:    libraryPath,
		FilesPath:      readable(s.engine.ShortPath(projects.Project{}), device(r).ID == ""),
		CanOpenFolders: device(r).ID == "" && desktop.Direct(r),
		Desktop:        s.resume(r),
		DesktopVersion: s.version,
		Device:         device(r).Name, ChatGPT: s.engine.ChatGPT.State(),
		Connections: services, MCP: servers, ConnectorError: problem,
		CompanionName: settings.CompanionName,
		SessionID:     sessionID,
		Threads:       threads,
		ChatModel:     s.engine.ChatModel(r.Context(), sessionID),
		ChatNotes:     s.engine.ChatNotes(r.Context(), sessionID),
		ChatFollow:    s.engine.Following(r.Context(), sessionID),
		ChatAllowed:   s.engine.Allowed(r.Context(), sessionID),
		Messages:      msgs,
		Waiting:       s.engine.Waiting(r.Context(), sessionID),
		ChatBusy:      busy,
		LiveDraft:     draft,
		LiveActivity:  activity,
		LiveOutput:    s.engine.LiveOutput(sessionID),
		Approvals:     decisions,
		PendingCount:  len(s.engine.Approvals.ListPending()),
		Inbox:         s.engine.Inbox.Active(),
		Agents:        agents.Installed(),
		ChatAuto:      s.engine.Auto(r.Context(), sessionID),
		AboutMe:       s.engine.Memory.ID(),
		Artifacts:     views,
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
		// The app sends something whenever a person does.
		ws.DrainReadLoop(func() { s.engine.Touch(events) })
	}()

	hello, _ := json.Marshal(engine.WireEvent{Type: "connected", Time: time.Now().UTC().Format(time.RFC3339)})
	if err := ws.WriteText(hello); err != nil {
		return
	}
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-device(r).revoked:
			return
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
	s.engine.Changed()
	writeOK(w, 200, nil)
}

var validSend = regexp.MustCompile("^[a-zA-Z0-9-]{16,80}$")

func (s *Server) handleDelivery(w http.ResponseWriter, r *http.Request) {
	var req struct{ ID, Session string }
	if decodeJSON(r, &req) != nil || !validSend.MatchString(req.ID) || req.Session == "" {
		writeError(w, 400, "Invalid delivery")
		return
	}
	status, err := s.engine.Chats.Delivery(r.Context(), req.ID, req.Session, true)
	if err != nil || status == "" {
		writeError(w, 409, "Cannot verify delivery.")
		return
	}
	writeOK(w, 200, map[string]any{"status": status})
}

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Work        *engine.Work
		RequestID   string              `json:"request_id"`
		MCP         []string            `json:"mcp"`
		SessionID   string              `json:"session_id"`
		Message     string              `json:"message"`
		Attachments []engine.Attachment `json:"attachments"`
		Artifact    string              `json:"artifact"`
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
	if req.SessionID == "" {
		req.SessionID = engine.MainSession
	}
	if req.RequestID != "" {
		if !validSend.MatchString(req.RequestID) || req.Sync {
			writeError(w, 400, "Invalid asynchronous request ID.")
			return
		}
		done := make(chan struct{})
		if pending, loaded := s.accepting.LoadOrStore(req.RequestID, done); loaded {
			select {
			case <-pending.(chan struct{}):
			case <-r.Context().Done():
				return
			}
		} else {
			defer func() { close(done); s.accepting.Delete(req.RequestID) }()
		}
	}
	duplicate := func() bool {
		if req.RequestID == "" {
			return false
		}
		status, err := s.engine.Chats.Delivery(r.Context(), req.RequestID, req.SessionID, false)
		if err != nil {
			writeError(w, 500, "Cannot verify delivery.")
			return true
		}
		if status == "" {
			return false
		}
		if status == "unsent" {
			writeError(w, 409, "This send was canceled.")
			return true
		}
		writeOK(w, 202, map[string]any{"status": status})
		return true
	}
	if duplicate() {
		return
	}
	chatReq := engine.ChatRequest{
		Work:        req.Work,
		RequestID:   req.RequestID,
		SessionID:   req.SessionID,
		Text:        req.Message,
		Tools:       req.MCP,
		Attachments: req.Attachments,
		Artifact:    req.Artifact,
	}
	if !req.Sync {
		queued, err := s.engine.Send(r.Context(), chatReq)
		if err != nil {
			if duplicate() {
				return
			}
			code := http.StatusBadRequest
			if errors.Is(err, engine.ErrBusy) {
				code = http.StatusConflict
			}
			writeError(w, code, err.Error())
			return
		}
		status := "accepted"
		if queued {
			status = "waiting"
		}
		writeOK(w, http.StatusAccepted, map[string]any{"status": status})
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
			Title   string `json:"title"`
			Folder  string
			NoteIDs []string `json:"note_ids"`
		}
		if r.ContentLength != 0 {
			_ = decodeJSON(r, &req)
		}
		t, err := s.engine.CreateInFolder(r.Context(), req.Folder, req.Title, req.NoteIDs...)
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
		err := s.engine.ArchiveThread(r.Context(), r.PathValue("id"))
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

// handleChatWaiting takes back a message that was not read yet, or sends the
// ones left when a reply stopped.
func (s *Server) handleChatWaiting(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SessionID string `json:"session_id"`
		TakeBack  string `json:"take_back"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	err := error(nil)
	if req.TakeBack != "" {
		err = s.engine.TakeBack(r.Context(), req.SessionID, req.TakeBack)
	} else {
		err = s.engine.AnswerQueued(r.Context(), req.SessionID)
	}
	if errors.Is(err, chats.ErrQueued) {
		writeError(w, 409, "Breeze already read this message.")
		return
	}
	turnError(w, err, 200)
}

func (s *Server) handleArchives(w http.ResponseWriter, r *http.Request) {
	if id := r.PathValue("id"); id != "" {
		messages, err := s.engine.ArchiveMessages(r.Context(), id)
		chatResponse(w, messages, err)
		return
	}
	list, err := s.engine.Archives(r.Context(), r.URL.Query().Get("q"))
	chatResponse(w, list, err)
}

func (s *Server) handleRestore(w http.ResponseWriter, r *http.Request) {
	t, err := s.engine.RestoreThread(r.Context(), r.PathValue("id"))
	chatResponse(w, map[string]any{"thread": t}, err)
}

func (s *Server) handleChatVersion(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SessionID string `json:"session_id"`
		MessageID string `json:"message_id"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	turnError(w, s.engine.ShowVersion(r.Context(), req.SessionID, req.MessageID), http.StatusOK)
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
		Always   bool    `json:"always"`
		Auto     bool    `json:"auto"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if (req.Always || req.Auto) && device(r).ID != "" {
		writeError(w, 403, "Approve this action once or use the desktop to change permissions.")
		return
	}
	if req.Approved == nil {
		writeError(w, 400, "approval decision required")
		return
	}
	item, err := s.engine.Approvals.Decide(r.PathValue("id"), approvals.Decision{Approved: *req.Approved, Always: req.Always, Auto: req.Auto, Edit: req.Edit})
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

// handleChatAccess sets whether models may change a chat's folder without
// asking.
func (s *Server) handleChatAccess(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SessionID string `json:"session_id"`
		Auto      bool   `json:"auto"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Auto && device(r).ID != "" {
		writeError(w, http.StatusForbidden, "turn this on at the computer that runs Breeze")
		return
	}
	turnError(w, s.engine.SetAuto(r.Context(), req.SessionID, req.Auto), http.StatusOK)
}

func (s *Server) handleActivity(w http.ResponseWriter, r *http.Request) {
	d, err := s.engine.ActivityDetail(r.Context(), r.URL.Query().Get("session"), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// handleChatUndo takes back a change to a note or artifact.
func (s *Server) handleChatUndo(w http.ResponseWriter, r *http.Request) {
	s.chatAction(w, r, s.engine.UndoSave)
}

// handleChatAskAgain ends a permission given for the rest of a chat.
func (s *Server) handleChatAskAgain(w http.ResponseWriter, r *http.Request) {
	s.chatAction(w, r, s.engine.AskAgain)
}

func (s *Server) chatAction(w http.ResponseWriter, r *http.Request, act func(ctx context.Context, session, id string) error) {
	var req struct {
		SessionID string `json:"session_id"`
		ID        string `json:"id"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	err := act(r.Context(), req.SessionID, req.ID)
	switch {
	case err == nil:
		writeOK(w, http.StatusOK, nil)
	case errors.Is(err, engine.ErrSession):
		writeError(w, http.StatusNotFound, err.Error())
	default:
		writeError(w, http.StatusConflict, err.Error())
	}
}

// handleChatFollow controls what a chat does on its own.
func (s *Server) handleChatFollow(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SessionID string `json:"session_id"`
		Action    string `json:"action"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var err error
	switch req.Action {
	case "stop":
		err = s.engine.StopFollow(r.Context(), req.SessionID)
	case "pause", "resume":
		err = s.engine.PauseFollow(r.Context(), req.SessionID, req.Action == "pause")
	case "check":
		err = s.engine.CheckNow(r.Context(), req.SessionID)
	case "read":
		err = s.engine.MarkRead(r.Context(), req.SessionID)
	default:
		err = errors.New("unknown action")
	}
	switch {
	case errors.Is(err, engine.ErrSession):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, engine.ErrBusy):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil:
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeOK(w, http.StatusOK, nil)
	}
}
