//go:build !windows

package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/agents/agentstest"
	"github.com/lukemuz/breeze/internal/chats"
	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/luft"
)

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("still waiting: " + what)
		}
	}
}

// while sends a message, and another one once the first is being answered.
func while(t *testing.T, e *Engine, session, first, second string, ready func(rows []ChatMessage) bool) {
	t.Helper()
	if queued, err := e.Send(t.Context(), ChatRequest{SessionID: session, RequestID: "first-" + first, Text: first}); err != nil || queued {
		t.Fatal(queued, err)
	}
	eventually(t, "a step", func() bool {
		rows, busy, _, _ := e.Messages(t.Context(), session)
		return busy && ready(rows)
	})
	if queued, err := e.Send(t.Context(), ChatRequest{SessionID: session, RequestID: "second-" + second, Text: second}); err != nil || !queued {
		t.Fatal(queued, err)
	}
}

func said(t *testing.T, e *Engine, session string) (rows []string) {
	t.Helper()
	list, _, _, _ := e.Messages(t.Context(), session)
	for _, m := range list {
		rows = append(rows, m.Role+": "+m.Body)
	}
	return rows
}

// gate holds the model back at one call until the test lets it go.
type gate struct {
	luft.Provider
	at      int
	calls   *int
	reached chan struct{}
	open    chan struct{}
	seen    *[]luft.ProviderRequest
}

func gated(p luft.Provider, at int) gate {
	return gate{p, at, new(int), make(chan struct{}), make(chan struct{}), new([]luft.ProviderRequest)}
}

func (g gate) Stream(ctx context.Context, r luft.ProviderRequest, on func(luft.ContentBlock)) (luft.ProviderResponse, error) {
	*g.calls++
	*g.seen = append(*g.seen, r)
	if *g.calls == g.at {
		close(g.reached)
		select {
		case <-g.open:
		case <-ctx.Done():
			return luft.ProviderResponse{}, ctx.Err()
		}
	}
	return g.Provider.Stream(ctx, r, on)
}

func (g gate) Call(ctx context.Context, r luft.ProviderRequest) (luft.ProviderResponse, error) {
	return g.Stream(ctx, r, func(luft.ContentBlock) {})
}

func TestMessagesWhileItWorks(t *testing.T) {
	for _, c := range []struct {
		name string
		at   int
		want []string
	}{
		// During a step, the model reads it before its next one.
		{"between steps", 1, []string{"user: Look", "activity: Read main.go", "user: And be brief", "assistant: Done"}},
		// During the last answer, it gets one of its own.
		{"after the answer", 2, []string{"user: Look", "activity: Read main.go", "assistant: Done", "user: And be brief", "assistant: Brief"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newTestEngine(t)
			_, session := linkedProject(t, e, map[string]string{"main.go": "package main\n"})
			g := gated(&scriptedProvider{turns: []luft.ProviderResponse{call("read_file", "one", args{"path": "main.go"}), say("Done"), say("Brief")}}, c.at)
			e.SetCustomProvider(g)
			if _, err := e.Send(t.Context(), ChatRequest{SessionID: session, RequestID: "request-one", Text: "Look"}); err != nil {
				t.Fatal(err)
			}
			<-g.reached
			req := ChatRequest{SessionID: session, RequestID: "request-two", Text: "And be brief"}
			if queued, err := e.Send(t.Context(), req); err != nil || !queued {
				t.Fatal(queued, err)
			}
			if w := e.Waiting(t.Context(), session); len(w) != 1 || w[0].Body != "And be brief" {
				t.Fatal(w)
			}
			if _, err := e.Send(t.Context(), req); !errors.Is(err, chats.ErrDelivery) {
				t.Fatal("sent twice", err)
			}
			close(g.open)
			eventually(t, "the reply", func() bool { return !e.SessionBusy(session) && len(e.Waiting(t.Context(), session)) == 0 })
			if got := said(t, e, session); !slices.Equal(got, c.want) {
				t.Fatalf("%q", got)
			}
			// The model saw it as the newest message, in one unbroken conversation.
			seen := (*g.seen)[c.at].Messages
			if last := seen[len(seen)-1]; !isUserTurn(last) || luft.TextContent(last) != "And be brief" || len(seen) < 4 {
				t.Fatalf("%+v", seen)
			}
		})
	}
}

