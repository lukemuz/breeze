package server

import (
	"fmt"
	"net"
	"net/http"
	"strconv"

	"github.com/lukemuz/breeze/internal/connectors"
)

// The OAuth redirect is always to the local daemon. Never derive an external
// callback from Host, forwarded headers, query params or the agent.
func callbackURL(r *http.Request) string {
	addr, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	if !ok || addr.Port == 0 || !(addr.IP.IsUnspecified() || addr.IP.Equal(net.IPv4(127, 0, 0, 1))) {
		return ""
	}
	path := "/oauth/callback"
	if r.URL.Path == "/auth/callback" || r.URL.Path == "/api/chatgpt" {
		path = "/auth/callback"
	}
	return "http://127.0.0.1:" + strconv.Itoa(addr.Port) + path
}
func (s *Server) handleConnect(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var req connectors.Setup
	r.Body = http.MaxBytesReader(w, r.Body, 16384)
	if decodeJSON(r, &req) != nil {
		writeError(w, 400, "invalid connection request")
		return
	}
	link, err := s.engine.Connections.Start(r.Context(), r.PathValue("service"), callbackURL(r), req)
	s.engine.GoalChanged("")
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	writeOK(w, 200, map[string]any{"authorize": link})
}

func (s *Server) handleSignIn(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	if !net.ParseIP(host).IsLoopback() || callbackURL(r) == "" || callbackURL(r) != "http://"+r.Host+r.URL.Path || len(r.URL.RawQuery) > 8192 {
		http.Error(w, "Use the same computer as Breeze to connect.", 400)
		return
	}
	values := r.URL.Query()
	if r.URL.Path == "/auth/callback" {
		err := s.engine.ChatGPT.Complete(r.Context(), callbackURL(r), values)
		s.engine.GoalChanged("")
		if err != nil {
			http.Error(w, "Could not connect ChatGPT. Return to Settings → Model in Breeze for details.", 400)
			return
		}
		fmt.Fprintln(w, "ChatGPT connected. Return to Breeze to choose your model.")
		return
	}
	code := values.Get("code")
	if values.Has("error") {
		code = ""
	}
	err := s.engine.Connections.Complete(r.Context(), values.Get("state"), code)
	s.engine.GoalChanged("")
	if err != nil {
		http.Error(w, "Breeze could not connect. Return to Settings → Connections for details.", 400)
		return
	}
	fmt.Fprintln(w, "Connected to Breeze. You can close this tab and return to the app.")
}

func (s *Server) handleChatGPT(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var req struct {
		Action, Revision, Model, Account string
		Background                       *bool
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if decodeJSON(r, &req) != nil {
		writeError(w, 400, "invalid ChatGPT request")
		return
	}
	m := s.engine.ChatGPT
	var link string
	var err error
	switch req.Action {
	case "signin":
		link, err = m.Start(r.Context(), callbackURL(r), req.Account, req.Revision)
	case "cancel":
		m.Cancel()
	case "signout":
		err = m.SignOut(r.Context(), req.Revision)
	case "refresh":
		err = m.RefreshModels(r.Context(), req.Revision)
	case "configure":
		err = m.Configure(req.Revision, req.Model, req.Background)
	default:
		writeError(w, 400, "unknown ChatGPT action")
		return
	}
	s.engine.GoalChanged("")
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	writeOK(w, 200, map[string]any{"authorize": link})
}
