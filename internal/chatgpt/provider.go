package chatgpt

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/lukemuz/luft"
)

func (m *Manager) models(ctx context.Context, access string) ([]Model, error) {
	res, err := m.request(ctx, resource+"/models", nil, access)
	if err != nil {
		return nil, err
	}
	var list struct {
		Models []struct {
			Model
			Visibility string
		}
	}
	if readJSON(res, &list) != nil {
		return nil, errors.New("could not load models for this ChatGPT account")
	}
	var result []Model
	for _, v := range list.Models {
		if v.Visibility != "list" || v.Slug == "" || len(v.Slug) > 150 || len(v.Name) > 200 || strings.Contains(v.Name+v.Slug, access) {
			continue
		}
		if v.Name == "" {
			v.Name = v.Slug
		}
		result = append(result, v.Model)
	}
	if len(result) == 0 {
		return nil, errors.New("no models available for this ChatGPT plan")
	}
	return result, nil
}

// Pin every iteration in one conversation turn to the same session.
// A signed-out or replaced account cannot be used by a stale tool loop.
type Provider struct {
	m          *Manager
	revision   string
	model      string
	background bool
	// Preserve stateless reasoning and tool calls in this turn only.
	replay map[string][]json.RawMessage
}

func (m *Manager) Provider(background bool) (*Provider, string, error) {
	return m.ProviderFor("", background)
}

// ProviderFor uses one of the account's listed models, or its default.
func (m *Manager) ProviderFor(model string, background bool) (*Provider, string, error) {
	db, err := m.load()
	if err != nil {
		return nil, "", err
	}
	if db.Active == "" {
		return nil, "", ErrSignIn
	}
	if model != "" && !db.supports(model) {
		return nil, "", errors.New("your ChatGPT account no longer lists this model. Pick another for this chat")
	}
	if model == "" {
		model = db.Model
	}
	if !db.supports(model) {
		return nil, "", ErrSignIn
	}
	if background && !db.Background {
		return nil, "", ErrBackground
	}
	return &Provider{m: m, revision: db.Revision, model: model, background: background}, model, nil
}

func (m *Manager) access(ctx context.Context, db record) (string, error) {
	c, err := db.open(ctx)
	if err != nil {
		return "", err
	}
	if !slices.Contains(strings.Fields(c.Scope), permission) {
		return "", errScope
	}
	if time.Until(c.Expiry) > 90*time.Second {
		return c.Access, nil
	}
	c, err = m.exchange(ctx, db.account(db.Active).Client, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {c.Refresh}}, c)
	if err != nil {
		return "", err
	}
	if err = db.seal(ctx, c); err != nil {
		return "", err
	}
	if err = m.save(db); err != nil {
		return "", err
	}
	return c.Access, nil
}

func (m *Manager) RefreshModels(ctx context.Context, revision string) error {
	m.auth.Lock()
	defer m.auth.Unlock()
	db, err := m.load()
	if err != nil {
		return err
	}
	if db.Revision != revision || db.Active == "" {
		return ErrChanged
	}
	access, err := m.access(ctx, db)
	if err != nil {
		return err
	}
	list, err := m.models(ctx, access)
	if err != nil {
		return err
	}
	// access() may have persisted rotated credentials.
	db, err = m.load()
	if err != nil {
		return err
	}
	db.Models = list
	if !db.supports(db.Model) {
		db.Model = ""
		db.Revision = rand.Text()
	}
	if err = m.save(db); err == nil {
		m.problemFor(db.Revision, nil)
	}
	return err
}

func (p *Provider) start(ctx context.Context, model string, cancel context.CancelFunc) (string, func(), error) {
	m := p.m
	m.auth.Lock()
	defer m.auth.Unlock()
	db, err := m.load()
	if err != nil {
		return "", nil, err
	}
	if db.Revision != p.revision || db.Active == "" || model != p.model || !db.supports(model) || p.background && !db.Background {
		return "", nil, ErrChanged
	}
	token, err := m.access(ctx, db)
	if err != nil {
		return "", nil, err
	}
	id := rand.Text()
	m.mu.Lock()
	m.calls[id] = cancel
	m.mu.Unlock()
	return token, func() { m.mu.Lock(); delete(m.calls, id); m.mu.Unlock() }, nil
}

