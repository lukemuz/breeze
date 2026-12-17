package chatgpt

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	issuer     = "https://auth.openai.com"
	resource   = "https://api.openai.com/v1"
	dynamic    = "dynamic_agent_client"
	permission = "chatgpt.tokens.use.direct"
)

var (
	errIdentity = errors.New("could not verify the ChatGPT account")
	errScope    = errors.New("ChatGPT plan access was not granted. Reconnect and allow plan usage")
	errNetwork  = errors.New("could not reach OpenAI. Check the network and try again")
)

type login struct {
	state, verifier, nonce, callback string
	account                          registration
	until                            time.Time
}

func (m *Manager) Start(ctx context.Context, callback, account, rev string) (string, error) {
	if callback == "" {
		return "", errors.New("sign in on the computer running Breeze")
	}
	m.auth.Lock()
	defer m.auth.Unlock()
	db, err := m.load()
	if err != nil {
		return "", err
	}
	a := db.account(account)
	if db.Active != "" || db.Revision != rev || a.ID != account {
		return "", ErrChanged
	}
	fresh := db.Vault == ""
	if fresh {
		db.Host = newHost()
		db.Vault = rand.Text()
	}
	// Check storage before asking the user to authorize their subscription.
	if _, err = db.vault(ctx, fresh); err != nil {
		return "", err
	}
	if fresh {
		if err = m.save(db); err != nil {
			return "", err
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pending != nil && time.Now().Before(m.pending.until) {
		return "", errors.New("finish or cancel the current sign-in")
	}
	var random [32]byte
	rand.Read(random[:])
	l := &login{state: rand.Text(), nonce: rand.Text(), verifier: base64.RawURLEncoding.EncodeToString(random[:]), callback: callback, account: a, until: time.Now().Add(10 * time.Minute)}
	challenge := sha256.Sum256([]byte(l.verifier))
	q := url.Values{"client_id": {a.Client}, "response_type": {"code"}, "scope": {"openid profile email offline_access resource.invoke " + permission}, "resource": {resource}, "ext_agent_host_id": {db.Host}, "state": {l.state}, "nonce": {l.nonce}, "redirect_uri": {callback}, "code_challenge_method": {"S256"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}}
	if a.Client == "" {
		q.Set("agent_name_hint", "Breeze")
		q.Set("client_id", dynamic)
	}
	m.pending = l
	m.problem = ""
	return issuer + "/api/accounts/authorize?" + q.Encode(), nil
}

func (m *Manager) Cancel() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pending != nil {
		m.pending = nil
		m.problem = ""
	}
}
func (m *Manager) Complete(ctx context.Context, callback string, q url.Values) (err error) {
	m.mu.Lock()
	l := m.pending
	if l == nil || l.state == "" || q.Get("state") != l.state || l.callback != callback || time.Now().After(l.until) {
		m.mu.Unlock()
		return errors.New("invalid or expired ChatGPT sign-in")
	}
	l.state = ""
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.pending == l {
			m.pending = nil
			if err != nil {
				m.problem = err.Error()
			}
		}
	}()
	if q.Has("error") || q.Get("code") == "" {
		return errors.New("ChatGPT sign-in was declined")
	}
	if q.Has("iss") && q.Get("iss") != issuer {
		return errIdentity
	}
	client := q.Get("client_id")
	if l.account.Client != "" {
		if client != "" && client != l.account.Client {
			return errIdentity
		}
		client = l.account.Client
	}
	if client == "" || client == dynamic || len(client) > 512 {
		return errIdentity
	}
	ctx, cancel := context.WithTimeout(ctx, 70*time.Second)
	defer cancel()
	c, err := m.exchange(ctx, client, url.Values{"grant_type": {"authorization_code"}, "code": {q.Get("code")}, "redirect_uri": {callback}, "code_verifier": {l.verifier}}, credentials{})
	if err != nil {
		return err
	}
	who, err := m.verify(ctx, c.IDToken, client, l.nonce)
	if err != nil {
		return err
	}
	a := l.account
	if a.ID != "" && a.Subject != who.Subject {
		return errIdentity
	}
	models, err := m.models(ctx, c.Access)
	if err != nil {
		return err
	}
	m.auth.Lock()
	defer m.auth.Unlock()
	db, err := m.load()
	if err != nil {
		return err
	}
	if db.Active != "" {
		return ErrChanged
	}
	if a.ID == "" {
		for _, other := range db.Registrations {
			if other.Client == client {
				return errors.New("select the existing ChatGPT account and sign in again")
			}
		}
		a.ID = rand.Text()
		a.Label = who.Email
		if a.Label == "" {
			a.Label = "ChatGPT"
		}
		a.Label += " · " + a.ID[:6]
		a.Client = client
		a.Subject = who.Subject
		db.Registrations = append(db.Registrations, a)
	}
	db.Revision, db.Active, db.Models, db.Model, db.Background = rand.Text(), a.ID, models, models[0].Slug, false
	if err = db.seal(ctx, c); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pending != l || time.Now().After(l.until) || ctx.Err() != nil {
		return ErrChanged
	}
	return m.save(db)
}