func TestStopKeepsWaitingMessages(t *testing.T) {
	e := newTestEngine(t)
	g := gated(&scriptedProvider{turns: []luft.ProviderResponse{say("One"), say("Two")}}, 1)
	e.SetCustomProvider(g)
	send := func(id, text string) {
		t.Helper()
		if _, err := e.Send(t.Context(), ChatRequest{SessionID: MainSession, RequestID: "request-" + id, Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	send("one", "First")
	<-g.reached
	send("two", "Second")
	send("three", "Third")
	if err := e.TakeBack(t.Context(), MainSession, "request-three"); err != nil {
		t.Fatal(err)
	}
	if err := e.TakeBack(t.Context(), MainSession, "request-three"); !errors.Is(err, chats.ErrQueued) {
		t.Fatal(err)
	}
	e.CancelChat(MainSession)
	eventually(t, "the stop", func() bool { return !e.SessionBusy(MainSession) })
	time.Sleep(20 * time.Millisecond)
	if w := e.Waiting(t.Context(), MainSession); len(w) != 1 || e.SessionBusy(MainSession) {
		t.Fatal("a stop must leave it with the user", w)
	}
	// The next message takes it along, in the order they were written.
	send("four", "Fourth")
	eventually(t, "the reply", func() bool { return !e.SessionBusy(MainSession) && len(e.Waiting(t.Context(), MainSession)) == 0 })
	if got := said(t, e, MainSession); !slices.Equal(got, []string{"user: First", "user: Second\n\nFourth", "assistant: One"}) {
		t.Fatalf("%q", got)
	}
}

func TestAgentsHearMessagesWhileTheyWork(t *testing.T) {
	for _, kind := range agentKinds {
		for _, how := range []string{"hear", "late"} {
			t.Run(string(kind)+" "+how, func(t *testing.T) {
				log := agentstest.Install(t)
				e := newTestEngine(t)
				useAgents(t, e, true)
				_, session := linkedProject(t, e, map[string]string{"main.go": "package main\n"})
				agentChat(t, e, session, kind)
				first := how
				if kind == config.ProviderAntigravity {
					first = "run something" // It takes no messages while it works.
				}
				release := make(chan struct{})
				if kind == config.ProviderAntigravity {
					go func() {
						<-release
						for _, a := range e.Approvals.ListPending() {
							_, _ = e.Approvals.Resolve(a.ID, true)
						}
					}()
				}
				while(t, e, session, first, "use blue", func(rows []ChatMessage) bool {
					if kind == config.ProviderAntigravity {
						return len(e.Approvals.ListPending()) > 0
					}
					_, _, draft, _ := e.Messages(t.Context(), session)
					return strings.Contains(draft, "Looking.")
				})
				close(release)
				eventually(t, "the reply", func() bool { return !e.SessionBusy(session) && len(e.Waiting(t.Context(), session)) == 0 })
				rows := said(t, e, session)
				at := slices.Index(rows, "user: use blue")
				if at < 1 || at == len(rows)-1 || !strings.HasPrefix(rows[len(rows)-1], "assistant: ") {
					t.Fatalf("%q", rows)
				}
				if how == "hear" && kind != config.ProviderAntigravity && !strings.Contains(rows[len(rows)-1], "Heard use blue") {
					t.Fatalf("%q", rows)
				}
				run := agentstest.Last(t, log, string(kind))
				if kind == config.ProviderAntigravity && run.Resumed != "session-agy" {
					t.Fatal("it should continue its session", run)
				}
				if last := storedMessages(t, e, session); last[len(last)-1].Native == nil {
					t.Fatal("the next message should continue this session")
				}
			})
		}
	}
}
