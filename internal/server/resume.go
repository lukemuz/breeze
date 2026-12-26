package server

import (
	"net/http"
	"sync"
)

// The last desktop view is just a navigation hint. It cannot grant access,
// select a model, dispatch a request or move the other device's cursor.
type desktopView struct {
	Session string `json:"session"`
	Note    string `json:"note,omitempty"`
}

type recentView struct {
	sync.Mutex
	view desktopView
}

func (s *Server) handleDesktopView(w http.ResponseWriter, r *http.Request) {
	var v desktopView
	if decodeJSON(r, &v) != nil || v.Session == "" {
		writeError(w, 400, "choose a chat")
		return
	}
	c, err := s.engine.Chats.Get(r.Context(), v.Session)
	if err != nil || !c.Archived.IsZero() {
		writeError(w, 404, "chat unavailable")
		return
	}
	if v.Note != "" {
		n, err := s.engine.Notebook.Get(v.Note)
		if err != nil || n.Project != c.Folder || n.Archived {
			writeError(w, 404, "document unavailable")
			return
		}
	}
	s.recent.Lock()
	changed := s.recent.view != v
	s.recent.view = v
	s.recent.Unlock()
	if changed {
		s.engine.Changed()
	}
	writeOK(w, 200, nil)
}
func (s *Server) resume(r *http.Request) *desktopView {
	if device(r).ID == "" {
		return nil
	}
	s.recent.Lock()
	defer s.recent.Unlock()
	v := s.recent.view
	if v.Session == "" {
		return nil
	}
	return &v
}
