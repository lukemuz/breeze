package agents

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"time"
)

// Tool is something Breeze can do for an agent, such as saving a note.
type Tool struct {
	Name, Description string
	Schema            any
	ReadOnly          bool
	Call              func(context.Context, json.RawMessage) (string, error)
}

const serverName = "breeze"

// server offers tools over MCP for the length of one turn. It listens only on
// this computer and needs a secret that only the agent receives.
type server struct {
	ctx               context.Context
	tools             []Tool
	secret, host, url string
	close             func()
}

func serve(ctx context.Context, tools []Tool) (*server, error) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, errors.New("could not offer Breeze's tools to the agent")
	}
	s := &server{ctx: ctx, tools: tools, secret: rand.Text(), host: l.Addr().String()}
	s.url = "http://" + s.host + "/mcp"
	h := &http.Server{Handler: s, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 2 * time.Minute}
	go func() { _ = h.Serve(l) }()
	s.close = func() { _ = h.Close() }
	return s, nil
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Host != s.host || r.URL.Path != "/mcp" || r.Header.Get("Origin") != "" || s.ctx.Err() != nil ||
		subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+s.secret)) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		JSONRPC string
		ID      json.RawMessage
		Method  string
		Params  struct {
			Name, ProtocolVersion string
			Arguments             json.RawMessage
		}
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&req) != nil || req.JSONRPC != "2.0" {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	if len(req.ID) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	reply := object{"jsonrpc": "2.0", "id": req.ID}
	switch req.Method {
	case "initialize":
		version := "2025-06-18"
		if v := req.Params.ProtocolVersion; v == "2025-11-25" || v == "2025-03-26" {
			version = v
		}
		reply["result"] = object{"protocolVersion": version, "capabilities": object{"tools": object{}}, "serverInfo": object{"name": serverName, "version": "1"}}
	case "ping":
		reply["result"] = object{}
	case "tools/list":
		list := make([]object, len(s.tools))
		for i, t := range s.tools {
			list[i] = object{"name": t.Name, "description": t.Description, "inputSchema": t.Schema, "annotations": object{"readOnlyHint": t.ReadOnly}}
		}
		reply["result"] = object{"tools": list}
	case "tools/call":
		reply["error"] = object{"code": -32602, "message": "No such tool"}
		for _, t := range s.tools {
			if t.Name != req.Params.Name {
				continue
			}
			input := req.Params.Arguments
			if len(input) == 0 || string(input) == "null" {
				input = json.RawMessage("{}")
			}
			// Waiting for the user can take a while. The turn ends it.
			ctx, cancel := context.WithCancel(r.Context())
			stop := context.AfterFunc(s.ctx, cancel)
			text, err := t.Call(ctx, input)
			stop()
			cancel()
			if err != nil {
				text = err.Error()
			}
			delete(reply, "error")
			reply["result"] = object{"isError": err != nil, "content": []object{{"type": "text", "text": text}}}
		}
	default:
		reply["error"] = object{"code": -32601, "message": "Method not found"}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(reply)
}
