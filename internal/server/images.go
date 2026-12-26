package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"net/http"
	"strconv"
	"strings"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// Bound decoded memory when opening a long conversation with many pictures.
var resizing = make(chan struct{}, 2)

func (s *Server) handleChatImage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	ctx := r.Context()
	id := r.PathValue("message")
	block, err := strconv.Atoi(r.PathValue("block"))
	if err != nil || block < 0 {
		http.NotFound(w, r)
		return
	}
	data := s.chatImage(ctx, id, block, r.URL.Query().Get("thumbnail") == "1")
	kind := http.DetectContentType(data)
	switch kind {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
		w.Header().Set("Content-Type", kind)
		_, _ = w.Write(data)
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) chatImage(ctx context.Context, id string, block int, preview bool) []byte {
	store := s.engine.Chats
	if preview {
		if data, err := store.Thumbnail(ctx, id, block); err == nil {
			return data
		}
		select {
		case resizing <- struct{}{}:
			defer func() { <-resizing }()
		case <-ctx.Done():
			return nil
		}
	}
	source, err := store.ImageSource(ctx, id, block)
	header, payload, ok := strings.Cut(source, ",")
	if err != nil || !ok || !strings.HasPrefix(header, "data:image/") || !strings.HasSuffix(header, ";base64") {
		return nil
	}
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return nil
	}
	if preview {
		if thumb := thumbnail(data); thumb != nil {
			store.CacheThumbnail(ctx, id, block, thumb)
			data = thumb
		}
	}
	return data
}

// Keep the original if resizing would lose animation, exceed the decode
// budget, or cost more bytes. The browser can still display it directly.
func thumbnail(data []byte) []byte {
	const edge = 448
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || format == "gif" || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > (16<<20)/cfg.Height {
		return nil
	}
	longest := max(cfg.Width, cfg.Height)
	if longest <= edge {
		return nil
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	// Transparent PNGs need lossless compression. Limit them to the displayed
	// size so that even noisy data fits in about 200 KiB.
	size := edge
	if opacity, ok := src.(interface{ Opaque() bool }); ok && !opacity.Opaque() {
		size = edge / 2
	}
	dst := image.NewRGBA(image.Rect(0, 0, max(1, cfg.Width*size/longest), max(1, cfg.Height*size/longest)))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	var buf bytes.Buffer
	if dst.Opaque() {
		err = jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 85})
	} else {
		err = png.Encode(&buf, dst)
	}
	if err != nil || buf.Len() >= len(data) {
		return nil
	}
	return buf.Bytes()
}
