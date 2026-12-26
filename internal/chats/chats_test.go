package chats

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lukemuz/luft"
)

func open(t *testing.T) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "chats.db")
	s, err := Open(path, func(m luft.Message) (string, string) {
		if m.Role == luft.RoleUser {
			return luft.TextContent(m), luft.TextContent(m)
		}
		return luft.TextContent(m), ""
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	for _, f := range []string{path, path + "-wal"} {
		if info, err := os.Stat(f); err != nil || info.Mode().Perm() != 0o600 {
			t.Fatal("others can read", f, err)
		}
	}
	if err := s.Create(t.Context(), Chat{ID: "a"}); err != nil {
		t.Fatal(err)
	}
	return s
}

func said(role, text string) Message {
	return Message{Message: luft.Message{Role: role, Content: []luft.ContentBlock{{Type: luft.TypeText, Text: text}}}}
}

func (s *Store) head(t *testing.T) string {
	t.Helper()
	c, err := s.Get(t.Context(), "a")
	if err != nil {
		t.Fatal(err)
	}
	return c.Head
}

func (s *Store) add(t *testing.T, parent, from string, msgs ...Message) []Message {
	t.Helper()
	out, err := s.Append(t.Context(), "a", parent, from, msgs...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (s *Store) expect(t *testing.T, want ...string) {
	t.Helper()
	msgs, err := s.Messages(t.Context(), s.head(t))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range msgs {
		got = append(got, m.Text)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestVersions(t *testing.T) {
	s, ctx := open(t), t.Context()
	one := s.add(t, "", "", said("user", "q"), said("assistant", "a1"))
	two := s.add(t, one[0].ID, s.head(t), said("assistant", "a2"))
	s.expect(t, "q", "a2")
	s.add(t, two[0].ID, s.head(t), said("user", "more"))
	edited := s.add(t, "", s.head(t), said("user", "q, better"))
	s.expect(t, "q, better")
	if c, _ := s.Get(ctx, "a"); c.Name() != "q, better" || c.Preview != "q, better" || c.Updated.IsZero() {
		t.Fatalf("%+v", c)
	}
	v, err := s.Versions(ctx, "a")
	if err != nil || len(v) != 2 || !slices.Equal(v[""], []string{one[0].ID, edited[0].ID}) || !slices.Equal(v[one[0].ID], []string{one[1].ID, two[0].ID}) {
		t.Fatal(v, err)
	}
	// A version opens at its newest message.
	if err := s.ShowVersion(ctx, "a", one[0].ID); err != nil {
		t.Fatal(err)
	}
	s.expect(t, "q", "a2", "more")
	if err := s.ShowVersion(ctx, "b", one[0].ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("message from another chat", err)
	}
	// A link into a hidden version opens that version.
	if _, msgs, err := s.Around(ctx, one[1].ID); err != nil || len(msgs) != 2 || msgs[1].Text != "a1" {
		t.Fatal(msgs, err)
	}
}

func TestReportsDuringATurnFollowTheReply(t *testing.T) {
	s := open(t)
	q := s.add(t, "", "", said("user", "q"))
	at := s.head(t)
	s.add(t, at, at, said("assistant", "report 1"))
	s.add(t, s.head(t), s.head(t), said("assistant", "report 2"))
	s.add(t, q[0].ID, at, said("assistant", "answer"))
	s.expect(t, "q", "answer", "report 1", "report 2")

	// The same during a retry, which replaces the answer.
	s = open(t)
	q = s.add(t, "", "", said("user", "q"), said("assistant", "old"))
	at = s.head(t)
	s.add(t, at, at, said("assistant", "report"))
	s.add(t, q[0].ID, at, said("assistant", "new"))
	s.expect(t, "q", "new", "report")
}

func TestRekeyKeepsMessages(t *testing.T) {
	s, ctx := open(t), t.Context()
	s.add(t, "", "", said("user", "q"))
	if err := s.Rekey(ctx, "a", "b"); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, "b", func(c *Chat) error { c.Archived = time.Now(); return nil }); err != nil {
		t.Fatal(err)
	}
	list, err := s.List(ctx, true)
	if err != nil || len(list) != 1 || list[0].ID != "b" || list[0].Preview != "q" {
		t.Fatal(list, err)
	}
	if msgs, err := s.Messages(ctx, list[0].Head); err != nil || len(msgs) != 1 || s.ShowVersion(ctx, "b", msgs[0].ID) != nil {
		t.Fatal(msgs, err)
	}
}

func TestInterruptedDeliveryStaysRecorded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chat.db")
	describe := func(m luft.Message) (string, string) { return luft.TextContent(m), "" }
	ctx := t.Context()
	s, err := Open(path, describe)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Create(ctx, Chat{ID: "main"}); err != nil {
		t.Fatal(err)
	}
	m := said("user", "one action")
	m.RequestID = "stable-message-id"
	if _, err = s.Append(ctx, "main", "", "", m); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path, describe)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if status, err := s.Delivery(ctx, m.RequestID, "main", true); err != nil || status != "interrupted" {
		t.Fatal(status, err)
	}
	if _, err = s.Append(ctx, "main", "", "", m); !errors.Is(err, ErrDelivery) {
		t.Fatal("replayed interrupted request", err)
	}
}

func TestDisplayMessagesPreserveOriginals(t *testing.T) {
	s := open(t)
	m := said(luft.RoleUser, "Look")
	source := "data:image/png;base64,AQID"
	m.Content = append(m.Content, luft.ContentBlock{Type: luft.TypeImage, MediaType: "image/png", Source: source})
	id := s.add(t, "", "", m)[0].ID
	ctx := t.Context()
	// Simulate a pre-upgrade database. The first view should backfill it.
	result, err := s.db.Exec("DELETE FROM display_content WHERE message = ?", id)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := result.RowsAffected(); n != 1 {
		t.Fatal("new image missing display content")
	}
	for range 2 {
		path, err := s.DisplayMessages(ctx, id)
		if err != nil || len(path) != 1 || path[0].Content[1].Source != "" || path[0].Content[1].MediaType != "image/png" {
			t.Fatal(path, err)
		}
	}
	var content string
	if err := s.db.QueryRow("SELECT content FROM display_content WHERE message = ?", id).Scan(&content); err != nil || strings.Contains(content, "base64") {
		t.Fatal(content, err)
	}
	path, err := s.Messages(ctx, id)
	if err != nil || path[0].Content[1].Source != source {
		t.Fatal("model lost image", err)
	}
	s.CacheThumbnail(ctx, id, 1, []byte("preview"))
	if _, err := s.db.Exec("DELETE FROM chats WHERE id='a'"); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRow("SELECT (SELECT count(*) FROM display_content) + (SELECT count(*) FROM thumbnails)").Scan(&n); err != nil || n != 0 {
		t.Fatal("orphaned image data", n, err)
	}
}

func TestDeleteAllBranches(t *testing.T) {
	s, ctx := open(t), t.Context()
	msgs := s.add(t, "", "", said("user", "first"), said("assistant", "a"))
	s.add(t, "", s.head(t), said("user", "edit"))
	if _, err := s.db.Exec("INSERT INTO thumbnails VALUES (?,0,x'01')", msgs[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, "a", false); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"chats", "messages", "display_content", "thumbnails"} {
		var n int
		if err := s.db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil || n != 0 {
			t.Fatal(table, n, err)
		}
	}
}
