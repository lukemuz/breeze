package server_test

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"testing"

	"github.com/lukemuz/breeze/internal/engine"
)

func TestChatImageDelivery(t *testing.T) {
	e := newEnv(t)
	img := image.NewRGBA(image.Rect(0, 0, 896, 512))
	for y := 0; y < 512; y++ {
		for x := 0; x < 896; x++ {
			img.SetRGBA(x, y, color.RGBA{uint8(x * y), uint8(x ^ y), uint8(x + y), 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	encoded := base64.StdEncoding.EncodeToString(buf.Bytes())
	resp := e.do(t, "POST", "/api/chat", map[string]any{
		"message": "inspect", "sync": true, "attachments": []engine.Attachment{
			{Name: "note.txt", MediaType: "text/plain", Data: "keep this private"},
			{Name: "a.png", MediaType: "image/png", Data: encoded},
		},
	})
	if resp.StatusCode != 200 {
		t.Fatal(resp.Status)
	}
	read := func(r *http.Response) []byte {
		t.Helper()
		b, err := io.ReadAll(r.Body)
		if err != nil || r.StatusCode != 200 {
			t.Fatalf("%s %v", r.Status, err)
		}
		return b
	}
	for range 2 {
		state := read(e.do(t, "GET", "/api/state", nil))
		if bytes.Contains(state, []byte("base64")) || !bytes.Contains(state, []byte(`"image_block":2`)) || len(state) > 20000 {
			t.Fatalf("invalid state projection (%d bytes)", len(state))
		}
	}
	id := e.state(t).Messages[0].ID
	base := "/api/chat/images/" + id + "/"
	for _, path := range []string{base + "2", base + "2?thumbnail=1"} {
		if r := e.do(t, "GET", path, nil, "Authorization", ""); r.StatusCode != 401 {
			t.Fatalf("unauthenticated %s: %s", path, r.Status)
		}
	}
	for _, block := range []string{"0", "1", "3", "-1", "abc"} {
		if r := e.do(t, "GET", base+block, nil); r.StatusCode != 404 {
			t.Fatalf("non-image %s: %s", block, r.Status)
		}
	}
	path := base + "2?thumbnail=1"
	r := e.do(t, "GET", path, nil)
	preview := read(r)
	cfg, _, err := image.DecodeConfig(bytes.NewReader(preview))
	if err != nil || cfg.Width != 448 || cfg.Height != 256 || len(preview) >= buf.Len() {
		t.Fatalf("preview %v, %d bytes: %v", cfg, len(preview), err)
	}
	if r.Header.Get("Cache-Control") != "private, no-store" || r.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatal(r.Header)
	}
	if cached, err := e.eng.Chats.Thumbnail(t.Context(), id, 2); err != nil || !bytes.Equal(preview, cached) {
		t.Fatal("preview was not cached", err)
	}
	if !bytes.Equal(read(e.do(t, "GET", path, nil)), preview) {
		t.Fatal("cached thumbnail changed")
	}
	if !bytes.Equal(read(e.do(t, "GET", base+"2", nil)), buf.Bytes()) {
		t.Fatal("original changed")
	}
}
