package connectors

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
)

// Only UI snapshots and transcript labels use this cache. Agent grants and dispatch
// still read the current files. Never cache OAuth credentials here.
type snapshotCache struct {
	files     []os.FileInfo
	directory []Connection
	servers   []Server
	legacy    []Info
}

func (c *snapshotCache) matches(files []os.FileInfo) bool {
	return c != nil && slices.EqualFunc(c.files, files, func(a, b os.FileInfo) bool {
		if a == nil || b == nil {
			return a == b
		}
		return a.Mode() == b.Mode() && a.Size() == b.Size() && a.ModTime() == b.ModTime() && os.SameFile(a, b)
	})
}

func (m *Manager) Snapshot() ([]Connection, []Server, []Info, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var files []os.FileInfo
	for _, name := range []string{"connections.json", "oauth-clients.json", "connectors.json", "mcp-tools.json"} {
		info, err := os.Lstat(filepath.Join(m.dir, name))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, nil, nil, "cannot inspect " + name
		}
		files = append(files, info)
	}
	if !m.snapshot.matches(files) {
		db, err := m.read()
		if err != nil {
			return nil, nil, nil, err.Error()
		}
		base := m.directory(db)
		legacy, problem := List(m.dir)
		servers, err := Catalog(m.dir)
		if err != nil {
			return m.liveDirectory(base), nil, legacy, err.Error()
		}
		if problem != "" {
			return m.liveDirectory(base), nil, nil, problem
		}
		m.snapshot = &snapshotCache{files, base, m.withRemote(servers, db), legacy}
	}
	c := m.snapshot
	servers := slices.Clone(c.servers)
	for i, s := range servers {
		servers[i].Tools = slices.Clone(s.Tools)
		for j := range servers[i].Tools {
			servers[i].Tools[j].Schema = nil
		}
	}
	return m.liveDirectory(c.directory), servers, slices.Clone(c.legacy), ""
}
