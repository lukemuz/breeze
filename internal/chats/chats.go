// Package chats stores conversations in one SQLite database.
//
// Messages form a tree. Each one names the message before it, and a chat
// points at the last message of the version on screen. Editing or retrying
// adds a sibling, so nothing already said is overwritten.
package chats

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/breeze/internal/memory"
	"github.com/lukemuz/luft"
	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("conversation unavailable")

// Chat is one conversation without its messages.
type Chat struct {
	ID string
	// Title is a name the user chose. Name falls back to the first message.
	Title    string
	Updated  time.Time
	Archived time.Time
	// Head is the last message of the current version.
	Head string
	Options

	auto    string
	Preview string
}

// Options are a chat's settings and running state.
type Options struct {
	Folder string             `json:"folder,omitempty"`
	Model  config.ModelChoice `json:"model,omitzero"`
	Notes  []string           `json:"notes,omitempty"`
	// Condensed stands in for older messages when talking to a model.
	Condensed Condensed `json:"condensed,omitzero"`
	// Offered lists suggestions already made, so they are not repeated.
	Offered []string `json:"offered,omitempty"`
	// Allowed lists the connected tools that may act here without asking.
	Allowed []string `json:"allowed,omitempty"`
	// Auto lets models change this chat's folder without asking.
	Auto bool `json:"auto,omitempty"`
	// Unread is set when Breeze adds something while the user is away.
	Unread bool    `json:"unread,omitempty"`
	Follow *Follow `json:"follow,omitempty"`
	// Task is set when another chat started this one.
	Task *Task `json:"task,omitempty"`
}

// Task links a chat to the one that wants its result.
type Task struct {
	Parent string `json:"parent"`
	// Running is set until the result was reported.
	Running bool `json:"running,omitempty"`
	// Copy is the commit that a separate copy of the project started from.
	// It is empty while the task works in the project itself.
	Copy string `json:"copy,omitempty"`
	// Ended says what the user did with the copy.
	Ended string `json:"ended,omitempty"`
}

const (
	CopyBrought   = "brought"
	CopyDiscarded = "discarded"
)

// Follow is something Breeze keeps doing in a chat on its own.
type Follow struct {
	Target  string             `json:"target,omitempty"`
	Model   config.ModelChoice `json:"model,omitempty"`
	Folder  string             `json:"folder,omitempty"`
	Notes   []string           `json:"notes,omitempty"`
	Allowed []string           `json:"allowed,omitempty"`
	What    string             `json:"what"`
	Since   time.Time          `json:"since"`
	// Next is when to look again. Zero waits for the user.
	Next time.Time `json:"next,omitzero"`
	// Again is the last requested time, such as "tomorrow 08:00" or "6h". It
	// is used again when a check does not ask for another.
	Again string `json:"again,omitempty"`
	// Tools are the connected tools the user chose for this chat. Nil lets
	// Breeze choose, and an empty list means none.
	Tools []string `json:"tools"`
	Fails int      `json:"fails,omitempty"`
	// Paused keeps the task but does no work.
	Paused bool `json:"paused,omitempty"`
	// Ignored counts updates the user has not opened since Seen.
	Ignored int       `json:"ignored,omitempty"`
	Seen    time.Time `json:"seen,omitzero"`
	// Checks counts how often Breeze looked on Day.
	Day    string  `json:"day,omitempty"`
	Checks int     `json:"checks,omitempty"`
	Log    []Check `json:"log,omitempty"`
}

// Check is one time Breeze looked.
type Check struct {
	At      time.Time `json:"at"`
	Note    string    `json:"note,omitempty"`
	Trouble string    `json:"trouble,omitempty"`
	Told    bool      `json:"told,omitempty"`
}

// Condensed summarizes every message up to and including Through. It applies
// only while that message is part of the current version.
type Condensed struct {
	Through string `json:"through"`
	Text    string `json:"text"`
}

func (c Chat) Name() string {
	if c.Title != "" {
		return c.Title
	}
	return c.auto
}

// Message is one stored message and what Breeze recorded about it.
type Message struct {
	ID, Parent string
	At         time.Time // Zero when unknown.
	luft.Message
	Details
	// Text is what a person sees, without files or tool data.
	Text string
	// Waited lists the queued messages this one delivers.
	Waited []string
}

// NativeSession belongs to exactly one assistant answer. It is consumed
// before continuing, so an older branch cannot resume a newer conversation.
type NativeSession struct {
	ID    string
	Scope string
}

