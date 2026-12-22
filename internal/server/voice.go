package server

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const maxVoiceUpload = 10 << 20 // 10 MiB

func (s *Server) handleVoiceTranscribe(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	cfg := s.engine.Settings.Get().Voice
	base := strings.TrimRight(strings.TrimSpace(cfg.STTBaseURL), "/")
	if base == "" {
		writeError(w, http.StatusBadRequest, "configure a speech-to-text endpoint in Settings → Voice")
		return
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		writeError(w, http.StatusBadRequest, "invalid speech-to-text URL in Settings → Voice")
		return
	}
	if err := r.ParseMultipartForm(maxVoiceUpload); err != nil {
		writeError(w, http.StatusBadRequest, "audio upload must be multipart/form-data up to 10 MiB")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "audio file is required")
		return
	}
	defer file.Close()
	audio, err := io.ReadAll(io.LimitReader(file, maxVoiceUpload+1))
	if err != nil || len(audio) == 0 || len(audio) > maxVoiceUpload {
		writeError(w, http.StatusBadRequest, "audio clip must be non-empty and under 10 MiB")
		return
	}

	filename := "recording.webm"
	if header != nil && strings.TrimSpace(header.Filename) != "" {
		filename = header.Filename
	}
	model := strings.TrimSpace(cfg.STTModel)
	if model == "" {
		model = "whisper-1"
	}

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", filename)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not prepare audio upload")
		return
	}
	if _, err := part.Write(audio); err != nil {
		writeError(w, http.StatusInternalServerError, "could not prepare audio upload")
		return
	}
	_ = mw.WriteField("model", model)
	_ = mw.WriteField("response_format", "json")
	if err := mw.Close(); err != nil {
		writeError(w, http.StatusInternalServerError, "could not finalize audio upload")
		return
	}

	endpoint := base + "/v1/audio/transcriptions"
	if strings.HasSuffix(base, "/v1") || strings.HasSuffix(base, "/audio/transcriptions") {
		if strings.HasSuffix(base, "/v1") {
			endpoint = base + "/audio/transcriptions"
		} else {
			endpoint = base
		}
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, endpoint, &body)
	if err != nil {
		writeError(w, http.StatusBadGateway, "could not build transcription request")
		return
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if cfg.STTAPIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.STTAPIKey)
	}
	client := &http.Client{
		Timeout:       60 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		writeError(w, http.StatusBadGateway, "could not reach speech-to-text server: "+err.Error())
		return
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode >= 300 {
		writeError(w, http.StatusBadGateway, "speech-to-text error ("+resp.Status+"): "+strings.TrimSpace(string(raw)))
		return
	}
	var parsed struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parsed) != nil {
		parsed.Text = strings.TrimSpace(string(raw))
	}
	writeOK(w, http.StatusOK, map[string]any{"text": strings.TrimSpace(parsed.Text)})
}
