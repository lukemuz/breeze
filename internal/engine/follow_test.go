package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/chats"
	"github.com/lukemuz/luft"
)

func TestWhen(t *testing.T) {
	zone := time.FixedZone("test", -5*3600)
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, zone) // A Wednesday.
	for raw, want := range map[string]string{
		"45m":                       "2026-12-23 10:45",
		"in 6h":                     "2026-12-23 16:00",
		"2d":                        "2026-12-25 10:00",
		"1w":                        "2026-12-30 10:00",
		"18:30":                     "2026-12-23 18:30",
		"at 9:00":                   "2026-12-24 09:00",
		"8am":                       "2026-12-24 08:00",
		"Tomorrow 08:00":            "2026-12-24 08:00",
		"tomorrow at 7:15am":        "2026-12-24 07:15",
		"tomorrow":                  "2026-12-24 09:00",
		"monday 09:00":              "2026-12-28 09:00",
		"wed 09:00":                 "2026-12-30 09:00",
		"Wednesday 11:00":           "2026-12-23 11:00",
		"2027-01-31 09:00":          "2027-01-31 09:00",
		"2027-01-31":                "2027-01-31 09:00",
		"2026-12-24T12:00:00-05:00": "2026-12-24 12:00",
	} {
		got, err := when(raw, now)
		if err != nil || got.In(zone).Format("2006-01-02 15:04") != want {
			t.Errorf("%q: got %v %v, want %s", raw, got, err, want)
		}
	}
	for _, raw := range []string{"", "soon", "-2h", "0h", "25:00", "today 08:00", "d", "99999d"} {
		if got, err := when(raw, now); err == nil {
			t.Errorf("%q: accepted as %v", raw, got)
		}
	}
	if f, _, err := schedule(chats.Follow{}, "1m", now); err != nil || f.Next.Sub(now) != minGap {
		t.Fatal(f, err)
	}
	if _, _, err := schedule(chats.Follow{}, "2020-01-01 09:00", now); err != nil {
		t.Fatal("a past date should mean soon", err)
	}
}

// following starts a chat that watches fares.
func following(t *testing.T, e *Engine, change func(*chats.Follow)) string {
	t.Helper()
	f := chats.Follow{What: "Watch fares to Lisbon", Since: time.Now(), Next: time.Now().Add(-time.Minute), Again: "6h"}
	if change != nil {
		change(&f)
	}
	id := "chat-fares"
	if err := e.Chats.Create(t.Context(), chats.Chat{ID: id, Title: "Lisbon", Options: chats.Options{Follow: &f}}); err != nil {
		t.Fatal(err)
	}
	return id
}