func (m *Manager) request(ctx context.Context, endpoint string, form url.Values, access string) (*http.Response, error) {
	method := http.MethodGet
	var body io.Reader
	if form != nil {
		method = http.MethodPost
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, errNetwork
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if access != "" {
		req.Header.Set("Authorization", "Bearer "+access)
	}
	req.Header.Set("Accept", "application/json")
	res, err := m.client.Do(req)
	if err != nil {
		return nil, errNetwork
	}
	return res, nil
}
func readJSON(res *http.Response, v any) error {
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, (4<<20)+1))
	if res.StatusCode != 200 || err != nil || len(data) > 4<<20 || json.Unmarshal(data, v) != nil {
		return errors.New("unexpected OpenAI response")
	}
	return nil
}
func (m *Manager) exchange(ctx context.Context, client string, q url.Values, old credentials) (credentials, error) {
	q.Set("client_id", client)
	q.Set("resource", resource)
	res, err := m.request(ctx, issuer+"/api/accounts/oauth/token", q, "")
	if err != nil {
		return credentials{}, err
	}
	var c credentials
	if readJSON(res, &c) != nil {
		if res.StatusCode >= 500 {
			return credentials{}, errNetwork
		}
		return credentials{}, errors.New("ChatGPT authorization failed. Sign out and sign in again")
	}
	if c.Scope == "" {
		c.Scope = old.Scope
	}
	if !slices.Contains(strings.Fields(c.Scope), permission) {
		return credentials{}, errScope
	}
	if c.Refresh == "" {
		c.Refresh = old.Refresh
	}
	if c.IDToken == "" {
		c.IDToken = old.IDToken
	}
	if c.Refresh == "" || c.Access == "" || !strings.EqualFold(c.Type, "Bearer") || c.ExpiresIn <= 0 || c.ExpiresIn > 365*86400 {
		return credentials{}, errIdentity
	}
	c.Expiry = time.Now().Add(time.Duration(c.ExpiresIn) * time.Second)
	return c, nil
}

func (m *Manager) revoke(parent context.Context, client, token string) bool {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	var config struct {
		Issuer string
		URL    string `json:"revocation_endpoint"`
	}
	res, err := m.request(ctx, issuer+"/.well-known/openid-configuration", nil, "")
	if err != nil || readJSON(res, &config) != nil || config.Issuer != issuer || !strings.HasPrefix(config.URL, issuer+"/") {
		return false
	}
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return false
			case <-time.After(500 * time.Millisecond):
			}
		}
		res, err = m.request(ctx, config.URL, url.Values{"token": {token}, "token_type_hint": {"refresh_token"}, "client_id": {client}}, "")
		if err == nil {
			res.Body.Close()
			if res.StatusCode < 500 {
				return res.StatusCode == 200
			}
		}
	}
	return false
}

type identity struct {
	Iss     string
	Subject string `json:"sub"`
	Email   string
	Aud     json.RawMessage
	Azp     string
	Nonce   string
	Exp     int64
	Nbf     int64
}

func (m *Manager) verify(ctx context.Context, token, client, nonce string) (identity, error) {
	var bad identity
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return bad, errIdentity
	}
	decode := base64.RawURLEncoding.DecodeString
	var head struct{ Alg, Kid string }
	h, err := decode(parts[0])
	if err != nil || json.Unmarshal(h, &head) != nil || head.Alg != "RS256" || head.Kid == "" {
		return bad, errIdentity
	}
	sig, err := decode(parts[2])
	if err != nil {
		return bad, errIdentity
	}
	res, err := m.request(ctx, issuer+"/.well-known/jwks.json", nil, "")
	if err != nil {
		return bad, err
	}
	var jwks struct {
		Keys []struct{ Kid, Kty, Alg, Use, N, E string }
	}
	if readJSON(res, &jwks) != nil {
		return bad, errIdentity
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	for _, k := range jwks.Keys {
		if k.Kid != head.Kid || k.Kty != "RSA" || k.Alg != "" && k.Alg != "RS256" || k.Use != "" && k.Use != "sig" {
			continue
		}
		n, en := decode(k.N)
		e, ee := decode(k.E)
		if en != nil || ee != nil || len(n) < 256 || len(n) > 1024 || len(e) > 4 {
			continue
		}
		key := rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
		if rsa.VerifyPKCS1v15(&key, crypto.SHA256, sum[:], sig) != nil {
			continue
		}
		b, err := decode(parts[1])
		var id identity
		now := time.Now().Unix()
		if err != nil || json.Unmarshal(b, &id) != nil || id.Iss != issuer || id.Subject == "" || id.Nonce != nonce || id.Exp <= now || id.Nbf > now || id.Azp != "" && id.Azp != client {
			return bad, errIdentity
		}
		var one string
		var many []string
		if json.Unmarshal(id.Aud, &one) == nil && one == client {
			return id, nil
		}
		if json.Unmarshal(id.Aud, &many) == nil && slices.Contains(many, client) && (len(many) == 1 || id.Azp == client) {
			return id, nil
		}
		return bad, errIdentity
	}
	return bad, errIdentity
}
