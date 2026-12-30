// Package server exposes breezed over HTTP and WebSocket.
//
// Apart from health, pairing and desktop activation, each route requires the bearer token. The token
// may be passed as a query parameter only on the WebSocket endpoint, because
// browsers cannot set headers on WebSocket upgrades. CORS is answered only for
// known origins (the Vite dev server, same-origin, and any
// configured extras); there is no wildcard.
package server

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/lukemuz/breeze/internal/desktop"
	"github.com/lukemuz/breeze/internal/engine"
	"github.com/lukemuz/breeze/internal/phone"
)

// DefaultAllowedOrigins are the browser origins allowed to call the API.
var DefaultAllowedOrigins = []string{
	"http://localhost:5173",
	"http://127.0.0.1:5173",
}

// Options configures a Server.
type Options struct {
	Desktop *desktop.Host
	Version string
	// Token is the required bearer token. It must not be empty.
	Token string
	// StaticFS optionally serves the built web UI.
	StaticFS fs.FS
	// AllowedOrigins are extra browser origins (e.g. a Tailscale URL) beyond
	// DefaultAllowedOrigins and same-origin.
	AllowedOrigins []string
	// Addr is the listen address, used to check that Tailscale points here.
	Addr string
	// Tailscale replaces the tailscale command in tests.
	Tailscale phone.Run
}

// Server serves the breezed HTTP + WebSocket API and optional web UI.
type Server struct {
	desktop   *desktop.Host
	version   string
	accepting sync.Map // request ID to channel closed after durable acceptance
	recent    recentView
	engine    *engine.Engine
	token     string
	staticFS  fs.FS
	origins   map[string]bool
	mux       *http.ServeMux

	port      string
	tailscale phone.Run
	codes     phone.Codes
	devices   devices
}

// ErrNoToken is returned when Options.Token is empty.
var ErrNoToken = errors.New("server: a bearer token is required")

// maxBody bounds request bodies (chat attachments and voice uploads).
const maxBody = 12 << 20

// New constructs the HTTP handler.
func New(eng *engine.Engine, opts Options) (*Server, error) {
	tok := strings.TrimSpace(opts.Token)
	if tok == "" {
		return nil, ErrNoToken
	}
	s := &Server{
		engine:   eng,
		desktop:  opts.Desktop,
		version:  opts.Version,
		token:    tok,
		staticFS: opts.StaticFS,
		origins:  map[string]bool{},
		mux:      http.NewServeMux(),

		tailscale: opts.Tailscale,
	}
	_, s.port, _ = net.SplitHostPort(opts.Addr)
	for _, o := range append(append([]string{}, DefaultAllowedOrigins...), opts.AllowedOrigins...) {
		if o = strings.TrimRight(strings.TrimSpace(o), "/"); o != "" {
			s.origins[strings.ToLower(o)] = true
		}
	}
	if eng != nil {
		if err := s.devices.load(eng.DataDir); err != nil {
			return nil, err
		}
	}
	s.routes()
	return s, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Get("Origin")
	if origin != "" && s.originAllowed(r, origin) {
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", origin)
		h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		h.Set("Access-Control-Max-Age", "600")
		h.Add("Vary", "Origin")
	}
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/") {
		activation := s.desktop != nil && (r.URL.Path == "/api/desktop/open" || r.URL.Path == "/api/desktop/launch")
		if r.URL.Path != "/api/health" && r.URL.Path != "/api/pair" && !activation {
			token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
				token = ""
				if r.URL.Path == "/api/events" {
					token = r.URL.Query().Get("token")
				}
			}
			if subtle.ConstantTimeCompare([]byte(token), []byte(s.token)) != 1 {
				r = s.authorizePhone(w, r, token)
				if r == nil {
					return
				}
			}
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	}
	s.mux.ServeHTTP(w, r)
}

