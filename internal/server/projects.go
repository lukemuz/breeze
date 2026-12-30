package server

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/desktop"
	"github.com/lukemuz/breeze/internal/engine"
	"github.com/lukemuz/breeze/internal/notebook"
	"github.com/lukemuz/breeze/internal/projects"
)

type folderView struct {
	projects.Project
	Linked bool `json:"linked"`
	// Path is where it is, for people to read. NotesPath is where its notes
	// and pages are, which for a linked folder is another place.
	Path      string `json:"path"`
	NotesPath string `json:"notes_path"`
}

// readable leaves out where a folder is outside the home folder, unless the
// person asking is at this computer.
func readable(path string, desktop bool) string {
	if desktop || strings.HasPrefix(path, "~") {
		return path
	}
	return filepath.Base(path)
}

// handleContents lists the real files of a folder.
func (s *Server) handleContents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	places, err := s.engine.Contents(q.Get("folder"), q.Get("path"))
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	for i := range places {
		places[i].Path = readable(places[i].Path, device(r).ID == "")
	}
	writeJSON(w, 200, map[string]any{"places": places})
}

// handleOpenFolder shows a folder in the file manager of this computer.
func (s *Server) handleOpenFolder(w http.ResponseWriter, r *http.Request) {
	if device(r).ID != "" || !desktop.Direct(r) {
		writeError(w, 403, "Open folders on the computer that runs Breeze.")
		return
	}
	var input struct {
		Folder string
		Linked bool
	}
	if decodeJSON(r, &input) != nil {
		writeError(w, 400, "Choose a folder.")
		return
	}
	path, err := s.engine.FolderPath(input.Folder, input.Linked)
	if err != nil || desktop.OpenDirectory(path) != nil {
		writeError(w, 400, "Could not open this folder. Check that it still exists and your file manager is available.")
		return
	}
	writeOK(w, 200, nil)
}

// handlePin keeps a note or file at the top of the sidebar on every device.
func (s *Server) handlePin(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Item   string
		Pinned bool
	}
	if decodeJSON(r, &input) != nil || len(input.Item) > 4096 ||
		!strings.HasPrefix(input.Item, "note:") && !strings.HasPrefix(input.Item, "file:") {
		writeError(w, 400, "Choose a file to pin.")
		return
	}
	_, err := s.engine.Settings.Update(func(cfg *config.Settings) {
		pins := slices.DeleteFunc(slices.Clone(cfg.Pins), func(v string) bool { return v == input.Item })
		if input.Pinned {
			pins = append(pins, input.Item)
		}
		cfg.Pins = pins
	})
	if err != nil {
		writeError(w, 500, "Could not save this pin.")
		return
	}
	s.engine.Changed()
	writeOK(w, 200, nil)
}

func (s *Server) handleProjects(w http.ResponseWriter, r *http.Request) {
	here := device(r).ID == ""
	view := func(p projects.Project) folderView {
		out := folderView{
			Linked: p.Root != "", Path: readable(s.engine.ShortPath(p), here),
			NotesPath: readable(s.engine.ShortPath(projects.Project{Name: p.Name}), here),
		}
		if !here {
			p.Root = ""
		}
		out.Project = p
		return out
	}
	if r.Method == "POST" {
		var p projects.Project
		if decodeJSON(r, &p) != nil {
			writeError(w, 400, "invalid folder")
			return
		}
		if !here && p.Root != "" {
			writeError(w, 403, "Open a directory on the desktop.")
			return
		}
		p, err := s.engine.SaveFolder(p, here)
		if err != nil {
			status := 400
			if errors.Is(err, projects.ErrConflict) {
				status = 409
			}
			writeError(w, status, err.Error())
			return
		}
		writeJSON(w, 200, view(p))
		return
	}
	list, err := s.engine.ProjectList()
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	out := []folderView{}
	for _, p := range list {
		out = append(out, view(p))
	}
	writeJSON(w, 200, out)
}

// handleFolderAccess sets whether new chats in a folder work without asking.
func (s *Server) handleFolderAccess(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Folder string
		Auto   bool
	}
	if decodeJSON(r, &req) != nil {
		writeError(w, 400, "choose a folder")
		return
	}
	turnError(w, s.engine.SetFolderAuto(r.Context(), req.Folder, req.Auto), 200)
}

func (s *Server) handleFileChat(w http.ResponseWriter, r *http.Request) {
	var req struct{ Session, Folder string }
	if decodeJSON(r, &req) != nil {
		writeError(w, 400, "choose a folder")
		return
	}
	turnError(w, s.engine.FileChat(r.Context(), req.Session, req.Folder), 200)
}

