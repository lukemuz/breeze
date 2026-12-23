// Package server exposes breezed over HTTP and WebSocket.
//
// Every /api/* route except /api/health requires the bearer token. The token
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
	engine   *engine.Engine
	token    string
	staticFS fs.FS
	origins  map[string]bool
	mux      *http.ServeMux

	port      string
	tailscale phone.Run
	codes     phone.Codes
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
		if r.URL.Path != "/api/health" && r.URL.Path != "/api/pair" && !s.authorized(r) {
			writeError(w, http.StatusUnauthorized, "unauthorized: missing or wrong token")
			return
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

func (s *Server) authorized(r *http.Request) bool {
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
		return subtle.ConstantTimeCompare([]byte(strings.TrimPrefix(auth, "Bearer ")), []byte(s.token)) == 1
	}
	if r.URL.Path == "/api/events" {
		if q := r.URL.Query().Get("token"); q != "" {
			return subtle.ConstantTimeCompare([]byte(q), []byte(s.token)) == 1
		}
	}
	return false
}

func (s *Server) routes() {
	m := s.mux
	m.HandleFunc("GET /api/health", s.handleHealth)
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
	m.HandleFunc("POST /api/chat", s.handleChat)
	m.HandleFunc("POST /api/chat/retry", s.handleChatRetry)
	m.HandleFunc("POST /api/chat/edit", s.handleChatEdit)
	m.HandleFunc("POST /api/chat/notes", s.handleChatNotes)
	m.HandleFunc("POST /api/chat/model", s.handleChatModel)
	m.HandleFunc("GET /api/models", s.handleModels)
	m.HandleFunc("POST /api/chat/search", s.handleSearch)
	m.HandleFunc("GET /api/chat/conversations/{ref}", s.handleConversation)
	m.HandleFunc("POST /api/chat/suggestions/{id}", s.handleSuggestion)
	m.HandleFunc("POST /api/voice/transcribe", s.handleVoiceTranscribe)
	m.HandleFunc("POST /api/chat/cancel", s.handleChatCancel)
	m.HandleFunc("POST /api/chat/version", s.handleChatVersion)
	m.HandleFunc("GET /api/chat/threads", s.handleThreads)
	m.HandleFunc("POST /api/chat/threads", s.handleThreads)
	m.HandleFunc("PATCH /api/chat/threads/{id}", s.handleThreads)
	m.HandleFunc("DELETE /api/chat/threads/{id}", s.handleThreads)
	m.HandleFunc("GET /api/chat/archives", s.handleArchives)
	m.HandleFunc("GET /api/chat/archives/{id}", s.handleArchives)
	m.HandleFunc("POST /api/chat/archives/{id}/restore", s.handleRestore)

	m.HandleFunc("POST /api/approvals/{id}", s.handleApprovalAction)
	m.HandleFunc("POST /api/inbox/{id}/dismiss", s.handleInboxDismiss)

	m.HandleFunc("GET /api/accounts", s.handleAccounts)
	m.HandleFunc("POST /api/accounts", s.handleAccounts)
	m.HandleFunc("GET /api/projects", s.handleProjects)
	m.HandleFunc("POST /api/projects", s.handleProjects)
	m.HandleFunc("GET /api/notes", s.handleNotes)
	m.HandleFunc("POST /api/notes", s.handleSaveNote)
	m.HandleFunc("GET /api/notes/{id}/history", s.handleNoteHistory)
	m.HandleFunc("GET /api/notes/{id}/history/{version}", s.handleNoteHistory)
	m.HandleFunc("POST /api/notes/{id}/task", s.handleTask)
	m.HandleFunc("GET /api/goals", s.handleGoalsList)
	m.HandleFunc("POST /api/goals", s.handleGoalCreate)
	m.HandleFunc("GET /api/goals/{id}", s.handleGoalGet)
	m.HandleFunc("PATCH /api/goals/{id}", s.handleGoalPatch)
	m.HandleFunc("DELETE /api/goals/{id}", s.handleGoalDelete)
	m.HandleFunc("POST /api/goals/{id}/run", s.handleGoalRun)
	m.HandleFunc("POST /api/goals/{id}/actions/{action}/revise", s.handleRevise)
	m.HandleFunc("POST /api/goals/{id}/actions/{action}", s.handleGoalAction)
	m.HandleFunc("POST /api/goals/{id}/thread", s.handleGoalMessage)
	m.HandleFunc("POST /api/goals/{id}/answer", s.handleGoalAnswer)
	m.HandleFunc("GET /api/goals/{id}/runs/{run}", s.handleGoalReceipt)
	m.HandleFunc("GET /api/goals/{id}/runs", s.handleGoalRuns)

	m.HandleFunc("POST /api/jobs/{id}/cancel", s.handleJobCancel)
	m.HandleFunc("POST /api/workers/run", s.handleWorkerRun)

	m.HandleFunc("GET /api/memory/{key}", s.handleMemoryGet)
	m.HandleFunc("GET /api/memory/{key}/changes", s.handleMemoryChanges)
	m.HandleFunc("POST /api/memory/{key}/changes/{id}/undo", s.handleMemoryUndo)
	m.HandleFunc("PUT /api/memory/{key}", s.handleMemoryPut)
	m.HandleFunc("POST /api/memory/{key}", s.handleMemoryPut)

	m.HandleFunc("GET /api/artifacts", s.handleArtifactsList)
	m.HandleFunc("POST /api/artifacts", s.handleArtifactCreate)
	m.HandleFunc("GET /api/artifacts/{slug}", s.handleArtifactGet)
	m.HandleFunc("PUT /api/artifacts/{slug}", s.handleArtifactPut)
	m.HandleFunc("DELETE /api/artifacts/{slug}", s.handleArtifactDelete)
	m.HandleFunc("GET /api/artifacts/{slug}/data", s.handleArtifactDataGet)
	m.HandleFunc("PUT /api/artifacts/{slug}/data", s.handleArtifactDataPut)
	m.HandleFunc("POST /api/artifacts/{slug}/undo/{kind}", s.handleArtifactUndo)
	m.HandleFunc("POST /api/artifacts/{slug}/pin", s.handleArtifactPin)
	m.HandleFunc("POST /api/artifacts/{slug}/refresh", s.handleArtifactRefresh)

	m.HandleFunc("GET /api/settings", s.handleSettingsGet)
	m.HandleFunc("POST /api/settings", s.handleSettingsUpdate)
	m.HandleFunc("PUT /api/settings", s.handleSettingsUpdate)
	m.HandleFunc("POST /api/notify/test", s.handleNotifyTest)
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