type Details struct {
	Native     *NativeSession      `json:"native,omitempty"`
	Sources    map[string]string   `json:"sources,omitempty"`
	RequestID  string              `json:"request_id,omitempty"`
	Model      *config.ModelChoice `json:"model,omitempty"`
	Suggestion *Suggestion         `json:"suggestion,omitempty"`
	Remembered []memory.Change     `json:"remembered,omitempty"`
	// Saved are the changes this reply made to notes and artifacts.
	Saved []Saved `json:"saved,omitempty"`
	// Surfaces links tool calls to the notes they opened.
	Surfaces map[string]string `json:"surfaces,omitempty"`
}

// Saved is one change Breeze made that can be undone.
type Saved struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`   // "note", "artifact" or "file"
	Action string `json:"action"` // "Created", "Added to" or "Changed"
	Target string `json:"target"`
	Title  string `json:"title"`
	// Surface is the part of an artifact that changed, "html" or "data".
	Surface string `json:"surface,omitempty"`
	// Before and After name the versions around the change. Before is empty
	// for something new.
	Before string `json:"before,omitempty"`
	After  string `json:"after"`
	// Old and New are the text that a note change replaced and added.
	Old    string `json:"old,omitempty"`
	New    string `json:"new,omitempty"`
	Undone bool   `json:"undone,omitempty"`
}

// Suggestion is an optional save offered under a reply.
type Suggestion struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Title    string `json:"title,omitempty"`
	Project  string `json:"project,omitempty"`
	NoteID   string `json:"note_id,omitempty"`
	Replaces string `json:"replaces,omitempty"`
	Revision string `json:"revision,omitempty"`
	Text     string `json:"text"`
}

// Describe returns a message's visible text and a short name for a chat that
// starts with it.
type Describe func(luft.Message) (text, name string)

type Store struct {
	db       *sql.DB
	describe Describe
}

const schema = `
CREATE TABLE IF NOT EXISTS deliveries (id TEXT PRIMARY KEY, session TEXT NOT NULL, status TEXT NOT NULL) STRICT;
UPDATE deliveries SET status='interrupted' WHERE status='accepted';
CREATE TABLE IF NOT EXISTS chats (
	id TEXT PRIMARY KEY,
	title TEXT NOT NULL DEFAULT '',
	auto_title TEXT NOT NULL DEFAULT '',
	preview TEXT NOT NULL DEFAULT '',
	updated TEXT NOT NULL DEFAULT '',
	archived TEXT NOT NULL DEFAULT '',
	head TEXT NOT NULL DEFAULT '',
	options TEXT NOT NULL DEFAULT '{}'
) STRICT;
CREATE TABLE IF NOT EXISTS messages (
	seq INTEGER PRIMARY KEY,
	id TEXT NOT NULL UNIQUE,
	chat TEXT NOT NULL REFERENCES chats(id) ON UPDATE CASCADE ON DELETE CASCADE,
	parent TEXT NOT NULL,
	at TEXT NOT NULL,
	role TEXT NOT NULL,
	content TEXT NOT NULL,
	details TEXT NOT NULL,
	text TEXT NOT NULL,
	name TEXT NOT NULL
) STRICT;
CREATE TABLE IF NOT EXISTS queue (
	seq INTEGER PRIMARY KEY,
	id TEXT NOT NULL UNIQUE,
	chat TEXT NOT NULL REFERENCES chats(id) ON UPDATE CASCADE ON DELETE CASCADE,
	at TEXT NOT NULL,
	content TEXT NOT NULL
) STRICT;
CREATE INDEX IF NOT EXISTS messages_parent ON messages(chat, parent, seq);
CREATE TABLE IF NOT EXISTS display_content (
    message TEXT PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
    content TEXT NOT NULL
) STRICT;
CREATE TABLE IF NOT EXISTS thumbnails (
    message TEXT NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
    block INTEGER NOT NULL,
    data BLOB NOT NULL,
    PRIMARY KEY(message, block)
) STRICT;
`

// Open opens or creates the database at path.
func Open(path string, describe Describe) (*Store, error) {
	// SQLite gives its side files the same permissions as the database.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	f.Close()
	db, err := sql.Open("sqlite", path+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	// One connection keeps writes in order.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("open chats: %w", err)
	}
	return &Store{db, describe}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// NewID returns an ID for a message.
func NewID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func NewChatID() string { return "chat-" + strings.ToLower(rand.Text()) }

// Times are stored at a fixed width so they sort as text.
const clock = "2006-01-02T15:04:05.000000000Z"

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(clock)
}

func readTime(s string) time.Time {
	t, _ := time.Parse(clock, s)
	return t
}

type queryer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

const chatColumns = "id, title, auto_title, preview, updated, archived, head, options"

func scanChat(row interface{ Scan(...any) error }) (Chat, error) {
	var c Chat
	var updated, archived, options string
	err := row.Scan(&c.ID, &c.Title, &c.auto, &c.Preview, &updated, &archived, &c.Head, &options)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	if err != nil {
		return c, err
	}
	c.Updated, c.Archived = readTime(updated), readTime(archived)
	return c, json.Unmarshal([]byte(options), &c.Options)
}

func getChat(ctx context.Context, q queryer, id string) (Chat, error) {
	return scanChat(q.QueryRowContext(ctx, "SELECT "+chatColumns+" FROM chats WHERE id = ?", id))
}

func (s *Store) Get(ctx context.Context, id string) (Chat, error) { return getChat(ctx, s.db, id) }

// List returns active or archived chats, newest first.
func (s *Store) List(ctx context.Context, archived bool) ([]Chat, error) {
	where, order := "archived = ''", "updated"
	if archived {
		where, order = "archived != ''", "archived"
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+chatColumns+" FROM chats WHERE "+where+" ORDER BY "+order+" DESC, id DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Chat
	for rows.Next() {
		c, err := scanChat(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Create adds an empty chat.
func (s *Store) Create(ctx context.Context, c Chat) error {
	return create(ctx, s.db, c)
}

func create(ctx context.Context, q queryer, c Chat) error {
	options, err := json.Marshal(c.Options)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, "INSERT INTO chats (id, title, updated, archived, options) VALUES (?, ?, ?, ?, ?)",
		c.ID, c.Title, stamp(c.Updated), stamp(c.Archived), string(options))
	return err
}

// Update changes a chat's title, archive date and options.
func (s *Store) Update(ctx context.Context, id string, change func(*Chat) error) error {
	return s.tx(ctx, func(q queryer) error {
		c, err := getChat(ctx, q, id)
		if err != nil {
			return err
		}
		if err := change(&c); err != nil {
			return err
		}
		options, err := json.Marshal(c.Options)
		if err != nil {
			return err
		}
		_, err = q.ExecContext(ctx, "UPDATE chats SET title = ?, archived = ?, options = ? WHERE id = ?", c.Title, stamp(c.Archived), string(options), id)
		return err
	})
}

// Delete removes every branch, including display content and thumbnails via
// foreign keys. Content-free delivery IDs stay sealed against late retries.
func (s *Store) Delete(ctx context.Context, id string, replace bool) error {
	return s.tx(ctx, func(q queryer) error {
		result, err := q.ExecContext(ctx, "DELETE FROM chats WHERE id = ?", id)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return ErrNotFound
		}
		if replace {
			return create(ctx, q, Chat{ID: id})
		}
		return nil
	})
}

// Rekey gives a chat a new ID.
func (s *Store) Rekey(ctx context.Context, from, to string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE chats SET id = ? WHERE id = ?", to, from)
	return err
}

func (s *Store) tx(ctx context.Context, fn func(queryer) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// upFrom lists a message and everything before it, newest first.
const upFrom = `WITH RECURSIVE up(id, parent, depth) AS (
	SELECT id, parent, 0 FROM messages WHERE id = ?
	UNION ALL
	SELECT m.id, m.parent, up.depth + 1 FROM up JOIN messages m ON m.id = up.parent
) `

// Messages returns the conversation that ends at head, oldest first.
func (s *Store) Messages(ctx context.Context, head string) ([]Message, error) {
	return s.messages(ctx, head, false)
}

// DisplayMessages skips image payloads without changing the original content
// used for model calls, edits and retries.
func (s *Store) DisplayMessages(ctx context.Context, head string) ([]Message, error) {
	return s.messages(ctx, head, true)
}

func (s *Store) messages(ctx context.Context, head string, display bool) ([]Message, error) {
	if head == "" {
		return nil, nil
	}
	content := "m.content"
	if display {
		content = "coalesce((SELECT content FROM display_content WHERE message = m.id), m.content)"
	}
	rows, err := s.db.QueryContext(ctx, upFrom+"SELECT m.id, m.parent, m.at, m.role, "+content+", m.details, m.text FROM up JOIN messages m ON m.id = up.id ORDER BY up.depth DESC", head)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Message
	var cache []int
	for rows.Next() {
		var m Message
		var at, role, content, details string
		if err := rows.Scan(&m.ID, &m.Parent, &at, &role, &content, &details, &m.Text); err != nil {
			return nil, err
		}
		m.At, m.Role = readTime(at), role
		if err := errors.Join(json.Unmarshal([]byte(content), &m.Content), json.Unmarshal([]byte(details), &m.Details)); err != nil {
			return nil, err
		}
		if display {
			if blocks := displayBlocks(m.Content); blocks != nil {
				m.Content = blocks
				cache = append(cache, len(out))
			}
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Backfill chats from previous releases on first view. Finish
	// reading before writing since this store has just one connection.
	for _, i := range cache {
		cacheDisplay(ctx, s.db, out[i].ID, out[i].Content)
	}
	return out, nil
}

// Versions maps each parent in a chat with more than one child to those
// children, oldest first.
func (s *Store) Versions(ctx context.Context, chat string) (map[string][]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT parent, id FROM messages m WHERE chat = ?1
		AND EXISTS (SELECT 1 FROM messages o WHERE o.chat = ?1 AND o.parent = m.parent AND o.id != m.id) ORDER BY seq`, chat)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var parent, id string
		if err := rows.Scan(&parent, &id); err != nil {
			return nil, err
		}
		out[parent] = append(out[parent], id)
	}
	return out, rows.Err()
}

