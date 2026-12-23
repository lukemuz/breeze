// Package chatgpt connects a local Breeze installation to the user's ChatGPT
// plan. Only the daemon handles OAuth credentials or calls the Responses API.
package chatgpt

import (
	"context"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/lukemuz/breeze/internal/keystore"
	"github.com/lukemuz/breeze/internal/localfile"
	"github.com/lukemuz/breeze/internal/netguard"
)

type Model struct {
	Slug string `json:"slug"`
	Name string `json:"display_name"`
}
type Account struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// State is the only projection exposed to the client. Revision is a local
// concurrency check, never an OpenAI identifier or an authorization token.
type State struct {
	Accounts   []Account `json:"accounts,omitempty"`
	Active     string    `json:"active,omitempty"`
	Revision   string    `json:"revision"`
	Models     []Model   `json:"models,omitempty"`
	Model      string    `json:"model,omitempty"`
	Background bool      `json:"background"`
	Pending    bool      `json:"pending,omitempty"`
	Problem    string    `json:"problem,omitempty"`
}
type registration struct {
	Account
	Client, Subject string
}
type record struct {
	Host, Vault, Revision string
	Registrations         []registration
	Active, Model         string
	Models                []Model
	Background            bool
	Sealed                []byte
}
type credentials struct {
	Access    string    `json:"access_token"`
	Refresh   string    `json:"refresh_token"`
	IDToken   string    `json:"id_token"`
	Scope     string    `json:"scope"`
	Type      string    `json:"token_type"`
	ExpiresIn int64     `json:"expires_in"`
	Expiry    time.Time `json:"expiry"`
}
type Manager struct {
	path   string
	client *http.Client
	// auth protects changes to the durable record and rotating refresh tokens.
	// mu protects pending login and active streams without blocking UI reads on IO.
	auth    sync.Mutex
	mu      sync.Mutex
	pending *login
	problem string
	calls   map[string]context.CancelFunc
}

var (
	ErrChanged    = errors.New("ChatGPT settings changed. Review your model in Settings")
	ErrSignIn     = errors.New("sign in to ChatGPT in Settings → Model")
	ErrBackground = errors.New("ChatGPT access for goals is off. Enable it in Settings → Model before running this goal")
	ErrLimit      = errors.New("ChatGPT usage limit reached. Manage usage in Settings → Model")
	errStorage    = errors.New("could not read ChatGPT account storage")
)

