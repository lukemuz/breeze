package agenda

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/localfile"
)

func TestCommitments(t *testing.T) {
	dir := t.TempDir()
	s := Store{Dir: dir}
	now := time.Date(2026, 3, 8, 10, 0, 0, 0, time.UTC)
	write := func(p, b string) {
		t.Helper()
		if err := os.WriteFile(p, []byte(b), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a := account{ID: "one", Maildir: filepath.Join(dir, "mail"), Drafts: true, Calendar: filepath.Join(dir, "calendar.ics"), Address: "me@example.org"}
	for _, folder := range []string{"cur", "new", ".Drafts/cur", ".Drafts/new", ".Drafts/tmp"} {
		if err := os.MkdirAll(filepath.Join(a.Maildir, folder), 0700); err != nil {
			t.Fatal(err)
		}
	}
	update := func(body string) {
		write(a.Calendar, "BEGIN:VCALENDAR\nBEGIN:VEVENT\nUID:one\nSUMMARY:Planning\nDTSTART;TZID=America/New_York:20260301T090000\nDTEND;TZID=America/New_York:20260301T100000\nRRULE:FREQ=WEEKLY;COUNT=4;BYDAY=SU\nEND:VEVENT\n"+body+"\nEND:VCALENDAR\n")
	}
	update("")
	file := func(name, mid, parent, from string) {
		write(filepath.Join(a.Maildir, "new", name), fmt.Sprintf("From: %s\r\nSubject: Please send estimate\r\nDate: %s\r\nMessage-ID: <%s@example.org>\r\nIn-Reply-To: %s\r\n\r\nprivate body", from, now.Add(time.Hour).Format(time.RFC1123Z), mid, parent))
	}
	file("first", "source", "", "seller@example.org")
	second := account{ID: "two", Maildir: filepath.Join(dir, "missing"), Address: "other@example.org"}
	if err := localfile.Save(filepath.Join(dir, "accounts.json"), []account{a, second}); err != nil {
		t.Fatal(err)
	}
	get := func(selected string) View {
		t.Helper()
		v, err := s.Views(now, a.key(), selected)
		if err != nil || len(v) != 1 || v[0].Warning != "" {
			t.Fatalf("%+v %v", v, err)
		}
		return v[0]
	}
	if v := get(""); len(v.Messages) > 0 || v.Checked != nil {
		t.Fatal("read before grant")
	}
	apply := func(cmd Command) string {
		t.Helper()
		cmd.Key = a.key()
		id, err := s.Apply(cmd, now)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	apply(Command{Action: "grant", Grant: Grant{Mail: true, Calendar: true, Drafts: true}})
	v := get("")
	if len(v.Messages) != 1 || v.Messages[0].Text != "" || !v.Messages[0].Promise {
		t.Fatal(v.Messages)
	}
	if len(v.Meetings) != 1 || v.Meetings[0].Start.UTC().Hour() != 13 {
		t.Fatal(v.Meetings)
	}
	override := "BEGIN:VEVENT\nUID:one\nRECURRENCE-ID;TZID=America/New_York:20260308T090000\nSUMMARY:Planning\nDTSTART;TZID=America/New_York:20260308T110000\nEND:VEVENT"
	update(override)
	moved := get("")
	if len(moved.Meetings) != 1 || moved.Meetings[0].ID != v.Meetings[0].ID || moved.Meetings[0].Start.Hour() != 11 {
		t.Fatal(moved)
	}
	update(strings.Replace(override, "SUMMARY:Planning", "STATUS:CANCELLED", 1))
	if len(get("").Meetings) != 0 {
		t.Fatal("cancellation ignored")
	}
	id := v.Messages[0].ID
	if get(id).Messages[0].Text != "private body" {
		t.Fatal("missing selected message")
	}
	apply(Command{Action: "aside", Message: id})
	if !get("").Messages[0].SetAside {
		t.Fatal("missing local label")
	}
	apply(Command{Action: "restore", Message: id})
	if get("").Messages[0].SetAside {
		t.Fatal("failed to restore")
	}
	draft := Command{Key: a.key(), Action: "draft", Message: id, Body: "Can we meet Tuesday?"}
	if _, err := s.Apply(draft, now); err == nil {
		t.Fatal("unapproved write")
	}
	draft.Approved = true
	apply(Command{Action: "follow", Message: id, Due: "2026-03-10", Body: "Wait for estimate"})
	mid := apply(draft)
	// Simulate a lost response followed by reopening the mailbox.
	s = Store{Dir: dir}
	if mid != apply(draft) {
		t.Fatal("retry changed identity")
	}
	entries, _ := os.ReadDir(filepath.Join(a.Maildir, ".Drafts", "cur"))
	if len(entries) != 1 {
		t.Fatal("duplicate draft")
	}
	file("unrelated", "wrong", "<other@example.org>", "seller@example.org")
	file("different", "also", mid, "someoneelse@example.org")
	if get("").Follows[0].Reply != "" {
		t.Fatal("wrong reply closed follow-up")
	}
	file("reply", "answer", mid, "seller@example.org")
	if get("").Follows[0].Reply == "" {
		t.Fatal("matching reply ignored")
	}
	apply(Command{Action: "sync"})
	apply(Command{Action: "revoke"})
	if after := get(id); len(after.Messages) != 0 || len(after.Meetings) != 0 || after.Checked != nil {
		t.Fatal("read after revocation")
	}
	if _, err := s.Apply(draft, now); err == nil {
		t.Fatal("write after revocation")
	}
}
