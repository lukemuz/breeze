package connectors

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/lukemuz/breeze/internal/keystore"
	"github.com/lukemuz/breeze/internal/localfile"
	"github.com/lukemuz/breeze/internal/netguard"
)

// Only the reviewed names below can enter an agent toolset. Permissions
// come from Breeze, never from a remote tool's name prefix or annotations.
type provider struct {
	id, name, description, endpoint, oauth string
	reads                                  []string
}

var directory = []provider{
	{"gmail", "Gmail", "Find messages and read threads", "https://gmailmcp.googleapis.com/mcp/v1self", "google", []string{"search_threads", "get_thread", "get_message", "get_draft"}},
	{"calendar", "Google Calendar", "Check meetings and changes to your schedule", "https://calendarmcp.googleapis.com/mcp/v1self", "google", []string{"list_calendars", "list_events", "get_event"}},
	{"github", "GitHub", "Read issues, pull requests and releases", "https://api.githubcopilot.com/mcp/", "github", []string{"get_me", "list_issues", "issue_read", "search_issues", "list_pull_requests", "pull_request_read", "search_pull_requests", "get_latest_release", "list_releases", "search_repositories"}},
	{"exa", "Web search", "Adds Exa search as a tool. Chats already search without it.", "https://mcp.exa.ai/mcp?tools=web_search_exa", "", []string{"web_search_exa"}},
}

func lookup(id string) (provider, bool) {
	for _, p := range directory {
		if p.id == id {
			return p, true
		}
	}
	return provider{}, false
}

type account struct {
	Generation  string       `json:"generation"`
	Label       string       `json:"label"`
	Drafts      bool         `json:"drafts,omitempty"`
	Definitions []definition `json:"tools"`
	Secret      []byte       `json:"sealed,omitempty"`
}
type database struct {
	Vault    string             `json:"vault,omitempty"`
	Accounts map[string]account `json:"accounts"`
}

// Connection is the public projection. Never expose OAuth state, credentials,
// authorization codes or application secrets in a snapshot or event.
type Connection struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	OAuth       string `json:"oauth,omitempty"`
	Configured  bool   `json:"configured,omitempty"`
	Account     string `json:"account,omitempty"`
	Revision    string `json:"revision"`
	Drafts      bool   `json:"drafts,omitempty"`
	Pending     bool   `json:"pending,omitempty"`
	Problem     string `json:"problem,omitempty"`
}

type Manager struct {
	snapshot *snapshotCache
	dir      string
	client   *http.Client
	key      keySource
	mu       sync.Mutex
	auth     sync.Mutex
	pending  map[string]*login
	problems map[string]string
	active   map[string]map[string]context.CancelFunc
}

func NewManager(dir string) *Manager {
	return NewManagerWithTransport(dir, netguard.PublicOnlyTransport())
}

