package workers

import (
	"context"
	"fmt"
	"testing"

	"github.com/lukemuz/breeze/internal/config"
)

func TestBoundedHistoryAndRestart(t *testing.T) {
	dir := t.TempDir()
	m := OpenManager(dir, nil)
	cfg := config.Default(dir)
	lookups := 0
	m.SetRunner(func(ctx context.Context, _ string, args []string, _ string, onLine func(string)) (string, error) {
		onLine("transient")
		return "receipt", nil
	}, func(bin string) (string, error) { lookups++; return bin, nil })
	m.Detect(cfg)
	m.Detect(cfg)
	if lookups != len(KnownSpecs) {
		t.Fatal("repeated PATH lookups")
	}
	m.jobs["running"] = &Job{ID: "running", Status: JobRunning}
	for i := 0; i < historyLimit+3; i++ {
		if _, err := m.Run(t.Context(), "codex", fmt.Sprint(i), dir, cfg.Workers["codex"]); err != nil {
			t.Fatal(err)
		}
	}
	if len(m.ListJobs()) != historyLimit+1 || m.jobs["running"] == nil {
		t.Fatal("evicted running job or missed cap")
	}
	list := OpenManager(dir, nil).ListJobs()
	if len(list) != historyLimit || list[len(list)-1].Prompt != "3" {
		t.Fatal("wrong history length or order", len(list))
	}
	for _, j := range list {
		if j.Status != JobDone || j.Summary != "receipt" || len(j.Logs) > 0 {
			t.Fatal(j)
		}
	}
}