// Append adds msgs one after another below parent and shows that version.
//
// from is the chat's head when the caller last read it. Anything added since,
// such as a task's report, is moved after the new messages.
func (s *Store) Append(ctx context.Context, chat, parent, from string, msgs ...Message) ([]Message, error) {
	if len(msgs) == 0 {
		return nil, nil
	}
	msgs = slices.Clone(msgs)
	err := s.tx(ctx, func(q queryer) error {
		c, err := getChat(ctx, q, chat)
		if err != nil {
			return err
		}
		now := time.Now()
		for i := range msgs {
			m := &msgs[i]
			if m.ID == "" {
				m.ID = NewID()
			}
			if m.At.IsZero() {
				m.At = now
			}
			if m.RequestID != "" {
				res, err := q.ExecContext(ctx, "INSERT OR IGNORE INTO deliveries VALUES (?,?,'accepted')", m.RequestID, chat)
				if err != nil {
					return err
				}
				if n, err := res.RowsAffected(); err != nil || n != 1 {
					return ErrDelivery
				}
			}
			for _, id := range m.Waited {
				if err := takeQueued(ctx, q, chat, id); err != nil {
					return err
				}
			}
			m.Parent, parent = parent, m.ID
			if err := s.insert(ctx, q, chat, m); err != nil {
				return err
			}
		}
		head := msgs[len(msgs)-1].ID
		if c.Head != from {
			var later string
			err := q.QueryRowContext(ctx, upFrom+"SELECT id FROM up WHERE parent = ?", c.Head, from).Scan(&later)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if later != "" {
				if _, err := q.ExecContext(ctx, "UPDATE messages SET parent = ? WHERE id = ?", head, later); err != nil {
					return err
				}
				head = c.Head
			}
		}
		return show(ctx, q, chat, head, now)
	})
	return msgs, err
}