// handleLeaveFolder ends a chat's work in a folder it picked up. A phone may do
// that too, because it only takes access away.
func (s *Server) handleLeaveFolder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SessionID string `json:"session_id"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	turnError(w, s.engine.LeaveFolder(r.Context(), req.SessionID), 200)
}

func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var preview engine.Preview
	var err error
	if q.Get("diff") == "true" {
		preview, err = s.engine.Changes(r.Context(), q.Get("folder"), q.Get("path"))
	} else {
		preview, err = s.engine.Preview(q.Get("folder"), q.Get("path"))
	}
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, preview)
}

func (s *Server) handleSaveFolderFile(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Folder   string  `json:"folder"`
		Path     string  `json:"path"`
		Revision string  `json:"revision"`
		Text     *string `json:"text"`
		Line     *int    `json:"line"`
		Done     *bool   `json:"done"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	var preview engine.Preview
	var err error
	switch {
	case req.Line != nil && req.Done != nil:
		preview, err = s.engine.ToggleFolderTask(r.Context(), req.Folder, req.Path, req.Revision, *req.Line, *req.Done)
	case req.Text != nil:
		preview, err = s.engine.SaveFolderFile(r.Context(), req.Folder, req.Path, req.Revision, *req.Text)
	default:
		writeError(w, 400, "provide text or a task toggle")
		return
	}
	if err != nil {
		status := 400
		if errors.Is(err, notebook.ErrConflict) {
			status = 409
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, 200, preview)
}

func (s *Server) handleFolderFiles(w http.ResponseWriter, r *http.Request) {
	files, err := s.engine.FolderFiles(r.Context(), r.URL.Query().Get("folder"))
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"files": files})
}

// The authenticated desktop can choose directories by name. This endpoint
// never reads their file contents and is absent from the phone allowlist.
func (s *Server) handleDirectories(w http.ResponseWriter, r *http.Request) {
	var req struct{ Path string }
	if decodeJSON(r, &req) != nil {
		writeError(w, 400, "Choose a directory.")
		return
	}
	path := req.Path
	if path == "" {
		path, _ = os.UserHomeDir()
	}
	dir, err := filepath.EvalSymlinks(path)
	if err != nil || !filepath.IsAbs(dir) {
		writeError(w, 400, "Cannot open this directory.")
		return
	}
	dirs, err := os.ReadDir(dir)
	if err != nil {
		writeError(w, 400, "Cannot read this directory.")
		return
	}
	type entry struct {
		Name string `json:"name"`
		Path string `json:"path"`
	}
	list := []entry{}
	for _, d := range dirs {
		if d.IsDir() && !strings.HasPrefix(d.Name(), ".") && d.Name() != "node_modules" {
			list = append(list, entry{d.Name(), filepath.Join(dir, d.Name())})
		}
	}
	writeJSON(w, 200, map[string]any{"path": dir, "parent": filepath.Dir(dir), "entries": list, "selectable": s.engine.CanLink(dir)})
}

func (s *Server) handleWorkFolder(w http.ResponseWriter, r *http.Request) {
	var input struct{ Folder, Path string }
	if decodeJSON(r, &input) != nil {
		writeError(w, 400, "Choose a subfolder.")
		return
	}
	p, err := s.engine.WorkInFolder(input.Folder, input.Path)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]string{"name": p.Name})
}

// handleChanges shows what changed in a project, or in a chat's separate copy.
func (s *Server) handleChanges(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	changes, err := s.engine.ProjectChanges(r.Context(), q.Get("folder"), q.Get("session"))
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, changes)
}

func (s *Server) handleCommit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Folder, Message string
		Paths           []string
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	commit, err := s.engine.CommitChanges(r.Context(), req.Folder, req.Message, req.Paths)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	writeOK(w, 200, map[string]any{"commit": commit})
}

func (s *Server) handleChatCopy(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SessionID string `json:"session_id"`
		Action    string `json:"action"`
	}
	if err := decodeJSON(r, &req); err != nil || req.Action != "bring" && req.Action != "combine" && req.Action != "discard" {
		writeError(w, 400, "choose what to do with the copy")
		return
	}
	conflicts, err := s.engine.EndCopy(r.Context(), req.SessionID, req.Action)
	if err != nil {
		turnError(w, err, 200)
		return
	}
	writeOK(w, 200, map[string]any{"conflicts": conflicts})
}