// NewManagerWithTransport allows deterministic provider fixtures without network traffic.
func NewManagerWithTransport(dir string, transport http.RoundTripper) *Manager {
	return &Manager{dir: dir, key: keystore.Key, client: &http.Client{Transport: transport, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		pending: map[string]*login{}, problems: map[string]string{}, active: map[string]map[string]context.CancelFunc{}}
}
func (m *Manager) read() (database, error) {
	db := database{Accounts: map[string]account{}}
	err := localfile.Read(filepath.Join(m.dir, "connections.json"), &db)
	if errors.Is(err, os.ErrNotExist) {
		return db, nil
	}
	if err != nil || db.Accounts == nil {
		return database{}, errors.New("cannot read connections.json")
	}
	return db, nil
}
func (m *Manager) write(db database) error {
	if err := localfile.Save(filepath.Join(m.dir, "connections.json"), db); err != nil {
		return errors.New("could not save connections")
	}
	m.snapshot = nil
	return nil
}

func (m *Manager) Directory() ([]Connection, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	db, err := m.read()
	if err != nil {
		return nil, err
	}
	return m.liveDirectory(m.directory(db)), nil
}

func (m *Manager) directory(db database) []Connection {
	out := []Connection{}
	for _, p := range directory {
		a := db.Accounts[p.id]
		out = append(out, Connection{ID: p.id, Name: p.name, Description: p.description, OAuth: p.oauth, Configured: m.app(p).ID != "", Account: a.Label, Revision: a.Generation, Drafts: a.Drafts})
	}
	return out
}

func (m *Manager) liveDirectory(base []Connection) []Connection {
	out := slices.Clone(base)
	for i, c := range out {
		job := m.pending[c.ID]
		if job != nil && time.Now().After(job.until) {
			delete(m.pending, c.ID)
			m.problems[c.ID] = "Sign-in expired. Try connecting again."
			job = nil
		}
		out[i].Pending = job != nil
		out[i].Problem = m.problems[c.ID]
	}
	return out
}

func (p provider) filter(defs []definition, drafts bool) []definition {
	var out []definition
	for _, d := range defs {
		if slices.Contains(p.reads, d.Name) || (p.id == "gmail" && drafts && d.Name == "create_draft") {
			out = append(out, d)
		}
	}
	return out
}
func (p provider) tool(a account, d definition, m *Manager) Tool {
	// JSON object field order can vary between discovery and execution.
	// Preserve every schema value and array order when binding the grant.
	dec := json.NewDecoder(bytes.NewReader(d.Schema))
	dec.UseNumber()
	var schema map[string]any
	if dec.Decode(&schema) == nil {
		d.Schema, _ = json.Marshal(schema)
	}
	c := Connector{Info: Info{ID: "@" + p.id, Description: p.endpoint}, ReadOnly: p.reads}
	t := bind(c, a.Generation, d)
	t.remote = m
	t.Account = a.Label
	return t
}

func (m *Manager) Catalog() ([]Server, error) {
	servers, err := Catalog(m.dir)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	db, err := m.read()
	if err != nil {
		return nil, err
	}
	return m.withRemote(servers, db), nil
}

func (m *Manager) withRemote(servers []Server, db database) []Server {
	for _, p := range directory {
		a, ok := db.Accounts[p.id]
		if !ok || a.Generation == "" {
			continue
		}
		s := Server{ID: "@" + p.id, Remote: true, Revision: a.Generation, Description: p.name, Tools: []Tool{}}
		for _, d := range p.filter(a.Definitions, a.Drafts) {
			s.Tools = append(s.Tools, p.tool(a, d, m))
		}
		servers = append(servers, s)
	}
	return servers
}
func (m *Manager) Resolve(ids []string) ([]Tool, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	servers, err := m.Catalog()
	if err != nil {
		return nil, err
	}
	return selectTools(servers, ids)
}

// Default chat access is limited to explicitly connected services. Per-turn
// selections, linked note conversations and chats that keep going have their own lists.
func (m *Manager) ChatTools(ids []string, automatic bool) ([]Tool, error) {
	if !automatic || ids != nil {
		return m.Resolve(ids)
	}
	servers, err := m.Catalog()
	if err != nil {
		return nil, err
	}
	for _, s := range servers {
		if s.Remote {
			for _, t := range s.Tools {
				ids = append(ids, t.ID)
			}
		}
	}
	return selectTools(servers, ids)
}

func (m *Manager) disconnect(id, revision string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	db, err := m.read()
	if err != nil {
		return err
	}
	if db.Accounts[id].Generation != revision {
		return errChanged
	}
	delete(db.Accounts, id)
	if err = m.write(db); err != nil {
		return err
	}
	delete(m.pending, id)
	delete(m.problems, id)
	for _, cancel := range m.active[id] {
		cancel()
	}
	return nil
}

var errChanged = errors.New("connection changed. Review access in Settings")

func (m *Manager) beginCall(parent context.Context, id string, t Tool) (context.Context, func(), account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	db, err := m.read()
	if err != nil {
		return nil, nil, account{}, err
	}
	a := db.Accounts[id]
	p, ok := lookup(id)
	if !ok || a.Generation == "" || !slices.ContainsFunc(p.filter(a.Definitions, a.Drafts), func(d definition) bool { return p.tool(a, d, m).ID == t.ID }) {
		return nil, nil, account{}, errChanged
	}
	ctx, cancel := context.WithTimeout(parent, 50*time.Second)
	key := rand.Text()
	if m.active[id] == nil {
		m.active[id] = map[string]context.CancelFunc{}
	}
	m.active[id][key] = cancel
	return ctx, func() { cancel(); m.mu.Lock(); delete(m.active[id], key); m.mu.Unlock() }, a, nil
}

func (m *Manager) call(parent context.Context, t Tool, input string) (string, error) {
	args, err := Arguments(input)
	if err != nil {
		return "", err
	}
	id := strings.TrimPrefix(t.Server, "@")
	ctx, release, a, err := m.beginCall(parent, id, t)
	if err != nil {
		return "", err
	}
	defer release()
	p, _ := lookup(id)
	token, err := m.token(ctx, p, a.Generation)
	if err != nil {
		return "", err
	}
	var result string
	err = m.exchange(ctx, p, token, func(rpc request) error {
		defs, err := listTools(rpc)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(p.filter(defs, a.Drafts), func(d definition) bool { return p.tool(a, d, m).ID == t.ID }) {
			return errors.New("tool definition changed. Reconnect " + p.name + " and review access")
		}
		if _, err := m.Resolve([]string{t.ID}); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		data, err := rpc(100, "tools/call", map[string]any{"name": t.Name, "arguments": json.RawMessage(args)})
		if err != nil {
			return err
		}
		if p.id == "gmail" && t.Name == "create_draft" {
			result, err = draftReceipt(data)
			return err
		}
		result, err = resultText(data)
		if err != nil {
			return errors.New(p.name + " could not complete " + t.Name + ". Review the request or account permissions")
		}
		return nil
	})
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		if errors.Is(err, errSignIn) {
			m.problem(id, a.Generation, err)
		}
		return "", err
	}
	return result, nil
}