func (s *Store) insert(ctx context.Context, q queryer, chat string, m *Message) error {
	content, err := json.Marshal(m.Content)
	if err != nil {
		return err
	}
	details, err := json.Marshal(m.Details)
	if err != nil {
		return err
	}
	var name string
	m.Text, name = s.describe(m.Message)
	_, err = q.ExecContext(ctx, "INSERT INTO messages (id, chat, parent, at, role, content, details, text, name) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
		m.ID, chat, m.Parent, stamp(m.At), m.Role, string(content), string(details), m.Text, name)
	if err == nil {
		if blocks := displayBlocks(m.Content); blocks != nil {
			cacheDisplay(ctx, q, m.ID, blocks)
		}
	}
	return err
}

// show makes the version ending at head current and refreshes what the chat
// list displays. A zero time leaves the chat's place in the list.
func show(ctx context.Context, q queryer, chat, head string, at time.Time) error {
	_, err := q.ExecContext(ctx, upFrom+`UPDATE chats SET head = ?2,
		updated = CASE ?4 WHEN '' THEN updated ELSE ?4 END,
		auto_title = coalesce((SELECT m.name FROM up JOIN messages m ON m.id = up.id WHERE m.role = 'user' AND m.name != '' ORDER BY up.depth DESC LIMIT 1), ''),
		preview = coalesce((SELECT substr(m.text, 1, 400) FROM up JOIN messages m ON m.id = up.id WHERE m.text != '' ORDER BY up.depth LIMIT 1), '')
		WHERE id = ?3`, head, head, chat, stamp(at))
	return err
}

