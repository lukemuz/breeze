package server

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/lukemuz/breeze/internal/engine"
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

func (s *Server) handleInquiry(w http.ResponseWriter, r *http.Request) {
	var cmd engine.InquiryCommand
	if decodeJSON(r, &cmd) != nil {
		writeError(w, 400, "invalid inquiry")
		return
	}
	preview, err := s.engine.Inquire(r.Context(), r.PathValue("id"), cmd)
	if err != nil {
		writeError(w, 409, err.Error())
		return
	}
	writeJSON(w, 200, preview)
}
func (s *Server) handleRevise(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Input string `json:"input"`
	}
	if decodeJSON(r, &req) != nil {
		writeError(w, 400, "edited draft required")
		return
	}
	if err := s.engine.ReviseAction(r.PathValue("id"), r.PathValue("action"), req.Input); err != nil {
		writeError(w, 409, err.Error())
		return
	}
	writeOK(w, 200, nil)
}

func (s *Server) handleGoalAction(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Approved *bool  `json:"approved"`
		Reason   string `json:"reason"`
	}
	if decodeJSON(r, &req) != nil || req.Approved == nil || len(req.Reason) > 4000 {
		writeError(w, 400, "approval decision required")
		return
	}
	err := s.engine.ResolveAction(r.PathValue("id"), r.PathValue("action"), *req.Approved, req.Reason)
	if err != nil {
		writeError(w, 409, err.Error())
		return
	}
	writeOK(w, 200, nil)
}

func (s *Server) handleGoalMessage(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Message string `json:"message"`
	}
	if decodeJSON(r, &req) != nil || strings.TrimSpace(req.Message) == "" || len(req.Message) > 4000 {
		writeError(w, 400, "enter a message up to 4 KB")
		return
	}
	id := r.PathValue("id")
	g, err := s.engine.Goals.Get(id)
	if err != nil {
		writeError(w, 404, err.Error())
		return
	}
	if g.Locked() || s.engine.Runner.IsRunning(id) || g.Status != goals.StatusActive || g.Profile == "watch" || g.Profile == "compare" {
		writeError(w, 409, "wait for an active, idle goal")
		return
	}
	if err = s.engine.Goals.AppendNotes(id, time.Now().Format("2006-01-02 15:04")+" (user)", req.Message); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	s.engine.GoalChanged(id)
	if err = s.engine.Runner.RunNow(id, "message"); err != nil {
		writeOK(w, 200, map[string]any{"queued": true})
		return
	}
	writeOK(w, 202, nil)
}

func (s *Server) handleGoalCreate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		MCP         []string     `json:"mcp"`
		Passage     *string      `json:"passage"`
		App         string       `json:"app"`
		NoteID      string       `json:"note_id"`
		Project     string       `json:"project"`
		Profile     string       `json:"profile"`
		Source      string       `json:"source"`
		Worker      string       `json:"worker"`
		Connector   string       `json:"connector"`
		Budget      goals.Budget `json:"budget"`
		Title       string       `json:"title"`
		Objective   string       `json:"objective"`
		DoneWhen    string       `json:"done_when"`
		Tools       []string     `json:"tools"`
		DailyAt     string       `json:"daily_at"`
		CheckEvery  string       `json:"check_every"`
		MaxInterval string       `json:"max_interval"`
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
	if tools == nil && len(req.MCP) == 0 {
		tools = []string{goals.ToolWeb}
	}
	input := goals.Goal{
		DailyAt: req.DailyAt, MCP: req.MCP,
		NoteID:      req.NoteID,
		Project:     strings.TrimSpace(req.Project),
		Profile:     req.Profile,
		Source:      strings.TrimSpace(req.Source),
		Worker:      req.Worker,
		Connector:   req.Connector,
		App:         req.App,
		Budget:      req.Budget,
		Title:       req.Title,
		Objective:   req.Objective,
		DoneWhen:    req.DoneWhen,
		Tools:       tools,
		MinInterval: goals.Duration(minI),
		MaxInterval: goals.Duration(maxI),
		CreatedBy:   "user",
	}
	if req.Passage != nil {
		if err := s.engine.SelectPassage(&input, *req.Passage); err != nil {
			writeError(w, 400, err.Error())
			return
		}
	}
	if err := s.engine.ValidateGoal(input); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	g, err := s.engine.Goals.Create(input)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if g.DailyAt == "" {
		_ = s.engine.Runner.RunNow(g.ID, "manual")
	}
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

func (s *Server) handleGoalReceipt(w http.ResponseWriter, r *http.Request) {
	runs, err := s.engine.Goals.Runs(r.PathValue("id"), 0)
	if err != nil {
		writeError(w, goalErrStatus(err), err.Error())
		return
	}
	for _, run := range runs {
		if run.ID == r.PathValue("run") {
			writeJSON(w, 200, run)
			return
		}
	}
	writeError(w, 404, "This check is no longer in the retained history")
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
		DailyAt     *string       `json:"daily_at"`
		MCP         *[]string     `json:"mcp"`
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
	if req.Status != nil && *req.Status != goals.StatusActive && *req.Status != goals.StatusDone && *req.Status != goals.StatusPaused {
		writeError(w, http.StatusBadRequest, "status must be active, paused or done")
		return
	}
	if s.engine.Runner.IsRunning(id) {
		writeError(w, 409, "wait for the current check to finish")
		return
	}
	_, err = s.engine.Goals.Update(id, func(g *goals.Goal) error {
		if g.Locked() {
			return errors.New("resolve the current action first")
		}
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
		if req.DailyAt != nil {
			g.DailyAt = *req.DailyAt
		}
		if req.MCP != nil {
			g.MCP = *req.MCP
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
			g.DeferredFrom = nil
			g.Status = *req.Status
		}
		if req.MCP != nil || req.Tools != nil || req.Budget != nil {
			return s.engine.ValidateGoal(*g)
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
	s.engine.GoalChanged(id)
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
