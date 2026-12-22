package server_test

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestVoiceTranscribe(t *testing.T) {
	var gotAuth, gotModel, gotFile string
	stt := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" {
			http.Error(w, "bad path", 404)
			return
		}
		gotAuth = r.Header.Get("Authorization")
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		gotModel = r.FormValue("model")
		f, hdr, err := r.FormFile("file")
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		defer f.Close()
		b, _ := io.ReadAll(f)
		gotFile = hdr.Filename + ":" + string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"text":"Check my calendar tomorrow morning"}`))
	}))
	defer stt.Close()

	e := newEnv(t)
	// Unconfigured returns 400.
	resp := e.do(t, http.MethodPost, "/api/voice/transcribe", map[string]any{})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 when unconfigured, got %d", resp.StatusCode)
	}

	// Configure STT endpoint (without secret so no keyring needed).
	resp = e.do(t, http.MethodPost, "/api/settings", map[string]any{
		"voice": map[string]any{
			"stt_base_url": stt.URL,
			"stt_model":    "base.en",
			"auto_send":    true,
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save voice settings: %d", resp.StatusCode)
	}

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, _ := mw.CreateFormFile("file", "clip.webm")
	_, _ = part.Write([]byte("fake-audio-bytes"))
	_ = mw.Close()

	req, _ := http.NewRequest(http.MethodPost, e.ts.URL+"/api/voice/transcribe", &body)
	req.Header.Set("Authorization", "Bearer "+testToken)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(res.Body)
		t.Fatalf("transcribe failed: %d %s", res.StatusCode, raw)
	}
	var out struct {
		OK   bool   `json:"ok"`
		Text string `json:"text"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if !out.OK || out.Text != "Check my calendar tomorrow morning" {
		t.Fatalf("unexpected transcript: %+v", out)
	}
	if gotModel != "base.en" || gotFile != "clip.webm:fake-audio-bytes" || gotAuth != "" {
		t.Fatalf("unexpected upstream request: model=%q file=%q auth=%q", gotModel, gotFile, gotAuth)
	}
	if !e.state(t).Settings.Voice.AutoSend || !strings.HasPrefix(e.state(t).Settings.Voice.STTBaseURL, "http://") {
		t.Fatalf("voice settings not reflected in state: %+v", e.state(t).Settings.Voice)
	}
}
