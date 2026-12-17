package agenda

import (
	"bufio"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/quotedprintable"
	"net/mail"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lukemuz/breeze/internal/briefing"
)

func bounded(r io.Reader, n int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, n+1))
	if int64(len(b)) > n {
		return nil, errors.New("file too large")
	}
	return b, err
}

type Message struct {
	Thread      string    `json:"thread"`
	SetAside    bool      `json:"set_aside,omitempty"`
	ID          string    `json:"id"`
	Subject     string    `json:"subject"`
	From        string    `json:"from"`
	At          time.Time `json:"at"`
	Text        string    `json:"text,omitempty"`
	Promise     bool      `json:"promise,omitempty"`
	mid, parent string
}

func readMessage(f *os.File, selected string) (Message, error) {
	var m Message
	raw, err := mail.ReadMessage(bufio.NewReader(io.LimitReader(f, 1<<20)))
	if err != nil {
		return m, err
	}
	h := raw.Header
	m.mid = strings.TrimSpace(h.Get("Message-ID"))
	if len(m.mid) < 3 || len(m.mid) > 500 || m.mid[0] != '<' || !strings.HasSuffix(m.mid, ">") || strings.ContainsAny(m.mid, " \t\r\n") {
		return m, errors.New("invalid Message-ID")
	}
	addr, err := mail.ParseAddress(h.Get("From"))
	if err != nil {
		return m, err
	}
	m.From = addr.Address
	m.Subject, err = new(mime.WordDecoder).DecodeHeader(h.Get("Subject"))
	if err != nil || len(m.Subject) > 400 || strings.ContainsAny(m.Subject+m.From, "\r\n") {
		return m, errors.New("unsupported subject")
	}
	m.parent = strings.TrimSpace(h.Get("In-Reply-To"))
	m.Thread = briefing.Key(m.mid)
	if m.parent != "" {
		m.Thread = briefing.Key(m.parent)
	}
	if refs := strings.Fields(h.Get("References")); len(refs) > 0 {
		m.Thread = briefing.Key(refs[0])
	}
	m.At, _ = h.Date()
	m.ID = briefing.Key(m.mid, m.From, m.Subject, m.At)
	if selected == m.ID {
		typ, params, _ := mime.ParseMediaType(h.Get("Content-Type"))
		charset := strings.ToLower(params["charset"])
		if typ != "" && typ != "text/plain" || charset != "" && charset != "us-ascii" && charset != "utf-8" {
			m.Text = "Open this format in your mail app."
			return m, nil
		}
		body := raw.Body
		switch strings.ToLower(h.Get("Content-Transfer-Encoding")) {
		case "base64":
			body = base64.NewDecoder(base64.StdEncoding, body)
		case "quoted-printable":
			body = quotedprintable.NewReader(body)
		}
		b, err := bounded(body, 64000)
		if err != nil || !utf8.Valid(b) {
			m.Text = "Open this message in your mail app."
		} else {
			m.Text = string(b)
		}
	}
	for _, term := range []string{"i'll ", "i will ", "we will ", "follow up", "please send", "can you "} {
		if strings.Contains(strings.ToLower(m.Subject+" "+m.Text), term) {
			m.Promise = true
		}
	}
	return m, nil
}

func scanMail(path, selected string) ([]Message, error) {
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	messages := []Message{}
	seen := map[string]bool{}
	skipped := 0
	for _, folder := range []string{"cur", "new"} {
		dir, err := root.Open(folder)
		if err != nil {
			return nil, err
		}
		entries, err := dir.ReadDir(1001)
		dir.Close()
		if err != nil && err != io.EOF {
			return nil, err
		}
		if len(entries) > 1000 {
			return nil, errors.New("choose a dedicated mailbox with up to 1000 files per folder")
		}
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), ".") || !entry.Type().IsRegular() {
				continue
			}
			file, err := root.Open(filepath.Join(folder, entry.Name()))
			if err != nil {
				skipped++
				continue
			}
			msg, err := readMessage(file, selected)
			file.Close()
			if err != nil || seen[msg.mid] {
				skipped++
				continue
			}
			seen[msg.mid] = true
			messages = append(messages, msg)
		}
	}
	sort.Slice(messages, func(i, j int) bool { return messages[i].At.After(messages[j].At) })
	if skipped > 0 {
		return messages, fmt.Errorf("%d unreadable or duplicate messages skipped", skipped)
	}
	return messages, nil
}

// The same message, account and text always produce the same draft identity.
// Read back first, including after Maildir filename or flag changes.
func writeDraft(a account, m Message, text string) (string, error) {
	if !a.Drafts || len(text) > 16000 || strings.TrimSpace(text) == "" {
		return "", errors.New("drafts need a write grant and 1–16000 bytes of text")
	}
	id := "breeze-" + briefing.Key(a.key(), m.ID, text)
	mid := "<" + id + "@breeze.local>"
	drafts := filepath.Join(a.Maildir, ".Drafts")
	for _, sub := range []string{"", "cur", "new", "tmp"} {
		info, err := os.Lstat(filepath.Join(drafts, sub))
		if err != nil || !info.IsDir() {
			return "", errors.New("drafts require local .Drafts/cur, new and tmp directories without symbolic links")
		}
	}
	root, err := os.OpenRoot(drafts)
	if err != nil {
		return "", err
	}
	defer root.Close()
	exists := func() (bool, error) {
		for _, folder := range []string{"cur", "new"} {
			d, err := root.Open(folder)
			if err != nil {
				return false, err
			}
			entries, err := d.ReadDir(1001)
			d.Close()
			if err != nil && err != io.EOF {
				return false, err
			}
			if len(entries) > 1000 {
				return false, errors.New("cannot verify a draft in this large folder")
			}
			for _, entry := range entries {
				if !entry.Type().IsRegular() || strings.HasPrefix(entry.Name(), ".") {
					continue
				}
				f, err := root.Open(filepath.Join(folder, entry.Name()))
				if err != nil {
					return false, err
				}
				raw, err := mail.ReadMessage(io.LimitReader(f, 65536))
				f.Close()
				if err != nil {
					return false, errors.New("unable to verify existing drafts")
				}
				if raw.Header.Get("Message-ID") == mid {
					if raw.Header.Get("In-Reply-To") != m.mid {
						return false, errors.New("existing draft belongs to another thread")
					}
					return true, nil
				}
			}
		}
		return false, nil
	}
	if ok, err := exists(); err != nil || ok {
		return mid, err
	}
	address := func(v string) string { return (&mail.Address{Address: v}).String() }
	subject := mime.QEncoding.Encode("UTF-8", "Re: "+m.Subject)
	body := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")
	data := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMessage-ID: %s\r\nIn-Reply-To: %s\r\nReferences: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n%s\r\n", address(a.Address), address(m.From), subject, time.Now().Format(time.RFC1123Z), mid, m.mid, m.mid, body)
	tmp := filepath.Join(a.Maildir, ".Drafts", "tmp")
	file, err := os.CreateTemp(tmp, "breeze-")
	if err != nil {
		return "", err
	}
	defer os.Remove(file.Name())
	if _, err = file.WriteString(data); err == nil {
		err = file.Sync()
	}
	if e := file.Close(); err == nil {
		err = e
	}
	if err != nil {
		return "", err
	}
	// Publish without replacing anything. Flag D means draft.
	dest := filepath.Join(a.Maildir, ".Drafts", "cur", id+":2,D")
	if err = os.Link(file.Name(), dest); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	if ok, err := exists(); err != nil || !ok {
		return "", errors.New("draft outcome uncertain. Recheck before retrying")
	}
	return mid, nil
}
