package connectors

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/lukemuz/breeze/internal/localfile"
)

// A catalog contains descriptions and schemas, never command lines. Discovery
// starts a trusted executable, so it requires an explicit Settings action.
type Server struct {
	Remote      bool   `json:"remote,omitempty"`
	ID          string `json:"id"`
	Description string `json:"description"`
	Revision    string `json:"revision"`
	Tools       []Tool `json:"tools"`
}
type Tool struct {
	remote      *Manager
	Account     string          `json:"account,omitempty"`
	ID          string          `json:"id"`
	Server      string          `json:"server"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	ReadOnly    bool            `json:"read_only"`
	Schema      json.RawMessage `json:"-"`
}
type definition struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Schema      json.RawMessage `json:"inputSchema"`
}
type snapshot struct {
	Revision    string       `json:"revision"`
	Generation  string       `json:"generation"`
	Definitions []definition `json:"tools"`
}

var catalogLock sync.Mutex
var unsafeAlias = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

func bind(c Connector, generation string, d definition) Tool {
	// Aliases bind both grants and approvals to the local server configuration
	// and the exact advertised tool. A revoked grant cannot revive on reconnect.
	raw, _ := json.Marshal([]any{generation, c.Revision(), d})
	prefix := unsafeAlias.ReplaceAllString(c.ID+"_"+d.Name, "_")
	digest := sha256.Sum256(raw)
	id := fmt.Sprintf("mcp_%.39s_%x", prefix, digest[:10])
	return Tool{ID: id, Server: c.ID, Name: d.Name, Description: d.Description, ReadOnly: slices.Contains(c.ReadOnly, d.Name), Schema: d.Schema}
}
func index(dir string) (map[string]snapshot, error) {
	m := map[string]snapshot{}
	err := localfile.Read(filepath.Join(dir, "mcp-tools.json"), &m)
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil || m == nil {
		return nil, errors.New("cannot read mcp-tools.json")
	}
	return m, nil
}

func Catalog(dir string) ([]Server, error) {
	catalogLock.Lock()
	defer catalogLock.Unlock()
	cfg, err := load(dir)
	if err != nil {
		return nil, err
	}
	cached, err := index(dir)
	if err != nil {
		return nil, err
	}
	list := []Server{}
	for _, c := range cfg {
		if c.Tool != "" {
			continue
		}
		server := Server{ID: c.ID, Description: c.Description, Revision: c.Revision(), Tools: []Tool{}}
		if s := cached[c.ID]; s.Revision == server.Revision && s.Generation != "" {
			for _, d := range s.Definitions {
				server.Tools = append(server.Tools, bind(c, s.Generation, d))
			}
		}
		list = append(list, server)
	}
	return list, nil
}
func find(dir, id, revision string) (Connector, error) {
	items, err := load(dir)
	if err != nil {
		return Connector{}, err
	}
	for _, c := range items {
		if c.ID == id && c.Tool == "" && c.Revision() == revision {
			return c, nil
		}
	}
	return Connector{}, errors.New("MCP configuration changed. Reload Settings")
}
func listTools(rpc request) ([]definition, error) {
	var entries []definition
	names := map[string]bool{}
	params := map[string]string{}
	for page := 0; page < 16; page++ {
		raw, err := rpc(2+page, "tools/list", params)
		if err != nil {
			return nil, err
		}
		var result struct {
			Tools      []definition
			NextCursor string
		}
		if json.Unmarshal(raw, &result) != nil || result.Tools == nil {
			return nil, errors.New("invalid MCP tool list")
		}
		for _, d := range result.Tools {
			var schema struct{ Type string }
			if !validName.MatchString(d.Name) || names[d.Name] || len(d.Description) > 8000 || len(d.Schema) > 65536 || json.Unmarshal(d.Schema, &schema) != nil || schema.Type != "object" {
				return nil, errors.New("invalid, oversized or duplicate MCP tool")
			}
			names[d.Name] = true
			entries = append(entries, d)
			if len(entries) > 256 {
				return nil, errors.New("MCP server exceeds 256 tools")
			}
		}
		if result.NextCursor == "" {
			return entries, nil
		}
		params["cursor"] = result.NextCursor
	}
	return nil, errors.New("too many MCP catalog pages")
}

// Configure refreshes one server or revokes all its tool grants. Discovery
// must not overwrite a revocation made while the child process was running.
func Configure(ctx context.Context, dir, id, revision string, disconnect bool) error {
	c, err := find(dir, id, revision)
	if err != nil {
		return err
	}
	catalogLock.Lock()
	cached, err := index(dir)
	catalogLock.Unlock()
	if err != nil {
		return err
	}
	old := cached[id]
	next := snapshot{Revision: revision, Generation: old.Generation}
	if !disconnect {
		if old.Generation == "" || old.Revision != revision {
			next.Generation = rand.Text()
		}
		if err = c.exchange(ctx, func(rpc request) error {
			defs, err := listTools(rpc)
			next.Definitions = defs
			return err
		}); err != nil {
			return err
		}
		if len(next.Definitions) == 0 {
			return errors.New("server returned no tools")
		}
	} else {
		next.Generation = rand.Text()
	}
	catalogLock.Lock()
	defer catalogLock.Unlock()
	if _, err = find(dir, id, revision); err != nil {
		return err
	}
	cached, err = index(dir)
	if err != nil {
		return err
	}
	if !disconnect && cached[id].Generation != old.Generation {
		return errors.New("MCP registration changed during discovery")
	}
	cached[id] = next
	return localfile.Save(filepath.Join(dir, "mcp-tools.json"), cached)
}
func Resolve(dir string, ids []string) ([]Tool, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	servers, err := Catalog(dir)
	if err != nil {
		return nil, err
	}
	return selectTools(servers, ids)
}
func selectTools(servers []Server, ids []string) ([]Tool, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if len(ids) > 32 {
		return nil, errors.New("choose at most 32 tools")
	}
	available := map[string]Tool{}
	for _, s := range servers {
		for _, t := range s.Tools {
			available[t.ID] = t
		}
	}
	var selected []Tool
	for _, id := range ids {
		t, ok := available[id]
		if !ok {
			return nil, fmt.Errorf("tool %q unavailable or changed. Review tool access", id)
		}
		delete(available, id)
		selected = append(selected, t)
	}
	return selected, nil
}

func (t Tool) Call(ctx context.Context, dir, input string) (string, error) {
	if t.remote != nil {
		return t.remote.call(ctx, t, input)
	}
	catalogLock.Lock()
	cache, err := index(dir)
	catalogLock.Unlock()
	if err != nil {
		return "", err
	}
	reg := cache[t.Server]
	c, err := find(dir, t.Server, reg.Revision)
	if err != nil {
		return "", err
	}
	valid := func(defs []definition) bool {
		for _, d := range defs {
			if d.Name == t.Name && bind(c, reg.Generation, d).ID == t.ID {
				return true
			}
		}
		return false
	}
	if !valid(reg.Definitions) {
		return "", errors.New("tool is no longer authorized")
	}
	call := c
	call.Tool = t.Name
	return call.invoke(ctx, input, func(rpc request) error {
		defs, err := listTools(rpc)
		if err != nil {
			return err
		}
		if !valid(defs) {
			return errors.New("MCP schema changed. Refresh tools in Settings")
		}
		if _, err := Resolve(dir, []string{t.ID}); err != nil {
			return err
		}
		return ctx.Err()
	})
}
func (t Tool) Label() string {
	server := t.Server
	if p, ok := lookup(strings.TrimPrefix(server, "@")); ok && t.remote != nil {
		server = p.name
	}
	if t.Account != "" {
		server += " (" + t.Account + ")"
	}
	return server + " · " + t.Name
}