func (p *Provider) Call(ctx context.Context, r luft.ProviderRequest) (luft.ProviderResponse, error) {
	return p.Stream(ctx, r, nil)
}
func (p *Provider) Stream(parent context.Context, r luft.ProviderRequest, onDelta func(luft.ContentBlock)) (out luft.ProviderResponse, err error) {
	payload, err := p.payload(r)
	if err != nil {
		return out, err
	}
	ctx, cancel := context.WithTimeout(parent, 4*time.Minute)
	defer cancel()
	defer func() {
		if err == nil || (!errors.Is(err, context.Canceled) && !errors.Is(err, ErrChanged) && !errors.Is(err, ErrNoSearch)) {
			p.m.problemFor(p.revision, err)
		}
	}()
	access, release, err := p.start(ctx, r.Model, cancel)
	if err != nil {
		return out, err
	}
	defer release()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, resource+"/responses", bytes.NewReader(payload))
	if err != nil {
		return out, errNetwork
	}
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	res, err := p.m.client.Do(req)
	if ctx.Err() != nil {
		if res != nil {
			res.Body.Close()
		}
		return out, ctx.Err()
	}
	if err != nil {
		return out, errNetwork
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		var failure struct{ Error apiError }
		_ = json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&failure)
		err := failure.Error.problem(res.StatusCode)
		if errors.Is(err, errUnsupported) && len(r.ProviderTools) > 0 {
			err = ErrNoSearch
		}
		return out, err
	}
	out, err = p.readStream(res.Body, r.Tools, onDelta)
	if ctx.Err() != nil {
		return luft.ProviderResponse{}, ctx.Err()
	}
	return out, err
}

// SIWC has a narrower protocol than the standard API-key route. Both modes
// require streaming, client-managed history, and namespaced local functions.
func (p *Provider) payload(r luft.ProviderRequest) ([]byte, error) {
	var input []any
messages:
	for _, msg := range r.Messages {
		// A single response may mix commentary, reasoning and multiple calls.
		// Its raw items replace the entire assistant message exactly once.
		if msg.Role == luft.RoleAssistant {
			for _, b := range msg.Content {
				if b.Type == luft.TypeToolUse && p.replay[b.ID] != nil {
					for _, raw := range p.replay[b.ID] {
						input = append(input, raw)
					}
					continue messages
				}
			}
		}
		if msg.Role == luft.RoleUser {
			hasImage := false
			for _, b := range msg.Content {
				if b.Type == luft.TypeImage {
					hasImage = true
					break
				}
			}
			if hasImage {
				var parts []any
				for _, b := range msg.Content {
					switch b.Type {
					case luft.TypeText:
						if b.Text != "" {
							parts = append(parts, map[string]any{"type": "input_text", "text": b.Text})
						}
					case luft.TypeImage:
						parts = append(parts, map[string]any{"type": "input_image", "image_url": b.Source})
					default:
						return nil, errors.New("unsupported ChatGPT history item")
					}
				}
				if len(parts) > 0 {
					input = append(input, map[string]any{"role": "user", "content": parts})
				}
				continue
			}
		}
		for _, b := range msg.Content {
			switch b.Type {
			case luft.TypeText:
				if b.Text != "" {
					input = append(input, map[string]any{"role": msg.Role, "content": b.Text})
				}
			case luft.TypeToolUse:
				input = append(input, map[string]any{"type": "function_call", "name": b.Name, "namespace": "breeze", "call_id": b.ID, "arguments": string(b.Input)})
			case luft.TypeToolResult:
				text := b.Content
				if b.IsError {
					text = "Tool failed. " + text
				}
				input = append(input, map[string]any{"type": "function_call_output", "call_id": b.ToolUseID, "output": text})
			default:
				return nil, errors.New("unsupported ChatGPT history item")
			}
		}
	}
	var tools []any
	for _, t := range r.ProviderTools {
		if t.Provider != providerTag || string(t.Raw) != webSearchTool {
			return nil, errors.New("only web search is available with ChatGPT plan access")
		}
		tools = append(tools, json.RawMessage(t.Raw))
	}
	data := map[string]any{"model": r.Model, "instructions": r.System, "input": input, "store": false, "stream": true}
	if len(r.Tools) > 0 {
		var local []any
		for _, t := range r.Tools {
			local = append(local, map[string]any{"type": "function", "name": t.Name, "description": t.Description, "parameters": t.InputSchema, "strict": false})
		}
		tools = append(tools, map[string]any{"type": "namespace", "name": "breeze", "description": "Breeze tools available for this request. Use only the granted operations.", "tools": local})
	}
	if len(tools) > 0 {
		data["tools"] = tools
	}
	b, err := json.Marshal(data)
	if err != nil {
		return nil, errors.New("could not format ChatGPT request")
	}
	return b, nil
}

const (
	providerTag   = "chatgpt"
	webSearchTool = `{"type":"web_search"}`
)

var errUnsupported = errors.New("this ChatGPT plan or model does not support something Breeze requested")

// ErrNoSearch means this model or workspace does not allow hosted search.
var ErrNoSearch = errors.New("web search is unavailable for this ChatGPT model")

// WebSearch is OpenAI's hosted search. Model and workspace policy apply.
func WebSearch() luft.ProviderTool {
	return luft.ProviderTool{Provider: providerTag, Raw: json.RawMessage(webSearchTool)}
}

type apiError struct{ Code, Type string }

