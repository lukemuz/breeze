package engine

import (
	"encoding/json"
	"github.com/lukemuz/breeze/internal/connectors"
	"github.com/lukemuz/breeze/internal/goals"
	"github.com/lukemuz/breeze/internal/localfile"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInquiryHelper(t *testing.T) {
	path := os.Getenv("BREEZE_TEST_INQUIRY")
	if path == "" {
		return
	}
	in, out := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	for i := 0; i < 3; i++ {
		var msg struct {
			ID     int
			Params struct {
				Arguments struct {
					Operation string
					ID        string `json:"request_id"`
				}
			}
		}
		if in.Decode(&msg) != nil {
			os.Exit(2)
		}
		if i == 0 {
			_ = out.Encode(map[string]any{"id": msg.ID, "result": map[string]any{}})
			continue
		}
		if i == 1 {
			continue
		}
		args := msg.Params.Arguments
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if err != nil {
			os.Exit(3)
		}
		_, _ = f.WriteString(args.Operation + "\n")
		f.Close()
		if args.Operation != "status" {
			os.Exit(4)
		}
		data, _ := os.ReadFile(path)
		state := "pending"
		if strings.Count(string(data), "status") >= 2 {
			state = "confirmed"
		}
		body, _ := json.Marshal(map[string]string{"request_id": args.ID, "status": state, "reference": "Q-17"})
		_ = out.Encode(map[string]any{"id": msg.ID, "result": map[string]any{"content": []any{map[string]any{"type": "text", "text": string(body)}}}})
	}
}

func TestInquiryRecovery(t *testing.T) {
	e := newTestEngine(t)
	path := filepath.Join(t.TempDir(), "calls")
	t.Setenv("BREEZE_TEST_INQUIRY", path)
	exe, _ := os.Executable()
	c := connectors.Connector{Info: connectors.Info{ID: "fixture", Tool: "fare_inquiry", Description: "Request availability"}, Command: exe, Args: []string{"-test.run=^TestInquiryHelper$"}}
	if err := localfile.Save(filepath.Join(e.DataDir, "connectors.json"), []connectors.Connector{c}); err != nil {
		t.Fatal(err)
	}
	const url = "https://example.org/travel"
	const body = `{"seller":"Air","variant":"A-B","stock":"in","price":320,"currency":"USD","fees":10,"baggage":"one bag","depart":"2099-06-12T12:00:00Z","arrive":"2099-06-12T13:00:00Z"}`
	site := prices{"/travel": body}
	e.WebTransport = site
	g := runGoal(t, e, goals.Goal{Objective: "Plan trip", Profile: "compare", Tools: []string{"web"}, Comparison: &goals.Comparison{Currency: "USD", Ceiling: 40000, Variant: "A-B", URLs: []string{url}, Earliest: "2099-06-11", Latest: "2099-06-15"}})
	review := func() InquiryCommand {
		cmd := InquiryCommand{Connector: c.ID}
		preview, err := e.Inquire(t.Context(), g.ID, cmd)
		if err != nil {
			t.Fatal(err)
		}
		cmd.Approval = preview.Token
		return cmd
	}
	if _, err := e.Inquire(t.Context(), g.ID, InquiryCommand{Connector: c.ID}); err == nil {
		t.Fatal("new inquiry accepted")
	}
	// An older installation submitted a request and lost the reply.
	_, err := e.Goals.Update(g.ID, func(g *goals.Goal) error {
		g.Inquiry = &goals.Inquiry{ID: "old-request", Connector: c.ID, Revision: c.Revision(), Status: "uncertain"}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"pending", "confirmed"} {
		cmd := review()
		if _, err := e.Inquire(t.Context(), g.ID, cmd); err != nil {
			t.Fatal(err)
		}
		var err error
		e, err = New(e.DataDir, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		e.WebTransport = site
		saved, _ := e.Goals.Get(g.ID)
		if saved.Inquiry == nil || saved.Inquiry.Status != want {
			t.Fatalf("want %s got %+v", want, saved.Inquiry)
		}
		if _, err = e.Inquire(t.Context(), g.ID, cmd); err == nil {
			t.Fatal("reused approval")
		}
	}
	b, _ := os.ReadFile(path)
	if string(b) != "status\nstatus\n" {
		t.Fatalf("duplicate effects: %s", b)
	}
}
