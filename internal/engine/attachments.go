package engine

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lukemuz/breeze/internal/chats"
	"github.com/lukemuz/luft"
)

const (
	maxAttachments  = 4
	maxImageBytes   = 4 << 20 // 4 MiB raw
	maxPDFBytes     = 6 << 20 // 6 MiB raw
	maxTextBytes    = 64 * 1024
	attachmentMark  = "[Attached "
	attachmentClose = " (untrusted reference data)]\n"
)

// Attachment is a file, image, or PDF submitted with a chat message.
type Attachment struct {
	Name      string `json:"name"`
	MediaType string `json:"media_type"`
	Data      string `json:"data"`
}

// ChatAttachment is the UI-safe projection rendered inside a chat bubble.
type ChatAttachment struct {
	Name       string `json:"name"`
	MediaType  string `json:"media_type"`
	ImageBlock *int   `json:"image_block,omitempty"`
}

// ChatRequest groups inputs for a chat turn.
type ChatRequest struct {
	Work        *Work
	RequestID   string
	SessionID   string
	Text        string
	Tools       []string
	Attachments []Attachment
	// Retry answers the last user message again and replaces its reply.
	// Model applies to this turn only.
	Retry bool
	// Edit is the ID of an earlier user message that Text replaces.
	Edit  string
	Model ModelChoice
	// Artifact is the slug of the one the user has open beside the chat.
	Artifact string

	wake *wakeRequest
	// task is set when another chat wrote this message.
	task bool
	// waited are queued messages that this turn answers.
	waited []chats.Queued
}

// wakeRequest is a turn Breeze starts itself, to continue in a chat.
type wakeRequest struct {
	follow   chats.Follow
	due, now time.Time
}

func cleanAttachmentName(raw string) string {
	name := filepath.Base(strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/")))
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || r == ']' || r == '[' {
			return -1
		}
		return r
	}, name)
	if len(name) > 120 {
		name = name[:120]
	}
	if name == "" || name == "." || name == "/" {
		return "attachment"
	}
	return name
}

func decodeAttachmentData(data string) ([]byte, string, error) {
	if strings.HasPrefix(data, "data:") {
		meta, payload, ok := strings.Cut(data[5:], ",")
		if !ok {
			return nil, "", errors.New("invalid attachment data URL")
		}
		mt, isB64 := strings.CutSuffix(meta, ";base64")
		if !isB64 {
			return nil, "", errors.New("attachments must be base64-encoded")
		}
		b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(payload))
		return b, strings.ToLower(strings.TrimSpace(mt)), err
	}
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(data))
	return b, "", err
}

func isAllowedImage(mt string) bool {
	switch mt {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
		return true
	}
	return false
}

func isTextAttachment(mt, name string) bool {
	if strings.HasPrefix(mt, "text/") || mt == "application/json" || mt == "application/xml" {
		return true
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".txt", ".md", ".markdown", ".csv", ".tsv", ".json", ".yaml", ".yml", ".xml", ".log", ".ics", ".go", ".ts", ".tsx", ".js", ".py", ".rs", ".html", ".css", ".sql", ".sh":
		return true
	}
	return false
}

func extractPDFText(ctx context.Context, raw []byte) (string, error) {
	if !bytes.HasPrefix(raw, []byte("%PDF-")) {
		return "", errors.New("file does not appear to be a valid PDF")
	}
	bin, err := exec.LookPath("pdftotext")
	if err != nil {
		return "", errors.New("PDF text extraction requires pdftotext (or paste a screenshot of the page)")
	}
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, bin, "-layout", "-", "-")
	cmd.Stdin = bytes.NewReader(raw)
	var out bytes.Buffer
	cmd.Stdout = &limitedWriter{w: &out, max: maxTextBytes + 1}
	if err := cmd.Run(); err != nil {
		return "", errors.New("could not read PDF text (scanned PDFs can be pasted as screenshots)")
	}
	text := strings.TrimSpace(out.String())
	if text == "" {
		return "", errors.New("no selectable text found in PDF (paste a screenshot of the page instead)")
	}
	if len(text) > maxTextBytes {
		text = text[:maxTextBytes] + "\n...(truncated)"
	}
	return text, nil
}

type limitedWriter struct {
	w   io.Writer
	n   int
	max int
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	if l.n >= l.max {
		return len(p), nil
	}
	take := min(len(p), l.max-l.n)
	n, err := l.w.Write(p[:take])
	l.n += n
	if err != nil {
		return n, err
	}
	return len(p), nil
}

