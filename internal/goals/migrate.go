package goals

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// LegacyBriefing is a briefing card from the pre-goals scheduler.json.
type LegacyBriefing struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	CreatedAt string `json:"created_at"`
	Dismissed bool   `json:"dismissed"`
}

type legacyWatcher struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	Prompt          string `json:"prompt"`
	IntervalMinutes int    `json:"interval_minutes"`
	Enabled         bool   `json:"enabled"`
	LastRunAt       string `json:"last_run_at"`
}

type legacyState struct {
	Watchers []legacyWatcher  `json:"watchers"`
	Briefing []LegacyBriefing `json:"briefing"`
}

// MigrateLegacy converts dataDir/scheduler.json (watchers + briefing) into
// goals. Watchers keep their exact cadence (min = max = old interval) and the
// web tool they had. The old file is renamed to scheduler.json.migrated.
// It returns the non-dismissed briefing cards for the caller to move into the
// inbox, and whether a migration happened.
func MigrateLegacy(dataDir string, store *Store) ([]LegacyBriefing, bool, error) {
	p := filepath.Join(dataDir, "scheduler.json")
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var st legacyState
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, false, err
	}
	now := store.now()
	for _, w := range st.Watchers {
		if w.Prompt == "" {
			continue
		}
		interval := time.Duration(max(5, w.IntervalMinutes)) * time.Minute
		next := now
		if last, err := time.Parse(time.RFC3339, w.LastRunAt); err == nil {
			next = last.Add(interval)
		}
		status := StatusActive
		if !w.Enabled {
			status = StatusPaused
		}
		if _, err := store.Create(Goal{
			Title:       w.Title,
			Objective:   w.Prompt,
			Status:      status,
			Tools:       []string{ToolWeb},
			MinInterval: Duration(interval),
			MaxInterval: Duration(interval),
			NextRunAt:   next,
			CreatedBy:   "migration",
		}); err != nil {
			return nil, false, err
		}
	}
	var keep []LegacyBriefing
	for _, br := range st.Briefing {
		if !br.Dismissed && br.ID != "br_welcome" {
			keep = append(keep, br)
		}
	}
	if err := os.Rename(p, p+".migrated"); err != nil {
		return nil, false, err
	}
	return keep, true, nil
}
