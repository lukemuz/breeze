package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/lukemuz/breeze/internal/artifacts"
	"github.com/lukemuz/breeze/internal/engine"
)

// Artifact HTML is never served as a page by breezed. The UI fetches it over
// the authenticated API and renders it in a sandboxed iframe (srcdoc, opaque
// origin, no network) with a postMessage bridge for data and memory.

func (s *Server) handleArtifactsList(w http.ResponseWriter, _ *http.Request) {
	items, err := s.engine.Artifacts.List()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

type artifactBody struct {
	Slug          string `json:"slug"`
	Title         string `json:"title"`
	Description   string `json:"description"`
	HTML          string `json:"html"`
	Pinned        bool   `json:"pinned"`
	RefreshPrompt string `json:"refresh_prompt"`
}

func (s *Server) handleArtifactCreate(w http.ResponseWriter, r *http.Request) {
	var req artifactBody
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(req.HTML) == "" {
		writeError(w, http.StatusBadRequest, "html is required")
		return
	}
	s.putArtifact(w, req)
}

func (s *Server) handleArtifactPut(w http.ResponseWriter, r *http.Request) {
	var req artifactBody
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Slug = r.PathValue("slug")
	s.putArtifact(w, req)
}

func (s *Server) putArtifact(w http.ResponseWriter, req artifactBody) {
	art, err := s.engine.Artifacts.Put(artifacts.Meta{
		Slug:          req.Slug,
		Title:         req.Title,
		Description:   req.Description,
		Pinned:        req.Pinned,
		RefreshPrompt: req.RefreshPrompt,
	}, req.HTML)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, http.StatusOK, map[string]any{"artifact": art})
}

func (s *Server) handleArtifactGet(w http.ResponseWriter, r *http.Request) {
	art, err := s.engine.Artifacts.Get(r.PathValue("slug"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, art)
}

func (s *Server) handleArtifactDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.engine.Artifacts.Delete(r.PathValue("slug")); err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeOK(w, http.StatusOK, nil)
}

func (s *Server) handleArtifactDataGet(w http.ResponseWriter, r *http.Request) {
	raw, err := s.engine.Artifacts.GetData(r.PathValue("slug"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (s *Server) handleArtifactDataPut(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.engine.Artifacts.PutData(r.PathValue("slug"), json.RawMessage(body)); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, http.StatusOK, nil)
}

func (s *Server) handleArtifactUndoData(w http.ResponseWriter, r *http.Request) {
	if err := s.engine.Artifacts.UndoData(r.PathValue("slug")); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, http.StatusOK, nil)
}

func (s *Server) handleArtifactVersions(w http.ResponseWriter, r *http.Request) {
	list, err := s.engine.Artifacts.Versions(r.PathValue("slug"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleArtifactVersion(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	html, err := s.engine.Artifacts.Version(r.PathValue("slug"), id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"html": html})
}

func (s *Server) handleArtifactRestore(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	art, err := s.engine.Artifacts.Restore(r.PathValue("slug"), id)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeOK(w, http.StatusOK, map[string]any{"artifact": art})
}

func (s *Server) handleArtifactPin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Pinned bool `json:"pinned"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	meta, err := s.engine.Artifacts.SetPinned(r.PathValue("slug"), req.Pinned)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeOK(w, http.StatusOK, map[string]any{"meta": meta})
}

func (s *Server) handleArtifactRefresh(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Prompt string `json:"prompt"`
	}
	_ = decodeJSON(r, &req)
	session, err := s.engine.RefreshArtifact(context.Background(), r.PathValue("slug"), req.Prompt)
	if err != nil {
		status := http.StatusNotFound
		if errors.Is(err, engine.ErrBusy) {
			status = http.StatusConflict
		}
		writeError(w, status, err.Error())
		return
	}
	writeOK(w, http.StatusAccepted, map[string]any{"session_id": session})
}