func buildUserMessage(ctx context.Context, text string, attachments []Attachment) (luft.Message, error) {
	if len(attachments) > maxAttachments {
		return luft.Message{}, fmt.Errorf("attach at most %d files per message", maxAttachments)
	}
	text = strings.TrimSpace(text)
	if text == "" && len(attachments) == 0 {
		return luft.Message{}, errors.New("message cannot be empty")
	}
	var blocks []luft.ContentBlock
	if text != "" {
		blocks = append(blocks, luft.ContentBlock{Type: luft.TypeText, Text: text})
	} else {
		blocks = append(blocks, luft.ContentBlock{Type: luft.TypeText, Text: "Please review the attached file(s)."})
	}
	for _, att := range attachments {
		name := cleanAttachmentName(att.Name)
		mt := strings.ToLower(strings.TrimSpace(att.MediaType))
		if semi, _, ok := strings.Cut(mt, ";"); ok {
			mt = strings.TrimSpace(semi)
		}
		if isAllowedImage(mt) || strings.HasPrefix(att.Data, "data:image/") {
			raw, urlMT, err := decodeAttachmentData(att.Data)
			if err != nil || len(raw) == 0 {
				return luft.Message{}, fmt.Errorf("invalid image attachment %q", name)
			}
			if len(raw) > maxImageBytes {
				return luft.Message{}, fmt.Errorf("image %q exceeds 4 MiB limit", name)
			}
			if mt == "" {
				mt = urlMT
			}
			detected := http.DetectContentType(raw)
			if !strings.HasPrefix(detected, "image/") {
				return luft.Message{}, fmt.Errorf("attachment %q is not a supported image", name)
			}
			if !isAllowedImage(mt) {
				mt = detected
			}
			if !isAllowedImage(mt) {
				return luft.Message{}, fmt.Errorf("unsupported image format %q (use PNG, JPEG, WebP or GIF)", mt)
			}
			src := "data:" + mt + ";base64," + base64.StdEncoding.EncodeToString(raw)
			blocks = append(blocks, luft.ContentBlock{
				Type:      luft.TypeImage,
				Source:    src,
				MediaType: mt,
			})
			continue
		}
		if mt == "application/pdf" || strings.HasSuffix(strings.ToLower(name), ".pdf") {
			raw, _, err := decodeAttachmentData(att.Data)
			if err != nil || len(raw) == 0 {
				return luft.Message{}, fmt.Errorf("invalid PDF attachment %q", name)
			}
			if len(raw) > maxPDFBytes {
				return luft.Message{}, fmt.Errorf("PDF %q exceeds 6 MiB limit", name)
			}
			extracted, err := extractPDFText(ctx, raw)
			if err != nil {
				return luft.Message{}, fmt.Errorf("%s: %w", name, err)
			}
			blocks = append(blocks, luft.ContentBlock{
				Type: luft.TypeText,
				Text: attachmentMark + "PDF: " + name + attachmentClose + extracted,
			})
			continue
		}
		if isTextAttachment(mt, name) {
			var content string
			if strings.HasPrefix(att.Data, "data:") {
				raw, _, err := decodeAttachmentData(att.Data)
				if err != nil || !utf8.Valid(raw) {
					return luft.Message{}, fmt.Errorf("file %q must be valid UTF-8 text", name)
				}
				content = string(raw)
			} else {
				if !utf8.ValidString(att.Data) {
					return luft.Message{}, fmt.Errorf("file %q must be valid UTF-8 text", name)
				}
				content = att.Data
			}
			if len(content) > maxTextBytes {
				content = content[:maxTextBytes] + "\n...(truncated)"
			}
			blocks = append(blocks, luft.ContentBlock{
				Type: luft.TypeText,
				Text: attachmentMark + "file: " + name + attachmentClose + content,
			})
			continue
		}
		return luft.Message{}, fmt.Errorf("unsupported attachment %q (%s); attach PNG/JPEG/WebP/GIF images, PDFs or text/Markdown/CSV/JSON files", name, mt)
	}
	return luft.Message{Role: luft.RoleUser, Content: blocks}, nil
}

// splitUserMessage separates user-visible text from attached files/images so
// chat bubbles show clean chips and thumbnails rather than giant raw dumps.
func splitUserMessage(msg luft.Message) (string, []ChatAttachment) {
	var parts []string
	var atts []ChatAttachment
	for i, b := range msg.Content {
		switch b.Type {
		case luft.TypeImage:
			atts = append(atts, ChatAttachment{
				Name:       "Image",
				MediaType:  b.MediaType,
				ImageBlock: &i,
			})
		case luft.TypeText:
			if strings.HasPrefix(b.Text, attachmentMark) {
				if head, _, ok := strings.Cut(b.Text[len(attachmentMark):], attachmentClose); ok {
					kind, name, _ := strings.Cut(head, ": ")
					mt := "text/plain"
					if kind == "PDF" {
						mt = "application/pdf"
					}
					atts = append(atts, ChatAttachment{Name: name, MediaType: mt})
					continue
				}
			}
			if t := strings.TrimSpace(b.Text); t != "" {
				parts = append(parts, t)
			}
		}
	}
	return strings.Join(parts, "\n\n"), atts
}