// Reverse proxies that rewrite Host must configure -allow-origin.
func (s *Server) originAllowed(r *http.Request, origin string) bool {
	o := strings.ToLower(strings.TrimRight(origin, "/"))
	if s.origins[o] {
		return true
	}
	u, err := url.Parse(o)
	if err != nil || u.Host == "" {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && u.User == nil && u.Path == "" && u.RawQuery == "" && u.Fragment == "" && strings.EqualFold(u.Host, r.Host)
}

func (s *Server) routes() {
	m := s.mux
	m.HandleFunc("GET /api/health", s.handleHealth)
	if s.desktop != nil {
		m.HandleFunc("POST /api/desktop/open", s.desktop.Activate)
		m.HandleFunc("POST /api/desktop/launch", s.handleLaunch)
		m.HandleFunc("POST /api/desktop/quit", s.handleQuit)
		m.HandleFunc("POST /api/desktop/reveal", s.handleReveal)
	}
	m.HandleFunc("POST /api/directories", s.handleDirectories)
	m.HandleFunc("POST /api/desktop-view", s.handleDesktopView)
	m.HandleFunc("GET /api/state", s.handleState)
	m.HandleFunc("GET /api/briefing", s.handleBriefing)
	m.HandleFunc("POST /api/briefing/summary", s.handleBriefingSummary)
	m.HandleFunc("POST /api/briefing/{item}", s.handleBriefingReview)
	m.HandleFunc("GET /api/events", s.handleEventsWS)

	m.HandleFunc("POST /api/connections/{service}", s.handleConnect)
	m.HandleFunc("POST /api/chatgpt", s.handleChatGPT)
	m.HandleFunc("GET /auth/callback", s.handleSignIn)
	m.HandleFunc("GET /oauth/callback", s.handleSignIn)
	m.HandleFunc("POST /api/mcp/{server}", s.handleMCP)
	m.HandleFunc("POST /api/chat/delivery", s.handleDelivery)
	m.HandleFunc("POST /api/chat", s.handleChat)
	m.HandleFunc("GET /api/chat/images/{message}/{block}", s.handleChatImage)
	m.HandleFunc("POST /api/chat/retry", s.handleChatRetry)
	m.HandleFunc("POST /api/chat/edit", s.handleChatEdit)
	m.HandleFunc("POST /api/chat/notes", s.handleChatNotes)
	m.HandleFunc("POST /api/chat/model", s.handleChatModel)
	m.HandleFunc("GET /api/models", s.handleModels)
	m.HandleFunc("POST /api/models/hide", s.handleHideModels)
	m.HandleFunc("GET /api/chat/commands", s.handleChatCommands)
	m.HandleFunc("POST /api/chat/effort", s.handleChatEffort)
	m.HandleFunc("POST /api/chat/search", s.handleSearch)
	m.HandleFunc("GET /api/chat/conversations/{ref}", s.handleConversation)
	m.HandleFunc("POST /api/chat/suggestions/{id}", s.handleSuggestion)
	m.HandleFunc("POST /api/voice/transcribe", s.handleVoiceTranscribe)
	m.HandleFunc("POST /api/chat/cancel", s.handleChatCancel)
	m.HandleFunc("POST /api/chat/waiting", s.handleChatWaiting)
	m.HandleFunc("POST /api/chat/copy", s.handleChatCopy)
	m.HandleFunc("GET /api/changes", s.handleChanges)
	m.HandleFunc("POST /api/changes/commit", s.handleCommit)
	m.HandleFunc("POST /api/chat/version", s.handleChatVersion)
	m.HandleFunc("POST /api/chat/follow", s.handleChatFollow)
	m.HandleFunc("POST /api/chat/undo", s.handleChatUndo)
	m.HandleFunc("POST /api/chat/access", s.handleChatAccess)
	m.HandleFunc("GET /api/chat/activity/{id}", s.handleActivity)
	m.HandleFunc("POST /api/chat/ask-again", s.handleChatAskAgain)
	m.HandleFunc("GET /api/chat/threads", s.handleThreads)
	m.HandleFunc("POST /api/chat/threads", s.handleThreads)
	m.HandleFunc("PATCH /api/chat/threads/{id}", s.handleThreads)
	m.HandleFunc("DELETE /api/chat/threads/{id}", s.handleThreads)
	m.HandleFunc("DELETE /api/chat/threads/{id}/permanent", func(w http.ResponseWriter, r *http.Request) {
		turnError(w, s.engine.DeleteThread(r.Context(), r.PathValue("id"), r.URL.Query().Get("head")), http.StatusOK)
	})
	m.HandleFunc("GET /api/chat/archives", s.handleArchives)
	m.HandleFunc("GET /api/chat/archives/{id}", s.handleArchives)
	m.HandleFunc("POST /api/chat/archives/{id}/restore", s.handleRestore)

	m.HandleFunc("POST /api/approvals/{id}", s.handleApprovalAction)
	m.HandleFunc("POST /api/inbox/{id}/dismiss", s.handleInboxDismiss)

	m.HandleFunc("POST /api/chat/folder", s.handleFileChat)
	m.HandleFunc("POST /api/chat/leave", s.handleLeaveFolder)
	m.HandleFunc("GET /api/folder/preview", s.handlePreview)
	m.HandleFunc("GET /api/folder/contents", s.handleContents)
	m.HandleFunc("POST /api/folder/open", s.handleOpenFolder)
	m.HandleFunc("POST /api/folder/file", s.handleSaveFolderFile)
	m.HandleFunc("POST /api/folder/pin", s.handlePin)
	m.HandleFunc("GET /api/folder/files", s.handleFolderFiles)
	m.HandleFunc("GET /api/projects", s.handleProjects)
	m.HandleFunc("POST /api/projects", s.handleProjects)
	m.HandleFunc("POST /api/projects/work", s.handleWorkFolder)
	m.HandleFunc("POST /api/projects/access", s.handleFolderAccess)
	m.HandleFunc("GET /api/notes", s.handleNotes)
	m.HandleFunc("POST /api/notes", s.handleSaveNote)
	m.HandleFunc("GET /api/notes/{id}/history", s.handleNoteHistory)
	m.HandleFunc("GET /api/notes/{id}/history/{version}", s.handleNoteHistory)
	m.HandleFunc("POST /api/notes/{id}/task", s.handleTask)

	m.HandleFunc("POST /api/memory/changes/{id}/undo", s.handleMemoryUndo)

	m.HandleFunc("GET /api/artifacts", s.handleArtifactsList)
	m.HandleFunc("POST /api/artifacts", s.handleArtifactCreate)
	m.HandleFunc("GET /api/artifacts/{slug}", s.handleArtifactGet)
	m.HandleFunc("PUT /api/artifacts/{slug}", s.handleArtifactPut)
	m.HandleFunc("DELETE /api/artifacts/{slug}", s.handleArtifactDelete)
	m.HandleFunc("GET /api/artifacts/{slug}/data", s.handleArtifactDataGet)
	m.HandleFunc("PUT /api/artifacts/{slug}/data", s.handleArtifactDataPut)
	m.HandleFunc("POST /api/artifacts/{slug}/data/undo", s.handleArtifactUndoData)
	m.HandleFunc("GET /api/artifacts/{slug}/versions", s.handleArtifactVersions)
	m.HandleFunc("GET /api/artifacts/{slug}/versions/{id}", s.handleArtifactVersion)
	m.HandleFunc("POST /api/artifacts/{slug}/versions/{id}/restore", s.handleArtifactRestore)
	m.HandleFunc("POST /api/artifacts/{slug}/pin", s.handleArtifactPin)
	m.HandleFunc("POST /api/artifacts/{slug}/refresh", s.handleArtifactRefresh)

	m.HandleFunc("GET /api/settings", s.handleSettingsGet)
	m.HandleFunc("POST /api/settings", s.handleSettingsUpdate)
	m.HandleFunc("PUT /api/settings", s.handleSettingsUpdate)
	m.HandleFunc("POST /api/notify/test", s.handleNotifyTest)
	m.HandleFunc("DELETE /api/phone/devices/{id}", s.handleRevoke)
	m.HandleFunc("GET /api/phone", s.handlePhone)
	m.HandleFunc("POST /api/phone/code", s.handlePhoneCode)
	m.HandleFunc("POST /api/pair", s.handlePair)
	m.HandleFunc("POST /api/push", s.handlePush)
	m.HandleFunc("DELETE /api/push/{id}", s.handlePush)

	if s.staticFS != nil {
		fileServer := http.FileServer(http.FS(s.staticFS))
		m.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
			clean := strings.TrimPrefix(r.URL.Path, "/")
			// Recheck pages, or an installed app keeps running an old version.
			w.Header().Set("Cache-Control", "no-cache")
			if clean == "" {
				fileServer.ServeHTTP(w, r)
				return
			}
			if _, err := fs.Stat(s.staticFS, clean); err == nil {
				if strings.HasPrefix(clean, "assets/") {
					// Vite names each asset after its content.
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				fileServer.ServeHTTP(w, r)
				return
			}
			r2 := r.Clone(r.Context())
			r2.URL.Path = "/"
			fileServer.ServeHTTP(w, r2)
		})
	} else {
		m.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, map[string]string{
				"service": "breezed",
				"status":  "ok",
				"hint":    "Run breezed with -static ui/dist to serve the web UI.",
			})
		})
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "service": "breezed"})
}

func decodeJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		return errors.New("invalid JSON body")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"ok": false, "error": msg})
}

func writeOK(w http.ResponseWriter, status int, extra map[string]any) {
	body := map[string]any{"ok": true, "error": ""}
	for k, v := range extra {
		body[k] = v
	}
	writeJSON(w, status, body)
}