func (m *Manager) problem(id, revision string, cause error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if db, err := m.read(); err == nil && db.Accounts[id].Generation == revision {
		m.problems[id] = cause.Error()
	}
}

// A successful transport alone cannot confirm a draft. Accept a provider
// receipt only from the authenticated create_draft response for this account.
func draftReceipt(data json.RawMessage) (string, error) {
	var r struct {
		IsError           bool
		StructuredContent json.RawMessage
		Content           []struct{ Type, Text string }
	}
	var d struct {
		ID        string   `json:"id"`
		MessageID string   `json:"messageId"`
		ThreadID  string   `json:"threadId"`
		Subject   string   `json:"subject"`
		To        []string `json:"toRecipients"`
		ViewURL   string   `json:"viewUrl"`
	}
	uncertain := errors.New("Gmail did not return a draft receipt. Check Drafts before retrying")
	if json.Unmarshal(data, &r) != nil || r.IsError {
		return "", uncertain
	}
	receipt := r.StructuredContent
	if len(receipt) == 0 && len(r.Content) == 1 && r.Content[0].Type == "text" {
		receipt = json.RawMessage(r.Content[0].Text)
	}
	if json.Unmarshal(receipt, &d) != nil || d.ID == "" || d.MessageID == "" {
		return "", uncertain
	}
	out, _ := json.Marshal(d)
	if len(out) > 12000 {
		return "", uncertain
	}
	return "Gmail saved a draft. No email was sent. " + string(out), nil
}

// Read checks current grants at dispatch time, including after a worker
// starts. Reconnecting a service cannot revive a previous worker's grants.
func (m *Manager) Read(ctx context.Context, id, arguments string) (string, error) {
	selected, err := m.Resolve([]string{id})
	if err != nil {
		return "", err
	}
	if !selected[0].ReadOnly {
		return "", errors.New("this tool requires a separate approval")
	}
	return selected[0].Call(ctx, m.dir, arguments)
}
