package connectors

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/lukemuz/breeze/internal/localfile"
)

type application struct {
	ID     string `json:"client_id"`
	Secret string `json:"client_secret"`
}
type credential struct {
	App             application
	Access, Refresh string
	Expiry          time.Time
}
type login struct {
	id, state, verifier, callback string
	app                           application
	drafts                        bool
	until                         time.Time
}
type Setup struct {
	Action       string `json:"action"`
	Revision     string `json:"revision"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	Token        string `json:"token"`
	Drafts       bool   `json:"drafts"`
}

func (m *Manager) app(p provider) application {
	var apps map[string]application
	if p.oauth == "" {
		return application{}
	}
	path := filepath.Join(m.dir, "oauth-clients.json")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 16384 || localfile.Read(path, &apps) != nil {
		return application{}
	}
	app := apps[p.oauth]
	if app.Secret == "" {
		return application{}
	}
	return app
}
func (p provider) scopes(drafts bool) []string {
	const base = "https://www.googleapis.com/auth/"
	switch p.id {
	case "gmail":
		s := []string{"email", base + "gmail.readonly"}
		if drafts {
			s = append(s, base+"gmail.drafts.create")
		}
		return s
	case "calendar":
		return []string{"email", base + "calendar.calendarlist.readonly", base + "calendar.events.readonly"}
	}
	// No repo scope. GitHub OAuth's repo scope grants writes. For private
	// repositories a fine-grained, read-only token can be used instead.
	return []string{"read:user"}
}

func (m *Manager) Start(ctx context.Context, id, callback string, req Setup) (string, error) {
	p, ok := lookup(id)
	if !ok {
		return "", errors.New("unknown service")
	}
	if req.Action == "disconnect" {
		return "", m.disconnect(id, req.Revision)
	}
	if req.Action != "connect" || req.Revision != "" || req.Drafts && id != "gmail" || req.Token != "" && id != "github" {
		return "", errors.New("invalid connection request")
	}
	job := &login{id: id, drafts: req.Drafts, until: time.Now().Add(10 * time.Minute)}
	oauth := p.oauth != "" && req.Token == ""
	if oauth {
		job.app = m.app(p)
		if job.app.ID == "" {
			job.app = application{strings.TrimSpace(req.ClientID), strings.TrimSpace(req.ClientSecret)}
		}
		if job.app.ID == "" || job.app.Secret == "" {
			return "", errors.New("configure an OAuth client first")
		}
		if callback == "" {
			return "", errors.New("sign in on the computer running Breeze")
		}
		job.callback = callback
		job.state = rand.Text()
		buf := make([]byte, 32)
		if _, err := rand.Read(buf); err != nil {
			return "", err
		}
		job.verifier = base64.RawURLEncoding.EncodeToString(buf)
	}
	m.mu.Lock()
	db, err := m.read()
	if err == nil {
		if db.Accounts[id].Generation != "" || m.pending[id] != nil && time.Now().Before(m.pending[id].until) {
			err = errChanged
		} else {
			m.pending[id] = job
			delete(m.problems, id)
		}
	}
	m.mu.Unlock()
	if err != nil {
		return "", err
	}
	if !oauth {
		return "", m.run(ctx, job, func() (credential, error) { return credential{Access: strings.TrimSpace(req.Token)}, nil })
	}
	digest := sha256.Sum256([]byte(job.verifier))
	params := url.Values{"client_id": {job.app.ID}, "redirect_uri": {callback}, "response_type": {"code"}, "scope": {strings.Join(p.scopes(req.Drafts), " ")}, "state": {job.state}, "code_challenge": {base64.RawURLEncoding.EncodeToString(digest[:])}, "code_challenge_method": {"S256"}}
	if p.oauth == "github" {
		return "https://github.com/login/oauth/authorize?" + params.Encode(), nil
	}
	params.Set("access_type", "offline")
	params.Set("prompt", "consent select_account")
	return "https://accounts.google.com/o/oauth2/v2/auth?" + params.Encode(), nil
}

// A callback consumes exactly one in-memory state. Stale callbacks cannot
// replace another account, including after a cancellation or daemon restart.
func (m *Manager) Complete(ctx context.Context, state, code string) error {
	m.mu.Lock()
	var job *login
	for _, candidate := range m.pending {
		if state != "" && candidate.state == state && time.Now().Before(candidate.until) {
			job = candidate
			job.state = ""
			break
		}
	}
	m.mu.Unlock()
	if job == nil {
		return errors.New("invalid or expired sign-in")
	}
	return m.run(ctx, job, func() (credential, error) {
		if code == "" {
			return credential{}, errors.New("sign-in was declined")
		}
		p, _ := lookup(job.id)
		return m.exchangeCode(ctx, p, credential{App: job.app}, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {job.callback}, "code_verifier": {job.verifier}}, job.drafts)
	})
}

func (m *Manager) run(ctx context.Context, job *login, loginFunc func() (credential, error)) (err error) {
	defer func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.pending[job.id] == job {
			delete(m.pending, job.id)
			if err != nil {
				m.problems[job.id] = err.Error()
			}
		}
	}()
	p, _ := lookup(job.id)
	c, err := loginFunc()
	if err != nil {
		return err
	}
	a := account{Generation: rand.Text(), Drafts: job.drafts}
	if p.oauth != "" {
		if c.Access == "" {
			return errSignIn
		}
		a.Label, err = m.identity(ctx, p, c.Access)
		if err != nil {
			return err
		}
	}
	if err = m.exchange(ctx, p, c.Access, func(rpc request) error {
		defs, err := listTools(rpc)
		if err != nil {
			return err
		}
		a.Definitions = p.filter(defs, job.drafts)
		if len(a.Definitions) == 0 {
			return errors.New("no compatible tools were advertised")
		}
		if job.drafts && !slices.ContainsFunc(a.Definitions, func(d definition) bool { return d.Name == "create_draft" }) {
			return errors.New("draft access unavailable. Try connecting with read access only")
		}
		return nil
	}); err != nil {
		return err
	}
	m.auth.Lock()
	defer m.auth.Unlock()
	m.mu.Lock()
	db, err := m.read()
	m.mu.Unlock()
	if err != nil {
		return err
	}
	if p.oauth != "" {
		if err = m.seal(ctx, &db, p.id, &a, c); err != nil {
			return err
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pending[p.id] != job || time.Now().After(job.until) || ctx.Err() != nil {
		return errChanged
	}
	// A disconnect of a different service may have happened while unlocking the keyring.
	latest, err := m.read()
	if err != nil {
		return err
	}
	latest.Vault = db.Vault
	latest.Accounts[p.id] = a
	return m.write(latest)
}

func (m *Manager) identity(ctx context.Context, p provider, token string) (string, error) {
	endpoint := "https://www.googleapis.com/oauth2/v2/userinfo"
	if p.oauth == "github" {
		endpoint = "https://api.github.com/user"
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := m.client.Do(req)
	if err != nil {
		return "", errors.New("could not check the connected account")
	}
	defer res.Body.Close()
	var user struct{ Login, Email string }
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&user) != nil {
		return "", errSignIn
	}
	label := user.Email
	if p.oauth == "github" {
		label = user.Login
	}
	if label == "" || strings.Contains(label, token) || len(label) > 320 {
		return "", errors.New("could not identify account")
	}
	return label, nil
}

func (m *Manager) exchangeCode(ctx context.Context, p provider, c credential, params url.Values, drafts bool) (credential, error) {
	endpoint := "https://oauth2.googleapis.com/token"
	if p.oauth == "github" {
		endpoint = "https://github.com/login/oauth/access_token"
	}
	params.Set("client_id", c.App.ID)
	params.Set("client_secret", c.App.Secret)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(params.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	res, err := m.client.Do(req)
	if err != nil {
		return credential{}, errors.New("could not reach sign-in provider")
	}
	defer res.Body.Close()
	var reply struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Expires int64  `json:"expires_in"`
		Scope   string `json:"scope"`
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&reply) != nil || reply.Access == "" {
		return credential{}, errSignIn
	}
	if p.oauth == "google" && reply.Scope != "" {
		for _, scope := range p.scopes(drafts) {
			if scope != "email" && !slices.Contains(strings.Fields(reply.Scope), scope) {
				return credential{}, errors.New("required Google access was declined")
			}
		}
	}
	c.Access = reply.Access
	if reply.Refresh != "" {
		c.Refresh = reply.Refresh
	}
	if p.oauth == "google" && (c.Refresh == "" || reply.Expires <= 0) {
		return credential{}, errors.New("Google offline access unavailable. Reconnect to allow scheduled checks")
	}
	if reply.Expires > 0 {
		c.Expiry = time.Now().Add(time.Duration(reply.Expires) * time.Second)
	}
	return c, nil
}

// Serialize refreshes so concurrent tool calls cannot race a rotated token.
func (m *Manager) token(ctx context.Context, p provider, generation string) (string, error) {
	if p.oauth == "" {
		return "", nil
	}
	m.auth.Lock()
	defer m.auth.Unlock()
	m.mu.Lock()
	db, err := m.read()
	m.mu.Unlock()
	if err != nil {
		return "", err
	}
	a := db.Accounts[p.id]
	if a.Generation != generation {
		return "", errChanged
	}
	c, err := m.open(ctx, &db, p.id, a)
	if err != nil {
		return "", err
	}
	if c.Expiry.IsZero() || time.Until(c.Expiry) > time.Minute {
		return c.Access, nil
	}
	if c.Refresh == "" {
		m.problem(p.id, generation, errSignIn)
		return "", errSignIn
	}
	c, err = m.exchangeCode(ctx, p, c, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {c.Refresh}}, a.Drafts)
	if err != nil {
		m.problem(p.id, generation, err)
		return "", err
	}
	if err = m.seal(ctx, &db, p.id, &a, c); err != nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	current, err := m.read()
	if err != nil {
		return "", err
	}
	if current.Accounts[p.id].Generation != generation {
		return "", errChanged
	}
	current.Accounts[p.id] = a
	if err = m.write(current); err != nil {
		return "", err
	}
	delete(m.problems, p.id)
	return c.Access, nil
}
