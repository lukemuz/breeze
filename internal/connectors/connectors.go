// Package connectors binds approved remote and local stdio MCP servers to agent tools.
// Executables come exclusively from a local configuration file. Neither
// the API nor the model can install a server or change its command line.
package connectors

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type Info struct {
	ID          string `json:"id"`
	Tool        string `json:"tool"`
	Description string `json:"description"`
}

type Connector struct {
	Info
	Command  string   `json:"command"`
	Args     []string `json:"args"`
	ReadOnly []string `json:"read_only,omitempty"`
}

var validName = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,99}$`)

func load(dir string) ([]Connector, error) {
	path := filepath.Join(dir, "connectors.json")
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || !st.Mode().IsRegular() || st.Size() > 256*1024 {
		return nil, errors.New("check connectors.json permissions and size")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var items []Connector
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&items) != nil || dec.Decode(new(any)) != io.EOF {
		return nil, errors.New("invalid connectors.json")
	}
	seen := map[string]bool{}
	for _, c := range items {
		if seen[c.ID] || !validName.MatchString(c.ID) || (c.Tool != "" && (!validName.MatchString(c.Tool) || len(c.ReadOnly) > 0)) || !filepath.IsAbs(c.Command) || len(c.Description) > 2000 || strings.TrimSpace(c.Description) == "" {
			return nil, errors.New("check connector IDs, tool names, descriptions and absolute command paths")
		}
		for _, tool := range c.ReadOnly {
			if !validName.MatchString(tool) {
				return nil, errors.New("invalid read_only tool name")
			}
		}
		seen[c.ID] = true
	}
	return items, nil
}

func List(dir string) ([]Info, string) {
	items, err := load(dir)
	if err != nil {
		return nil, err.Error()
	}
	out := []Info{}
	for _, c := range items {
		if c.Tool != "" {
			out = append(out, c.Info)
		}
	}
	return out, ""
}
func Get(dir, id string) (Connector, error) {
	items, err := load(dir)
	if err != nil {
		return Connector{}, err
	}
	for _, c := range items {
		if c.ID == id && c.Tool != "" {
			return c, nil
		}
	}
	return Connector{}, errors.New("connector unavailable. Check connectors.json")
}
func (c Connector) Revision() string {
	raw, _ := json.Marshal(c)
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

// Format arguments once. The same object is shown for review and dispatched.
func Arguments(input string) (string, error) {
	var object map[string]any
	dec := json.NewDecoder(strings.NewReader(input))
	dec.UseNumber()
	if len(input) > 48000 || dec.Decode(&object) != nil || object == nil || dec.Decode(new(any)) != io.EOF {
		return "", errors.New("connector arguments must be a JSON object")
	}
	raw, err := json.MarshalIndent(object, "", "  ")
	if err != nil || len(raw) > 48000 {
		return "", errors.New("invalid or oversized arguments")
	}
	return string(raw), nil
}

type request func(int, string, any) (json.RawMessage, error)

// One bounded process per discovery or dispatch. The same process validates
// the advertised schema and executes the call. Reap children on every exit.
func (c Connector) exchange(parent context.Context, use func(request) error) error {
	ctx, cancel := context.WithTimeout(parent, 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.Command, c.Args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	defer func() { _ = stdin.Close(); cancel(); _ = cmd.Wait() }()
	stop := context.AfterFunc(ctx, func() { _ = stdout.Close(); _ = stdin.Close() })
	defer stop()
	scanner := bufio.NewScanner(io.LimitReader(stdout, 2<<20))
	scanner.Buffer(make([]byte, 4096), 1<<20)
	enc := json.NewEncoder(stdin)
	rpc := func(id int, method string, params any) (json.RawMessage, error) {
		req := map[string]any{"jsonrpc": "2.0", "method": method}
		if id != 0 {
			req["id"] = id
		}
		if params != nil {
			req["params"] = params
		}
		if err := enc.Encode(req); err != nil || id == 0 {
			return nil, err
		}
		for scanner.Scan() {
			var reply struct {
				ID     int             `json:"id"`
				Result json.RawMessage `json:"result"`
				Error  *struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if json.Unmarshal(scanner.Bytes(), &reply) != nil || reply.ID != id {
				continue
			}
			if reply.Error != nil {
				return nil, fmt.Errorf("MCP %s failed: %.300s", method, reply.Error.Message)
			}
			if len(reply.Result) == 0 {
				return nil, errors.New("missing MCP result")
			}
			return reply.Result, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("connector closed or reply exceeded limit")
	}
	if _, err = rpc(1, "initialize", map[string]any{"protocolVersion": "2024-11-05", "capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "breezed", "version": "0.1"}}); err != nil {
		return err
	}
	if _, err = rpc(0, "notifications/initialized", nil); err != nil {
		return err
	}
	return use(rpc)
}

func (c Connector) Call(parent context.Context, input string) (string, error) {
	return c.invoke(parent, input, nil)
}

func (c Connector) invoke(parent context.Context, input string, check func(request) error) (string, error) {
	args, err := Arguments(input)
	if err != nil {
		return "", err
	}
	var data json.RawMessage
	err = c.exchange(parent, func(rpc request) error {
		if check != nil {
			if err := check(rpc); err != nil {
				return err
			}
		}
		var err error
		data, err = rpc(100, "tools/call", map[string]any{"name": c.Tool, "arguments": json.RawMessage(args)})
		return err
	})
	if err != nil {
		return "", err
	}
	return resultText(data)
}

func resultText(data json.RawMessage) (string, error) {
	var result struct {
		Content           []struct{ Type, Text string }
		StructuredContent json.RawMessage
		IsError           bool
	}
	if json.Unmarshal(data, &result) != nil || result.Content == nil && len(result.StructuredContent) == 0 {
		return "", errors.New("invalid connector response. Check for effects before retrying")
	}
	var text []string
	for _, block := range result.Content {
		if block.Type == "text" {
			text = append(text, block.Text)
		}
	}
	out := strings.TrimSpace(strings.Join(text, "\n"))
	if out == "" && len(result.StructuredContent) > 0 && string(result.StructuredContent) != "null" {
		out = string(result.StructuredContent)
	}
	if len(out) > 12000 {
		out = out[:12000] + "… (truncated)"
	}
	if result.IsError {
		return "", fmt.Errorf("connector reported an error: %s", out)
	}
	if out == "" {
		return "", errors.New("connector returned no usable text. Verify the outcome before proceeding")
	}
	return out, nil
}