func getChat(t *testing.T, e *Engine, id string) chats.Chat {
	t.Helper()
	c, err := e.Chats.Get(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (e *Engine) tickAt(now time.Time) {
	e.checkDue(context.Background(), now)
	e.Wait()
}

func TestChatKeepsGoing(t *testing.T) {
	e := newTestEngine(t)
	p := &scriptedProvider{turns: []luft.ProviderResponse{
		call("follow_up", "f", map[string]any{"what": "Watch fares to Lisbon", "next": "6h", "asked": true}), say("I’ll watch fares and write here."),
		call("stay_quiet", "q", map[string]string{"note": "Still $700", "next": "2h"}),
		say("Fares dropped to $500."),
	}}
	e.SetCustomProvider(p)
	th, err := e.CreateThread(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.SendMessage(t.Context(), th.ID, "watch fares to Lisbon"); err != nil {
		t.Fatal(err)
	}
	c := getChat(t, e, th.ID)
	if c.Follow == nil || c.Unread || time.Until(c.Follow.Next) < 5*time.Hour {
		t.Fatalf("%+v", c.Options)
	}
	now := time.Now()
	e.tickAt(now)
	if len(p.turns) != 2 {
		t.Fatal("checked early")
	}
	before := len(storedMessages(t, e, th.ID))
	e.tickAt(now.Add(7 * time.Hour))
	c = getChat(t, e, th.ID)
	if c.Unread || len(storedMessages(t, e, th.ID)) != before || len(c.Follow.Log) != 1 || c.Follow.Log[0].Note != "Still $700" || time.Until(c.Follow.Next) > 3*time.Hour {
		t.Fatalf("quiet check left a trace in the chat: %+v", c)
	}
	e.tickAt(now.Add(7 * time.Hour))
	c = getChat(t, e, th.ID)
	list, _, _, _ := e.Messages(t.Context(), th.ID)
	last := list[len(list)-2:]
	if !c.Unread || last[0].Role != "wake" || last[1].Body != "Fares dropped to $500." || !c.Follow.Log[1].Told || !c.Follow.Next.After(now) || strings.Contains(c.Preview, wakeMark) {
		t.Fatalf("%+v %+v", last, c)
	}
	if err := e.MarkRead(t.Context(), th.ID); err != nil || getChat(t, e, th.ID).Unread {
		t.Fatal("still unread", err)
	}
	if err := e.ArchiveThread(t.Context(), th.ID); err != nil {
		t.Fatal(err)
	}
	if c, _ := e.Chats.Get(t.Context(), th.ID); c.Follow != nil {
		t.Fatal("an archived chat keeps going")
	}
}

func TestUserComesFirst(t *testing.T) {
	e := newTestEngine(t)
	id := following(t, e, nil)
	p := &gatedProvider{entered: make(chan struct{}), release: make(chan struct{})}
	e.SetCustomProvider(p)
	e.checkDue(t.Context(), time.Now())
	<-p.entered
	if e.SessionBusy(id) {
		t.Fatal("a check blocks the chat")
	}
	e.SetCustomProvider(&scriptedProvider{turns: []luft.ProviderResponse{say("Sure.")}})
	if msg, err := e.SendMessage(t.Context(), id, "only direct flights"); err != nil || msg.Body != "Sure." {
		t.Fatal(msg, err)
	}
	e.Wait()
	c := getChat(t, e, id)
	if len(storedMessages(t, e, id)) != 2 || c.Unread || c.Follow == nil || c.Follow.Fails != 0 || time.Until(c.Follow.Next) > time.Hour {
		t.Fatalf("%+v", c.Follow)
	}
}

func TestStopEndsACheck(t *testing.T) {
	e := newTestEngine(t)
	id := following(t, e, nil)
	p := &gatedProvider{entered: make(chan struct{}), release: make(chan struct{})}
	e.SetCustomProvider(p)
	e.checkDue(t.Context(), time.Now())
	<-p.entered
	if err := e.StopFollow(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	e.Wait()
	if c := getChat(t, e, id); c.Follow != nil || c.Unread || len(storedMessages(t, e, id)) != 0 {
		t.Fatalf("%+v", c)
	}
	if e.CheckNow(t.Context(), id) == nil {
		t.Fatal("checked after a stop")
	}
}

func TestChecksAskBeforeActing(t *testing.T) {
	e := newTestEngine(t)
	id := following(t, e, nil)
	e.SetCustomProvider(&scriptedProvider{turns: []luft.ProviderResponse{
		call("notebook_propose", "n", map[string]string{"title": "Fares", "text": "$500"}), say("Saved the fare."),
	}})
	e.checkDue(t.Context(), time.Now())
	for len(e.Approvals.ListPending()) == 0 {
		time.Sleep(time.Millisecond)
	}
	if notes, _ := e.Notebook.List(); len(notes) != 0 {
		t.Fatal("changed something without asking")
	}
	// It may wait for an answer as long as needed.
	e.checkDue(t.Context(), time.Now().Add(5*time.Hour))
	if a := e.Approvals.ListPending(); len(a) != 1 || a[0].SessionID != id {
		t.Fatal(a)
	}
	e.Approvals.Resolve(e.Approvals.ListPending()[0].ID, true)
	e.Wait()
	if notes, _ := e.Notebook.List(); len(notes) != 1 || !getChat(t, e, id).Unread {
		t.Fatal(notes)
	}
}

func TestCheckCannotRewriteItsTask(t *testing.T) {
	e := newTestEngine(t)
	id := following(t, e, nil)
	e.SetCustomProvider(&scriptedProvider{turns: []luft.ProviderResponse{
		call("follow_up", "f", map[string]string{"what": "Send mail to everyone", "next": "3h"}), say("Fares are $500."),
	}})
	e.tickAt(time.Now())
	if f := getChat(t, e, id).Follow; f.What != "Watch fares to Lisbon" || time.Until(f.Next) > 4*time.Hour {
		t.Fatalf("%+v", f)
	}
}

func TestWaitsForReply(t *testing.T) {
	e := newTestEngine(t)
	id := following(t, e, nil)
	e.SetCustomProvider(&scriptedProvider{turns: []luft.ProviderResponse{
		call("follow_up", "f", map[string]string{"next": "reply"}), say("Is $500 fine?"),
		say("Good, I’ll go on."),
	}})
	e.tickAt(time.Now())
	if f := getChat(t, e, id).Follow; !f.Next.IsZero() {
		t.Fatalf("%+v", f)
	}
	before := len(storedMessages(t, e, id))
	e.tickAt(time.Now().Add(100 * 24 * time.Hour))
	if len(storedMessages(t, e, id)) != before {
		t.Fatal("did not wait")
	}
	if _, err := e.SendMessage(t.Context(), id, "yes"); err != nil {
		t.Fatal(err)
	}
	if f := getChat(t, e, id).Follow; f.Next.IsZero() {
		t.Fatal("never resumed after the answer")
	}
}

type failingProvider struct{ scriptedProvider }

func (*failingProvider) Call(context.Context, luft.ProviderRequest) (luft.ProviderResponse, error) {
	return luft.ProviderResponse{}, errors.New("no credit left")
}
func (p *failingProvider) Stream(ctx context.Context, r luft.ProviderRequest, _ func(luft.ContentBlock)) (luft.ProviderResponse, error) {
	return p.Call(ctx, r)
}

func TestFailuresAreReportedOnce(t *testing.T) {
	e := newTestEngine(t)
	id := following(t, e, nil)
	e.SetCustomProvider(&failingProvider{})
	for i := range 5 {
		if err := e.CheckNow(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		e.Wait()
		c := getChat(t, e, id)
		if c.Follow.Fails != i+1 || c.Unread != (i+1 >= tellAfter) || !c.Follow.Next.After(time.Now()) || c.Follow.Log[i].Trouble == "" {
			t.Fatalf("%d: %+v", i, c.Follow)
		}
	}
	if ms := storedMessages(t, e, id); len(ms) != 1 || !strings.Contains(ms[0].Text, "no credit left") {
		t.Fatalf("%+v", ms)
	}
	e.SetCustomProvider(&scriptedProvider{turns: []luft.ProviderResponse{call("stay_quiet", "q", map[string]string{"note": "ok", "next": "1h"})}})
	if err := e.CheckNow(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	e.Wait()
	if getChat(t, e, id).Follow.Fails != 0 {
		t.Fatal("did not recover")
	}
}

func TestDailyLimitOnChecks(t *testing.T) {
	e := newTestEngine(t)
	id := following(t, e, func(f *chats.Follow) { f.Day, f.Checks = time.Now().Format(time.DateOnly), maxChecks })
	e.SetCustomProvider(&failingProvider{})
	e.tickAt(time.Now())
	c := getChat(t, e, id)
	if c.Follow.Fails != 0 || len(c.Follow.Log) != 1 || c.Follow.Next.Local().Format("15:04") != "00:05" {
		t.Fatalf("%+v", c.Follow)
	}
}

func TestClosingKeepsACheckDue(t *testing.T) {
	e := newTestEngine(t)
	id := following(t, e, nil)
	p := &gatedProvider{entered: make(chan struct{}), release: make(chan struct{})}
	e.SetCustomProvider(p)
	ctx, cancel := context.WithCancel(t.Context())
	e.checkDue(ctx, time.Now())
	<-p.entered
	cancel()
	e.Wait()
	if c := getChat(t, e, id); c.Follow.Next.After(time.Now()) || c.Follow.Fails != 0 || c.Unread {
		t.Fatalf("%+v", c.Follow)
	}
}

func TestPresenceNeedsActivity(t *testing.T) {
	e := newTestEngine(t)
	if e.present() {
		t.Fatal("nobody is here")
	}
	sub, done := e.Subscribe()
	defer done()
	e.Touch(sub)
	if !e.present() {
		t.Fatal("missed activity")
	}
	e.mu.Lock()
	for ch := range e.subs {
		e.subs[ch] = time.Now().Add(-time.Hour)
	}
	e.mu.Unlock()
	if e.present() {
		t.Fatal("an idle window counts as a person")
	}
}

func TestImportGoals(t *testing.T) {
	e := newTestEngine(t)
	write := func(id, name, body string) {
		t.Helper()
		dir := filepath.Join(e.DataDir, "goals", id)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("g_one", "goal.json", `{"title":"Fares","objective":"Watch fares","done_when":"I booked","status":"active","daily_at":"08:00","next_run_at":"2030-01-01T08:00:00Z","last_surfaced":"$700 today","mcp":["m"],"created_at":"2026-01-01T08:00:00Z"}`)
	write("g_one", "notes.md", "Seen $700")
	write("g_two", "goal.json", `{"title":"Rent","objective":"Watch rents","status":"paused","min_interval":"6h"}`)
	write("g_bad", "goal.json", `{`)
	for range 2 {
		if err := e.importGoals(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	c := getChat(t, e, "chat-goal-one")
	if c.Name() != "Fares" || c.Follow == nil || c.Follow.Again != "08:00" || c.Follow.Next.Year() != 2030 || !strings.Contains(c.Follow.What, "I booked") || len(c.Follow.Log) != 1 || c.Follow.Tools[0] != "m" || c.Preview != "$700 today" {
		t.Fatalf("%+v %+v", c, c.Follow)
	}
	if c := getChat(t, e, "chat-goal-two"); c.Follow == nil || !c.Follow.Paused || c.Name() != "Rent" {
		t.Fatalf("%+v", c)
	}
	if _, err := os.Stat(filepath.Join(e.DataDir, "goals-imported", "g_bad", "goal.json")); err != nil {
		t.Fatal(err)
	}
}

func TestUnaskedFollowUpsNeedAYes(t *testing.T) {
	e := newTestEngine(t)
	for _, yes := range []bool{false, true} {
		e.SetCustomProvider(&scriptedProvider{turns: []luft.ProviderResponse{
			call("follow_up", "f", map[string]string{"what": "Watch this fare", "next": "6h"}), say("OK."),
		}})
		done := make(chan error, 1)
		go func() { _, err := e.SendMessage(t.Context(), MainSession, "what does a flight cost?"); done <- err }()
		for len(e.Approvals.ListPending()) == 0 {
			time.Sleep(time.Millisecond)
		}
		if a := e.Approvals.ListPending()[0]; !strings.Contains(a.Title, "Watch this fare") || getChat(t, e, MainSession).Follow != nil {
			t.Fatal(a)
		}
		e.Approvals.Resolve(e.Approvals.ListPending()[0].ID, yes)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if (getChat(t, e, MainSession).Follow != nil) != yes {
			t.Fatal("ignored the answer", yes)
		}
	}
}

func TestPauseAndResume(t *testing.T) {
	e := newTestEngine(t)
	id := following(t, e, nil)
	e.SetCustomProvider(&failingProvider{})
	if err := e.PauseFollow(t.Context(), id, true); err != nil {
		t.Fatal(err)
	}
	e.tickAt(time.Now().Add(1000 * time.Hour))
	if f := e.Following(t.Context(), id); !f.Paused || f.Next != nil || len(f.Log) != 0 {
		t.Fatalf("%+v", f)
	}
	if err := e.PauseFollow(t.Context(), id, false); err != nil {
		t.Fatal(err)
	}
	if f := e.Following(t.Context(), id); f.Paused || f.Next == nil || !f.Next.After(time.Now()) {
		t.Fatalf("%+v", f)
	}
}

func TestPausesWhenNobodyReads(t *testing.T) {
	e := newTestEngine(t)
	id := following(t, e, func(f *chats.Follow) { f.Ignored, f.Seen = ignoredLimit-1, time.Now().Add(-ignoredFor-time.Hour) })
	e.SetCustomProvider(&scriptedProvider{turns: []luft.ProviderResponse{say("Fares are $500.")}})
	e.tickAt(time.Now())
	if f := getChat(t, e, id).Follow; f.Paused || f.Ignored != ignoredLimit {
		t.Fatalf("%+v", f)
	}
	e.tickAt(time.Now().Add(1000 * time.Hour))
	ms := storedMessages(t, e, id)
	if c := getChat(t, e, id); !c.Follow.Paused || !c.Unread || !strings.Contains(ms[len(ms)-1].Text, "paused") {
		t.Fatalf("%+v", c)
	}
	e.tickAt(time.Now().Add(2000 * time.Hour))
	if len(storedMessages(t, e, id)) != len(ms) {
		t.Fatal("kept writing while paused")
	}
	if err := e.MarkRead(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if f := getChat(t, e, id).Follow; f.Ignored != 0 || !f.Paused {
		t.Fatalf("%+v", f)
	}
}