func New(dir string) *Manager { return NewWithTransport(dir, netguard.PublicOnlyTransport()) }
func NewWithTransport(dir string, rt http.RoundTripper) *Manager {
	return &Manager{path: filepath.Join(dir, "chatgpt.json"), calls: map[string]context.CancelFunc{}, client: &http.Client{Transport: rt, Timeout: 4 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}
func (m *Manager) load() (record, error) {
	var db record
	err := localfile.Read(m.path, &db)
	if errors.Is(err, os.ErrNotExist) {
		return record{}, nil
	}
	if err != nil || db.Host == "" || db.Vault == "" {
		return record{}, errStorage
	}
	return db, nil
}
func (m *Manager) save(db record) error {
	if localfile.Save(m.path, db) != nil {
		return errors.New("could not save ChatGPT settings")
	}
	return nil
}
func (d record) account(id string) registration {
	for _, a := range d.Registrations {
		if a.ID == id {
			return a
		}
	}
	return registration{}
}
func (d record) supports(model string) bool {
	return slices.ContainsFunc(d.Models, func(x Model) bool { return x.Slug == model })
}

// Supports reports whether the signed-in account lists model.
func (m *Manager) Supports(model string) bool {
	db, err := m.load()
	return err == nil && db.Active != "" && db.supports(model)
}
func (m *Manager) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	db, err := m.load()
	if err != nil {
		return State{Problem: err.Error()}
	}
	if m.pending != nil && time.Now().After(m.pending.until) {
		m.pending = nil
		m.problem = "Sign-in expired. Try again."
	}
	s := State{Active: db.Active, Revision: db.Revision, Models: db.Models, Model: db.Model, Background: db.Background, Pending: m.pending != nil, Problem: m.problem}
	for _, a := range db.Registrations {
		s.Accounts = append(s.Accounts, a.Account)
	}
	return s
}
func newHost() string {
	var u [16]byte
	rand.Read(u[:])
	u[6] = u[6]&0x0f | 0x40
	u[8] = u[8]&0x3f | 0x80
	return fmt.Sprintf("urn:uuid:%x-%x-%x-%x-%x", u[:4], u[4:6], u[6:8], u[8:10], u[10:])
}
func (db record) vault(ctx context.Context, fresh bool) (cipher.AEAD, error) {
	key, err := keystore.Key(ctx, db.Vault, fresh)
	if err != nil {
		return nil, err
	}
	return keystore.Cipher(key)
}
func (db record) aad() []byte {
	a := db.account(db.Active)
	b, _ := json.Marshal([]string{"chatgpt", db.Host, a.ID, a.Client, a.Subject})
	return b
}
func (db *record) seal(ctx context.Context, c credentials) error {
	v, err := db.vault(ctx, false)
	if err != nil {
		return err
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	db.Sealed = v.Seal(nil, nil, b, db.aad())
	return nil
}
func (db record) open(ctx context.Context) (credentials, error) {
	if db.Active == "" || db.account(db.Active).Client == "" {
		return credentials{}, ErrSignIn
	}
	v, err := db.vault(ctx, false)
	if err != nil {
		return credentials{}, err
	}
	b, err := v.Open(nil, nil, db.Sealed, db.aad())
	var c credentials
	if err != nil || json.Unmarshal(b, &c) != nil || c.Access == "" || c.Refresh == "" {
		return credentials{}, errors.New("could not unlock ChatGPT credentials. Sign out and reconnect")
	}
	return c, nil
}

func (m *Manager) Configure(revision, model string, background *bool) error {
	m.auth.Lock()
	defer m.auth.Unlock()
	db, err := m.load()
	if err != nil {
		return err
	}
	if db.Active == "" || db.Revision != revision {
		return ErrChanged
	}
	if model != "" {
		if !db.supports(model) {
			return errors.New("choose a model listed for this ChatGPT account")
		}
		db.Model = model
	}
	if background != nil {
		db.Background = *background
	}
	db.Revision = rand.Text()
	m.mu.Lock()
	defer m.mu.Unlock()
	if err = m.save(db); err != nil {
		return err
	}
	for _, cancel := range m.calls {
		cancel()
	}
	return nil
}

func (m *Manager) problemFor(revision string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if db, e := m.load(); e == nil && db.Revision == revision {
		if err == nil {
			m.problem = ""
		} else {
			m.problem = err.Error()
		}
	}
}
func (m *Manager) SignOut(ctx context.Context, revision string) error {
	m.auth.Lock()
	defer m.auth.Unlock()
	db, err := m.load()
	if err != nil {
		return err
	}
	if db.Active == "" || db.Revision != revision {
		return ErrChanged
	}
	m.mu.Lock()
	for _, cancel := range m.calls {
		cancel()
	}
	m.mu.Unlock()
	// The credential is gone locally even if the provider is unreachable or
	// the user cannot unlock the keyring to revoke it.
	c, unlockErr := db.open(ctx)
	client := db.account(db.Active).Client
	db.Active, db.Model, db.Models, db.Background, db.Sealed, db.Revision = "", "", nil, false, nil, rand.Text()
	if err = m.save(db); err != nil {
		return err
	}
	if unlockErr != nil || !m.revoke(ctx, client, c.Refresh) {
		m.problemFor(db.Revision, errors.New("Signed out locally. Remote revocation was unconfirmed. Disconnect Breeze in ChatGPT settings."))
	} else {
		m.problemFor(db.Revision, nil)
	}
	return nil
}
