package workers

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/lukemuz/breeze/internal/connectors"
)

// Reads are the exact user-reviewed tool revisions for one background job.
// No credentials for Breeze, its model provider or its connectors are needed.
type Reads struct {
	Manager *connectors.Manager
	IDs     []string
}
type jobReadsKey struct{}
type jobServer struct {
	ctx          context.Context
	secret, host string
	reads        Reads
	tools        map[string]connectors.Tool
}

var unsafeTool = regexp.MustCompile("[^A-Za-z0-9_-]")

func newJobServer(ctx context.Context, r Reads, host string) (*jobServer, error) {
	selected, err := r.Manager.Resolve(r.IDs)
	if err != nil {
		return nil, err
	}
	s := &jobServer{ctx: ctx, secret: rand.Text(), host: host, reads: r, tools: map[string]connectors.Tool{}}
	for i, t := range selected {
		if !t.ReadOnly {
			return nil, errors.New("only approved reads can be shared with a worker")
		}
		name := unsafeTool.ReplaceAllString(strings.TrimPrefix(t.Server, "@")+"_"+t.Name, "_")
		s.tools[fmt.Sprintf("read%d_%.35s", i+1, name)] = t
	}
	return s, nil
}

func (s *jobServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Host != s.host || r.URL.Path != "/mcp" || r.Header.Get("Origin") != "" || s.ctx.Err() != nil || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+s.secret)) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		w.WriteHeader(405)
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
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10)).Decode(&req) != nil || req.JSONRPC != "2.0" {
		http.Error(w, "invalid request", 400)
		return
	}
	if len(req.ID) == 0 {
		w.WriteHeader(202)
		return
	}
	reply := map[string]any{"jsonrpc": "2.0", "id": req.ID}
	switch req.Method {
	case "initialize":
		version := "2025-06-18"
		if req.Params.ProtocolVersion == "2025-11-25" || req.Params.ProtocolVersion == "2025-03-26" {
			version = req.Params.ProtocolVersion
		}
		reply["result"] = map[string]any{"protocolVersion": version, "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]string{"name": "breeze", "version": "1"}}
	case "ping":
		reply["result"] = map[string]any{}
	case "tools/list":
		defs := []any{}
		for name, t := range s.tools {
			defs = append(defs, map[string]any{"name": name, "description": t.Name + ". " + t.Description, "inputSchema": t.Schema, "annotations": map[string]bool{"readOnlyHint": true}})
		}
		reply["result"] = map[string]any{"tools": defs}
	case "tools/call":
		t, ok := s.tools[req.Params.Name]
		if !ok {
			reply["error"] = map[string]any{"code": -32602, "message": "Tool not granted"}
			break
		}
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		stop := context.AfterFunc(s.ctx, cancel)
		defer stop()
		input := string(req.Params.Arguments)
		if input == "" {
			input = "{}"
		}
		result, err := s.reads.Manager.Read(ctx, t.ID, input)
		if err != nil {
			result = "Read failed or access was revoked. Report the missing source."
		}
		reply["result"] = map[string]any{"isError": err != nil, "content": []any{map[string]string{"type": "text", "text": result}}}
	default:
		reply["error"] = map[string]any{"code": -32601, "message": "Method not found"}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(reply)
}

const jobToken = "BREEZE_JOB_READ_TOKEN"

// The worker gets a per-job bearer, never the daemon token. Keep it out of
// process arguments, prompts and global CLI configuration.
func (s *jobServer) configure(cmd *exec.Cmd) (func(), error) {
	endpoint := "http://" + s.host + "/mcp"
	switch filepath.Base(cmd.Path) {
	case "claude":
		dir, err := os.MkdirTemp("", "breeze-reads-")
		if err != nil {
			return nil, err
		}
		cleanup := func() { _ = os.RemoveAll(dir) }
		path := filepath.Join(dir, "mcp.json")
		data, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"breeze": map[string]any{"type": "http", "url": endpoint, "headers": map[string]string{"Authorization": "Bearer " + s.secret}}}})
		if err = os.WriteFile(path, data, 0600); err != nil {
			cleanup()
			return nil, err
		}
		var allowed []string
		for name := range s.tools {
			allowed = append(allowed, "mcp__breeze__"+name)
		}
		slices.Sort(allowed)
		cmd.Args = append(cmd.Args, "--strict-mcp-config", "--mcp-config", path)
		if i := slices.Index(cmd.Args, "--allowedTools"); i >= 0 {
			cmd.Args[i+1] += "," + strings.Join(allowed, ",")
		} else {
			cmd.Args = append(cmd.Args, "--allowedTools", strings.Join(allowed, ","))
		}
		return cleanup, nil
	case "codex":
		cmd.Env = append(cmd.Env, jobToken+"="+s.secret)
		cmd.Args = append(cmd.Args, "-c", fmt.Sprintf(`mcp_servers.breeze={url=%q,bearer_token_env_var=%q,default_tools_approval_mode="writes",required=true}`, endpoint, jobToken))
		return func() {}, nil
	}
	return nil, errors.New("this CLI has no Breeze tool adapter")
}

func startJobServer(ctx context.Context, reads Reads, cmd *exec.Cmd) (string, func(), error) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", nil, errors.New("could not start the local job tool server")
	}
	s, err := newJobServer(ctx, reads, l.Addr().String())
	if err != nil {
		l.Close()
		return "", nil, err
	}
	cleanup, err := s.configure(cmd)
	if err != nil {
		l.Close()
		return "", nil, err
	}
	server := &http.Server{Handler: s, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second}
	go func() { _ = server.Serve(l) }()
	stop := context.AfterFunc(ctx, func() { _ = server.Close() })
	return s.secret, func() { stop(); _ = server.Close(); cleanup() }, nil
}
