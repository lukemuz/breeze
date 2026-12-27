package server_test

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/lukemuz/breeze/internal/engine"
	"github.com/lukemuz/breeze/internal/projects"
	"github.com/lukemuz/breeze/internal/server"
)

func TestFolderFileEndpoints(t *testing.T) {
	e, err := engine.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "TODO.md"), []byte("- [ ] Ship\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SaveFolder(projects.Project{Name: "repo", Title: "Repo", Root: root}, true); err != nil {
		t.Fatal(err)
	}
	srv, err := server.New(e, server.Options{Token: testToken})
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, path, body string, want int, dest any) {
		t.Helper()
		r := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		r.Header.Set("Authorization", "Bearer "+testToken)
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s -> %d: %s", method, path, w.Code, w.Body.String())
		}
		if dest != nil {
			if err := json.Unmarshal(w.Body.Bytes(), dest); err != nil {
				t.Fatal(err)
			}
		}
	}

	var list struct {
		Files []string `json:"files"`
	}
	call("GET", "/api/folder/files?folder=repo", "", 200, &list)
	if len(list.Files) != 1 || list.Files[0] != "TODO.md" {
		t.Fatalf("unexpected files: %+v", list)
	}

	var prev engine.Preview
	call("GET", "/api/folder/preview?folder=repo&path=TODO.md", "", 200, &prev)
	if len(prev.Tasks) != 1 || prev.Tasks[0].Done {
		t.Fatalf("expected unchecked task: %+v", prev)
	}

	// Toggle task over HTTP.
	body, _ := json.Marshal(map[string]any{"folder": "repo", "path": "TODO.md", "revision": prev.Revision, "line": 0, "done": true})
	var next engine.Preview
	call("POST", "/api/folder/file", string(body), 200, &next)
	if len(next.Tasks) != 1 || !next.Tasks[0].Done {
		t.Fatalf("task not toggled: %+v", next)
	}

	// Stale revision returns 409 Conflict.
	stale, _ := json.Marshal(map[string]any{"folder": "repo", "path": "TODO.md", "revision": prev.Revision, "text": "clash"})
	call("POST", "/api/folder/file", string(stale), 409, nil)

	// Fresh revision saves directly.
	fresh, _ := json.Marshal(map[string]any{"folder": "repo", "path": "TODO.md", "revision": next.Revision, "text": "- [x] Shipped\n"})
	call("POST", "/api/folder/file", string(fresh), 200, &next)
	if next.Text != "- [x] Shipped\n" {
		t.Fatalf("unexpected saved text: %+v", next)
	}
}
