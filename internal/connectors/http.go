package connectors

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"
)

const mcpVersion = "2025-06-18"

var errSignIn = errors.New("access expired or denied. Reconnect in Settings → Connections")

// Streamable HTTP. Only the provider directory determines destinations. Never
// follow redirects with credentials or retry a submitted tools/call.
func (m *Manager) exchange(parent context.Context, p provider, token string, use func(request) error) error {
	ctx, cancel := context.WithTimeout(parent, 45*time.Second)
	defer cancel()
	session, version := "", mcpVersion
	remaining := int64(4 << 20)
	rpc := func(id int, method string, params any) (json.RawMessage, error) {
		payload := map[string]any{"jsonrpc": "2.0", "method": method}
		if id != 0 {
			payload["id"] = id
		}
		if params != nil {
			payload["params"] = params
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if method != "initialize" {
			req.Header.Set("MCP-Protocol-Version", version)
		}
		if session != "" {
			req.Header.Set("Mcp-Session-Id", session)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if p.id == "github" {
			req.Header.Set("X-MCP-Readonly", "true")
		}
		resp, err := m.client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, errors.New("could not reach " + p.name)
		}
		defer resp.Body.Close()
		if resp.StatusCode == 401 || resp.StatusCode == 403 {
			return nil, errSignIn
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("%s returned HTTP %d", p.name, resp.StatusCode)
		}
		if id == 0 {
			return nil, nil
		}
		if method == "initialize" {
			session = resp.Header.Get("Mcp-Session-Id")
			if len(session) > 1024 {
				return nil, errors.New("invalid MCP session ID")
			}
		}
		media, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		data := &io.LimitedReader{R: resp.Body, N: remaining + 1}
		result, err := readReply(data, media, id)
		if data.N == 0 {
			return nil, errors.New("MCP response exceeded 4 MiB")
		}
		remaining = data.N - 1
		if err != nil {
			return nil, err
		}
		// The model, action history and logs must not receive authentication data,
		// including when a provider echoes the Authorization header in an error.
		if token != "" && bytes.Contains(result, []byte(token)) {
			return nil, errors.New("provider echoed authentication data")
		}
		return result, nil
	}
	raw, err := rpc(1, "initialize", map[string]any{"protocolVersion": mcpVersion, "capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "breezed", "version": "0.1"}})
	if err != nil {
		return err
	}
	var reply struct{ ProtocolVersion string }
	if json.Unmarshal(raw, &reply) != nil {
		return errors.New("invalid MCP handshake")
	}
	switch reply.ProtocolVersion {
	case "2025-03-26", mcpVersion, "2025-11-25":
		version = reply.ProtocolVersion
	default:
		return errors.New("unsupported MCP protocol version")
	}
	if _, err = rpc(0, "notifications/initialized", nil); err != nil {
		return err
	}
	return use(rpc)
}

func readReply(r io.Reader, media string, id int) (json.RawMessage, error) {
	decode := func(data []byte) (json.RawMessage, error) {
		var msg struct {
			JSONRPC string
			ID      *int
			Result  json.RawMessage
			Error   *struct{ Code int }
		}
		if json.Unmarshal(data, &msg) != nil || msg.JSONRPC != "2.0" {
			return nil, errors.New("invalid MCP response")
		}
		if msg.ID == nil || *msg.ID != id {
			return nil, nil
		}
		if msg.Error != nil {
			return nil, fmt.Errorf("MCP request rejected (code %d)", msg.Error.Code)
		}
		if len(msg.Result) == 0 || string(msg.Result) == "null" {
			return nil, errors.New("missing MCP result")
		}
		return msg.Result, nil
	}
	switch media {
	case "application/json":
		b, err := io.ReadAll(r)
		if err != nil {
			return nil, errors.New("incomplete MCP response")
		}
		if raw, err := decode(b); raw != nil || err != nil {
			return raw, err
		}
	case "text/event-stream":
		scan := bufio.NewScanner(r)
		scan.Buffer(make([]byte, 4096), 4<<20)
		var event strings.Builder
		for scan.Scan() {
			line := scan.Text()
			if data, ok := strings.CutPrefix(line, "data:"); ok {
				event.WriteString(strings.TrimPrefix(data, " "))
				event.WriteByte('\n')
			} else if line == "" && event.Len() > 0 {
				if strings.TrimSpace(event.String()) != "" {
					if raw, err := decode([]byte(event.String())); raw != nil || err != nil {
						return raw, err
					}
				}
				event.Reset()
			}
		}
	default:
		return nil, errors.New("expected JSON or an MCP event stream")
	}
	return nil, errors.New("MCP response ended before a matching result")
}