// ShowVersion switches a chat to the newest conversation that includes id.
func (s *Store) ShowVersion(ctx context.Context, chat, id string) error {
	return s.tx(ctx, func(q queryer) error {
		head, err := newest(ctx, q, chat, id)
		if err != nil {
			return err
		}
		return show(ctx, q, chat, head, time.Time{})
	})
}

func newest(ctx context.Context, q queryer, chat, id string) (string, error) {
	var n int
	if err := q.QueryRowContext(ctx, "SELECT count(*) FROM messages WHERE id = ? AND chat = ?", id, chat).Scan(&n); err != nil {
		return "", err
	}
	if n == 0 {
		return "", ErrNotFound
	}
	for {
		var next string
		err := q.QueryRowContext(ctx, "SELECT id FROM messages WHERE chat = ? AND parent = ? ORDER BY seq DESC LIMIT 1", chat, id).Scan(&next)
		if errors.Is(err, sql.ErrNoRows) {
			return id, nil
		}
		if err != nil {
			return "", err
		}
		id = next
	}
}

// Around returns the chat and conversation containing a message. The version
// on screen wins when the message is part of it.
func (s *Store) Around(ctx context.Context, id string) (Chat, []Message, error) {
	var chat string
	err := s.db.QueryRowContext(ctx, "SELECT chat FROM messages WHERE id = ?", id).Scan(&chat)
	if errors.Is(err, sql.ErrNoRows) {
		return Chat{}, nil, ErrNotFound
	}
	if err != nil {
		return Chat{}, nil, err
	}
	c, err := s.Get(ctx, chat)
	if err != nil {
		return c, nil, err
	}
	msgs, err := s.Messages(ctx, c.Head)
	if err != nil || slices.ContainsFunc(msgs, func(m Message) bool { return m.ID == id }) {
		return c, msgs, err
	}
	head, err := newest(ctx, s.db, chat, id)
	if err != nil {
		return c, nil, err
	}
	msgs, err = s.Messages(ctx, head)
	return c, msgs, err
}

// SetDetails replaces what Breeze recorded about a message.
func (s *Store) SetDetails(ctx context.Context, id string, d Details) error {
	details, err := json.Marshal(d)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "UPDATE messages SET details = ? WHERE id = ?", string(details), id)
	return err
}

// Line is the visible text of one message.
type Line struct {
	ID, Role, Text string
	At             time.Time
}

// Transcripts calls visit with the visible text of each chat's current
// version, active chats first. It stops when visit returns false.
func (s *Store) Transcripts(ctx context.Context, visit func(Chat, []Line) bool) error {
	active, err := s.List(ctx, false)
	if err != nil {
		return err
	}
	archived, err := s.List(ctx, true)
	if err != nil {
		return err
	}
	for _, c := range append(active, archived...) {
		if c.Head == "" {
			continue
		}
		lines, err := s.lines(ctx, c.Head)
		if err != nil {
			return err
		}
		if len(lines) > 0 && !visit(c, lines) {
			return nil
		}
	}
	return nil
}

func (s *Store) lines(ctx context.Context, head string) ([]Line, error) {
	rows, err := s.db.QueryContext(ctx, upFrom+"SELECT m.id, m.role, m.text, m.at FROM up JOIN messages m ON m.id = up.id WHERE m.text != '' ORDER BY up.depth DESC", head)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Line
	for rows.Next() {
		var l Line
		var at string
		if err := rows.Scan(&l.ID, &l.Role, &l.Text, &at); err != nil {
			return nil, err
		}
		l.At = readTime(at)
		out = append(out, l)
	}
	return out, rows.Err()
}

// Imported is a chat from the old one-file-per-chat format. Messages name
// their own parents, and Head ends the version to show.
type Imported struct {
	Chat
	Messages []Message
}

// Import adds chats in one step. The database remembers that it is done, so a
// second call does nothing.
func (s *Store) Import(ctx context.Context, all []Imported) error {
	return s.tx(ctx, func(q queryer) error {
		done, err := imported(ctx, q)
		if err != nil || done {
			return err
		}
		for _, c := range all {
			if err := create(ctx, q, c.Chat); err != nil {
				return err
			}
			for i := range c.Messages {
				if err := s.insert(ctx, q, c.ID, &c.Messages[i]); err != nil {
					return err
				}
			}
			if err := show(ctx, q, c.ID, c.Head, time.Time{}); err != nil {
				return err
			}
		}
		_, err = q.ExecContext(ctx, "PRAGMA user_version = 1")
		return err
	})
}

func (s *Store) Imported(ctx context.Context) (bool, error) { return imported(ctx, s.db) }

func imported(ctx context.Context, q queryer) (bool, error) {
	var v int
	err := q.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v)
	return v > 0, err
}
