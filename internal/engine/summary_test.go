package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/briefing"
	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/notebook"
	"github.com/lukemuz/luft"
)

type summaryProvider struct {
	requests []luft.ProviderRequest
	fail     bool
}

func (p *summaryProvider) Call(_ context.Context, r luft.ProviderRequest) (luft.ProviderResponse, error) {
	p.requests = append(p.requests, r)
	if p.fail {
		return luft.ProviderResponse{}, errors.New("sensitive upstream error")
	}
	return luft.ProviderResponse{StopReason: "end_turn", Content: []luft.ContentBlock{{Type: luft.TypeText, Text: "Call the movers today."}}}, nil
}
func (p *summaryProvider) Stream(ctx context.Context, r luft.ProviderRequest, _ func(luft.ContentBlock)) (luft.ProviderResponse, error) {
	return p.Call(ctx, r)
}

func enableSummary(t *testing.T, e *Engine) notebook.Note {
	t.Helper()
	_, err := e.Settings.Update(func(s *config.Settings) {
		s.Provider = config.ProviderLocal
		s.BriefingProvider = config.ProviderLocal
	})
	if err != nil {
		t.Fatal(err)
	}
	n, err := e.Notebook.Save(notebook.Note{Metadata: notebook.Metadata{Title: "Move", Access: "general"},
		Body: "- [ ] Call movers @2020-01-01\nOther private text in a shared note"})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSummaryCachingAndPrivacy(t *testing.T) {
	e := newTestEngine(t)
	p := &summaryProvider{}
	e.SetCustomProvider(p)
	n := enableSummary(t, e)
	_, err := e.Notebook.Save(notebook.Note{Metadata: notebook.Metadata{Title: "Private", Access: "private"}, Body: "- [ ] Secret @2020-01-01"})
	if err != nil {
		t.Fatal(err)
	}
	report := func() briefing.Report { return e.BriefingReport(time.Now()) }
	rep := report()
	for _, kind := range []string{"meeting", "follow", "decision", "warning", "update"} {
		rep.Items = append(rep.Items, briefing.Item{Kind: kind, Title: "Secret", Section: "needs"})
	}
	if got := e.summaryInput(rep); strings.Contains(got, "Secret") || !strings.Contains(got, "Call movers") {
		t.Fatal(got)
	}
	if got := e.SummaryFor(rep); got.Status != "pending" || len(p.requests) != 0 {
		t.Fatal(got)
	}
	e.GenerateSummary(t.Context(), false)
	e.GenerateSummary(t.Context(), false)
	if len(p.requests) != 1 {
		t.Fatal("repeated call on unchanged input", len(p.requests))
	}
	req := p.requests[0]
	input := luft.TextContent(req.Messages[0])
	if len(req.Messages) != 1 || len(req.Tools) != 0 || len(req.ProviderTools) != 0 ||
		strings.Contains(input, "Secret") || strings.Contains(input, "Other private") || !strings.Contains(input, "Call movers") {
		t.Fatal(req)
	}
	if got := e.SummaryFor(report()); got.Status != "ready" || got.Text != "Call the movers today." {
		t.Fatal(got)
	}
	e.GenerateSummary(t.Context(), true)
	if len(p.requests) != 2 {
		t.Fatal("manual refresh failed")
	}
	n.Body = "- [ ] Get quotes @2020-01-01"
	if n, err = e.Notebook.Save(n); err != nil {
		t.Fatal(err)
	}
	if got := e.SummaryFor(report()); got.Status != "pending" || got.Text != "" {
		t.Fatal("stale briefing", got)
	}
	p.fail = true
	e.GenerateSummary(t.Context(), false)
	e.GenerateSummary(t.Context(), false)
	if got := e.SummaryFor(report()); got.Status != "error" || got.Text != "" || len(p.requests) != 3 {
		t.Fatal("retry or output leak", got)
	}
	p.fail = false
	e.GenerateSummary(t.Context(), true)
	n.Access = "private"
	if _, err = e.Notebook.Save(n); err != nil {
		t.Fatal(err)
	}
	e.GenerateSummary(t.Context(), true)
	if got := e.SummaryFor(report()); got.Status != "empty" || got.Text != "" || len(p.requests) != 4 {
		t.Fatal("revoked data", got)
	}
}

func TestSummaryProviderAndConcurrency(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "")
	e := newTestEngine(t)
	enableSummary(t, e)
	p := &gatedProvider{entered: make(chan struct{}), release: make(chan struct{})}
	e.SetCustomProvider(p)
	done := make(chan struct{})
	go func() { defer close(done); e.GenerateSummary(t.Context(), false) }()
	select {
	case <-p.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("no request")
	}
	if got := e.SummaryFor(e.BriefingReport(time.Now())); got.Status != "generating" {
		t.Fatal(got)
	}
	e.GenerateSummary(t.Context(), true)
	close(p.release)
	<-done
	for _, tc := range []struct {
		provider, enabled config.ProviderKind
		want              string
	}{
		{config.ProviderOpenRouter, config.ProviderLocal, "ready"},
		{config.ProviderClaudeCode, config.ProviderLocal, "ready"},
		{config.ProviderLocal, config.ProviderOpenRouter, "unavailable"},
		{config.ProviderLocal, config.ProviderClaudeCode, "off"},
		{config.ProviderLocal, "", "off"},
		{config.ProviderChatGPT, config.ProviderChatGPT, "unavailable"},
		{"", "", "off"},
	} {
		_, err := e.Settings.Update(func(s *config.Settings) { s.Provider = tc.provider; s.BriefingProvider = tc.enabled })
		if err != nil {
			t.Fatal(err)
		}
		got := e.SummaryFor(e.BriefingReport(time.Now()))
		if got.Status != tc.want || (tc.want != "ready" && got.Text != "") {
			t.Fatalf("%+v -> %+v", tc, got)
		}
	}
	// CLI-agent default can generate a Today summary via an independent local provider.
	_, err := e.Settings.Update(func(s *config.Settings) {
		s.Provider = config.ProviderClaudeCode
		s.BriefingProvider = config.ProviderLocal
	})
	if err != nil {
		t.Fatal(err)
	}
	sp := &summaryProvider{}
	e.SetCustomProvider(sp)
	e.GenerateSummary(t.Context(), true)
	if got := e.SummaryFor(e.BriefingReport(time.Now())); got.Status != "ready" || got.Text != "Call the movers today." {
		t.Fatalf("CLI default with independent briefing provider failed: %+v", got)
	}
}
