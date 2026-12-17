package server

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/lukemuz/breeze/internal/goals"
)

func goalErrStatus(err error) int {
	switch {
	case errors.Is(err, goals.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, goals.ErrAlreadyRunning):
		return http.StatusConflict
	default:
		return http.StatusBadRequest
	}
}

func (s *Server) goalView(id string) (GoalView, error) {
	g, err := s.engine.Goals.Get(id)
	if err != nil {
		return GoalView{}, err
	}
	return GoalView{Goal: g, Running: s.engine.Runner.IsRunning(id)}, nil
}

func (s *Server) handleGoalsList(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.goalViews())
}

func (s *Server) handleGoalCreate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title       string   `json:"title"`
		Objective   string   `json:"objective"`
		DoneWhen    string   `json:"done_when"`
		Tools       []string `json:"tools"`
		CheckEvery  string   `json:"check_every"`
		MaxInterval string   `json:"max_interval"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	minI, err := goals.ParseInterval(req.CheckEvery)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	maxI, err := goals.ParseInterval(req.MaxInterval)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	tools := req.Tools
	if tools == nil {
		tools = []string{goals.ToolWeb}
	}
	g, err := s.engine.Goals.Create(goals.Goal{
		Title:       req.Title,
		Objective:   req.Objective,
		DoneWhen:    req.DoneWhen,
		Tools:       tools,
		MinInterval: goals.Duration(minI),
		MaxInterval: goals.Duration(maxI),
		CreatedBy:   "user",
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// Run right away so the user sees the goal working.
	_ = s.engine.Runner.RunNow(g.ID, "manual")
	v, _ := s.goalView(g.ID)
	writeOK(w, http.StatusOK, map[string]any{"goal": v})
}

func (s *Server) handleGoalGet(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	v, err := s.goalView(id)
	if err != nil {
		writeError(w, goalErrStatus(err), err.Error())
		return
	}
	notes, _ := s.engine.Goals.Notes(id)
	runs, _ := s.engine.Goals.Runs(id, 30)
	reverseRuns(runs)
	writeJSON(w, http.StatusOK, map[string]any{"goal": v, "notes": notes, "runs": runs})
}

func (s *Server) handleGoalRuns(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if n, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && n > 0 && n <= 400 {
		limit = n
	}
	runs, err := s.engine.Goals.Runs(r.PathValue("id"), limit)
	if err != nil {
		writeError(w, goalErrStatus(err), err.Error())
		return
	}
	reverseRuns(runs)
	writeJSON(w, http.StatusOK, runs)
}

func (s *Server) handleGoalPatch(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Title       *string       `json:"title"`
		Objective   *string       `json:"objective"`
		DoneWhen    *string       `json:"done_when"`
		Status      *goals.Status `json:"status"`
		Tools       *[]string     `json:"tools"`
		MinInterval *string       `json:"min_interval"`
		MaxInterval *string       `json:"max_interval"`
		Notes       *string       `json:"notes"`
		Budget      *goals.Budget `json:"budget"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var minI, maxI time.Duration
	var err error
	if req.MinInterval != nil {
		if minI, err = goals.ParseInterval(*req.MinInterval); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if req.MaxInterval != nil {
		if maxI, err = goals.ParseInterval(*req.MaxInterval); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if req.Status != nil && (*req.Status == goals.StatusNeedsUser || *req.Status == goals.StatusFailed || !req.Status.Valid()) {
		writeError(w, http.StatusBadRequest, "status must be active, paused or done")
		return
	}
	_, err = s.engine.Goals.Update(id, func(g *goals.Goal) error {
		if req.Title != nil && strings.TrimSpace(*req.Title) != "" {
			g.Title = strings.TrimSpace(*req.Title)
		}
		if req.Objective != nil {
			if strings.TrimSpace(*req.Objective) == "" {
				return errors.New("objective cannot be empty")
			}
			g.Objective = strings.TrimSpace(*req.Objective)
		}
		if req.DoneWhen != nil {
			g.DoneWhen = strings.TrimSpace(*req.DoneWhen)
		}
		if req.Tools != nil {
			g.Tools = *req.Tools
		}
		if minI > 0 {
			g.MinInterval = goals.Duration(minI)
		}
		if maxI > 0 {
			g.MaxInterval = goals.Duration(maxI)
		}
		if req.Budget != nil {
			g.Budget = *req.Budget
		}
		if req.Status != nil && *req.Status != g.Status {
			if *req.Status == goals.StatusActive {
				g.Question = ""
				g.ConsecutiveErrors = 0
				g.NextRunAt = time.Now().UTC()
			}
			g.Status = *req.Status
		}
		return nil
	})
	if err != nil {
		writeError(w, goalErrStatus(err), err.Error())
		return
	}
	if req.Notes != nil {
		if err := s.engine.Goals.SetNotes(id, *req.Notes); err != nil {
			writeError(w, goalErrStatus(err), err.Error())
			return
		}
	}
	v, _ := s.goalView(id)
	writeOK(w, http.StatusOK, map[string]any{"goal": v})
}

func (s *Server) handleGoalDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.engine.DeleteGoal(r.PathValue("id")); err != nil {
		writeError(w, goalErrStatus(err), err.Error())
		return
	}
	writeOK(w, http.StatusOK, nil)
}

func (s *Server) handleGoalRun(w http.ResponseWriter, r *http.Request) {
	if err := s.engine.Runner.RunNow(r.PathValue("id"), "manual"); err != nil {
		writeError(w, goalErrStatus(err), err.Error())
		return
	}
	writeOK(w, http.StatusAccepted, nil)
}

func (s *Server) handleGoalAnswer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Answer string `json:"answer"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.engine.Runner.Answer(r.PathValue("id"), req.Answer); err != nil {
		writeError(w, goalErrStatus(err), err.Error())
		return
	}
	writeOK(w, http.StatusAccepted, nil)
}

func reverseRuns(runs []goals.RunRecord) {
	for i, j := 0, len(runs)-1; i < j; i, j = i+1, j-1 {
		runs[i], runs[j] = runs[j], runs[i]
	}
}