func (e apiError) problem(status int) error {
	switch e.Code {
	case "subscription_sharing_usage_limit_exceeded", "rate_limit_exceeded", "insufficient_quota":
		return ErrLimit
	case "subscription_sharing_usage_unavailable":
		return errors.New("ChatGPT plan usage unavailable. Check your plan access in Manage usage")
	case "subscription_sharing_unsupported_capability":
		return errUnsupported
	case "model_not_found", "model_not_available":
		return errors.New("refresh your models in Settings and select an available ChatGPT model")
	}
	switch status {
	case 401, 403:
		return errors.New("ChatGPT access expired or denied. Sign out and reconnect in Settings → Model")
	case 429:
		return ErrLimit
	case 0:
		return errors.New("ChatGPT could not complete this response")
	}
	// Never include echoed prompts, headers or response bodies in UI diagnostics.
	return fmt.Errorf("ChatGPT request failed (HTTP %d)", status)
}

var errStream = errors.New("ChatGPT response interrupted. No partial tool requests were dispatched")

type response struct {
	Status string
	Output []json.RawMessage
	Error  apiError
	Usage  luft.Usage
}

func (p *Provider) readStream(reader io.Reader, tools []luft.Tool, onDelta func(luft.ContentBlock)) (luft.ProviderResponse, error) {
	var empty luft.ProviderResponse
	scan := bufio.NewScanner(io.LimitReader(reader, 32<<20))
	scan.Buffer(make([]byte, 4096), 8<<20)
	var event bytes.Buffer
	for scan.Scan() {
		line := scan.Text()
		if text, ok := strings.CutPrefix(line, "data:"); ok {
			event.WriteString(strings.TrimPrefix(text, " "))
			event.WriteByte('\n')
			continue
		}
		if line != "" || event.Len() == 0 {
			continue
		}
		var item struct {
			Type, Delta, Code string
			Response          response
			Error             apiError
			Item              struct{ Type, Name string }
		}
		if json.Unmarshal(event.Bytes(), &item) != nil {
			return empty, errStream
		}
		event.Reset()
		switch item.Type {
		case "response.output_text.delta", "response.refusal.delta":
			if onDelta != nil && item.Delta != "" {
				onDelta(luft.ContentBlock{Type: luft.TypeText, Text: item.Delta})
			}
		case "response.output_item.added":
			// Says what is being written. The call itself runs only once complete.
			if onDelta != nil && item.Item.Type == "function_call" {
				onDelta(luft.ContentBlock{Type: luft.TypeToolUse, Name: item.Item.Name})
			}
		case "error", "response.error":
			if item.Error.Code == "" {
				item.Error.Code = item.Code
			}
			return empty, item.Error.problem(0)
		case "response.failed", "response.incomplete":
			return empty, item.Response.Error.problem(0)
		case "response.completed":
			if item.Response.Status != "" && item.Response.Status != "completed" || item.Response.Error.Code != "" {
				return empty, item.Response.Error.problem(0)
			}
			return p.complete(item.Response, tools)
		}
	}
	return empty, errStream
}

// Only a fully completed stream can produce executable calls. A truncated
// stream containing function deltas must never trigger an external action.
func (p *Provider) complete(res response, tools []luft.Tool) (luft.ProviderResponse, error) {
	out := luft.ProviderResponse{StopReason: "end_turn", Usage: res.Usage}
	seen := map[string]bool{}
	var first string
	for _, raw := range res.Output {
		var item struct {
			Type, Name, Namespace, Arguments string
			Call                             string `json:"call_id"`
			Content                          []struct{ Type, Text, Refusal string }
		}
		if json.Unmarshal(raw, &item) != nil {
			return luft.ProviderResponse{}, errStream
		}
		switch item.Type {
		case "message":
			for _, part := range item.Content {
				text := part.Text
				if part.Type == "refusal" {
					text = part.Refusal
				}
				if text != "" {
					out.Content = append(out.Content, luft.ContentBlock{Type: luft.TypeText, Text: text})
				}
			}
		case "function_call":
			var args map[string]json.RawMessage
			if item.Namespace != "" && item.Namespace != "breeze" || item.Call == "" || seen[item.Call] || p.replay[item.Call] != nil || !slices.ContainsFunc(tools, func(t luft.Tool) bool { return item.Name == t.Name }) || json.Unmarshal([]byte(item.Arguments), &args) != nil || args == nil {
				return luft.ProviderResponse{}, errors.New("ChatGPT requested an unavailable or malformed tool")
			}
			seen[item.Call] = true
			if first == "" {
				first = item.Call
			}
			out.StopReason = "tool_use"
			out.Content = append(out.Content, luft.ContentBlock{Type: luft.TypeToolUse, Name: item.Name, ID: item.Call, Input: json.RawMessage(item.Arguments)})
		case "reasoning", "web_search_call":
		default:
			return luft.ProviderResponse{}, errors.New("unsupported ChatGPT response item")
		}
	}
	if len(out.Content) == 0 {
		return luft.ProviderResponse{}, errStream
	}
	if first != "" {
		if p.replay == nil {
			p.replay = map[string][]json.RawMessage{}
		}
		p.replay[first] = res.Output
	}
	return out, nil
}
