package server_test

import (
	"net/http"
	"testing"
)

func TestModelEndpoints(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "")
	e := newEnv(t)
	for _, c := range []struct {
		method, path string
		body         any
		want         int
	}{
		{"GET", "/api/models", nil, 200},
		{"GET", "/api/chat/commands?session=main", nil, 200},
		{"GET", "/api/chat/commands?session=chat-missing", nil, 404},
		{"POST", "/api/chat/effort", map[string]any{"effort": "high"}, 400},
		{"POST", "/api/chat/retry", map[string]any{"session_id": "main"}, 400},
		{"POST", "/api/chat/model", map[string]any{"provider": "openrouter", "model": "not a model"}, 400},
		{"POST", "/api/chat/model", map[string]any{"session_id": "chat-missing", "provider": "local"}, 404},
		{"POST", "/api/chat/model", map[string]any{"provider": "local"}, 200},
		{"POST", "/api/settings", map[string]any{"favorite_models": []string{"openrouter:a/b"}}, 200},
		{"POST", "/api/settings", map[string]any{"favorite_models": []string{""}}, 400},
	} {
		if res := e.do(t, c.method, c.path, c.body); res.StatusCode != c.want {
			t.Errorf("%s %s %v = %d, want %d", c.method, c.path, c.body, res.StatusCode, c.want)
		}
	}
	st := e.state(t)
	if st.ChatModel.Default || st.ChatModel.Provider != "local" || st.ChatModel.Model == "" || len(st.Settings.FavoriteModels) != 1 {
		t.Fatalf("state %+v %+v", st.ChatModel, st.Settings.FavoriteModels)
	}
	if res := e.do(t, http.MethodPost, "/api/chat/model", map[string]any{"provider": "local", "model": "qwen4-35b-a3b-uncensored"}); res.StatusCode != 200 {
		t.Fatalf("specific local model = %d", res.StatusCode)
	}
	if st = e.state(t); st.ChatModel.Default || st.ChatModel.Provider != "local" || st.ChatModel.Model != "qwen4-35b-a3b-uncensored" {
		t.Fatalf("specific local model state %+v", st.ChatModel)
	}
	if res := e.do(t, http.MethodGet, "/api/models", nil, "Authorization", ""); res.StatusCode != 401 {
		t.Errorf("models without a token = %d", res.StatusCode)
	}
}
