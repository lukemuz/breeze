package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lukemuz/breeze/internal/chats"
	"github.com/lukemuz/breeze/internal/config"
	"github.com/lukemuz/luft"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

const catalogJSON = `{"data":[
{"id":"anthropic/claude-x","name":"Anthropic: Claude X","created":2,"context_length":1000000,"architecture":{"input_modalities":["text","image"],"output_modalities":["text"]},"pricing":{"prompt":"0.000004","completion":"0.00002"},"supported_parameters":["tools"]},
{"id":"small/text-only","name":"Small","context_length":32000,"architecture":{"input_modalities":["text"],"output_modalities":["text"]},"pricing":{"prompt":"-1","completion":"0"},"supported_parameters":["tools"]},
{"id":"plain/no-tools","name":"No tools","context_length":8000,"architecture":{"input_modalities":["text"],"output_modalities":["text"]},"supported_parameters":[]},
{"id":"art/pictures","name":"Pictures","architecture":{"output_modalities":["image"]},"supported_parameters":["tools"]},
{"id":"../../etc","name":"Bad","architecture":{"output_modalities":["text"]},"supported_parameters":["tools"]}]}`

// replyProvider keeps every request and answers with queued text.
// sentText is every word a model received apart from its tools.
func sentText(r luft.ProviderRequest) string {
	text := r.System
	for _, m := range r.Messages {
		text += "\n" + luft.TextContent(m)
	}
	return text
}

type replyProvider struct {
	mu      sync.Mutex
	seen    []luft.ProviderRequest
	replies []string
	err     error
}

func (p *replyProvider) Call(_ context.Context, r luft.ProviderRequest) (luft.ProviderResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	r.Messages = append([]luft.Message(nil), r.Messages...)
	p.seen = append(p.seen, r)
	if p.err != nil {
		return luft.ProviderResponse{}, p.err
	}
	text := fmt.Sprintf("reply %d", len(p.seen))
	if len(p.replies) > 0 {
		text, p.replies = p.replies[0], p.replies[1:]
	}
	return luft.ProviderResponse{Content: []luft.ContentBlock{{Type: luft.TypeText, Text: text}}, StopReason: "end_turn"}, nil
}
func (p *replyProvider) Stream(ctx context.Context, r luft.ProviderRequest, _ func(luft.ContentBlock)) (luft.ProviderResponse, error) {
	return p.Call(ctx, r)
}

func withCatalog(t *testing.T, e *Engine) *int {
	t.Helper()
	calls := 0
	e.WebTransport = roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != openRouterModels || r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected catalog request %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(catalogJSON))}, nil
	})
	if _, err := e.Settings.Update(func(s *config.Settings) {
		s.Provider = config.ProviderOpenRouter
		s.OpenRouterModel = "anthropic/claude-x"
	}); err != nil {
		t.Fatal(err)
	}
	return &calls
}

func TestModelCatalog(t *testing.T) {
	e := newTestEngine(t)
	calls := withCatalog(t, e)
	t.Setenv("OPENROUTER_API_KEY", "")
	if list, err := e.Models(t.Context()); err != nil || *calls != 0 || len(list) != 1 || list[0].Provider != config.ProviderLocal {
		t.Fatalf("without a key only the local model is usable: %+v %v", list, err)
	}
	t.Setenv("OPENROUTER_API_KEY", "key")
	for range 2 {
		list, err := e.Models(t.Context())
		if err != nil || len(list) != 3 {
			t.Fatalf("models %+v %v", list, err)
		}
		if m := list[1]; m.Model != "anthropic/claude-x" || m.InputPrice != 4 || m.OutputPrice != 20 || !m.Images || m.Context != 1000000 {
			t.Fatalf("wrong option %+v", m)
		}
		if m := list[2]; m.InputPrice != 0 || m.Images {
			t.Fatalf("wrong option %+v", m)
		}
	}
	if *calls != 1 {
		t.Fatalf("catalog not cached: %d requests", *calls)
	}
	for model, want := range map[string]int{"anthropic/claude-x": 200_000, "small/text-only": 11_808, "plain/no-tools": 8_000, "not/listed": 64_000} {
		if got, _ := e.chatLimit(t.Context(), config.Settings{Provider: config.ProviderOpenRouter, OpenRouterModel: model}); got != want {
			t.Errorf("%s limit %d, want %d", model, got, want)
		}
	}
}

func TestChatModelIsPerChat(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "key")
	e := newTestEngine(t)
	withCatalog(t, e)
	p := &replyProvider{}
	e.SetCustomProvider(p)
	ctx := t.Context()
	other, err := e.CreateThread(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	small := ModelChoice{Provider: config.ProviderOpenRouter, Model: "small/text-only"}
	if err := e.SetChatModel(ctx, other.ID, small); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []ModelChoice{{Provider: "mock"}, {Provider: "openrouter", Model: "../x"}, {Provider: "chatgpt", Model: "gpt"}} {
		if err := e.SetChatModel(ctx, other.ID, bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	if m := e.ChatModel(ctx, MainSession); !m.Default || m.Model != "anthropic/claude-x" {
		t.Fatalf("main chat changed %+v", m)
	}
	if _, err := e.SendMessage(ctx, other.ID, "hello"); err != nil {
		t.Fatal(err)
	}
	msgs, _, _, _ := e.Messages(ctx, other.ID)
	if len(msgs) != 2 || msgs[1].Model == nil || *msgs[1].Model != small {
		t.Fatalf("reply not labeled %+v", msgs)
	}
	if e.Settings.Get().OpenRouterModel != "anthropic/claude-x" {
		t.Fatal("chat choice leaked into settings")
	}
	if err := e.SetChatModel(ctx, other.ID, ModelChoice{}); err != nil {
		t.Fatal(err)
	}
	if m := e.ChatModel(ctx, other.ID); !m.Default {
		t.Fatalf("default not restored %+v", m)
	}
}

func TestRetryKeepsTheOldReply(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "key")
	e := newTestEngine(t)
	withCatalog(t, e)
	p := &replyProvider{}
	e.SetCustomProvider(p)
	ctx := t.Context()
	retry := func(m ModelChoice) error {
		_, err := e.SendChatRequest(ctx, ChatRequest{SessionID: MainSession, Retry: true, Model: m})
		return err
	}
	if err := retry(ModelChoice{}); !errors.Is(err, ErrRetry) {
		t.Fatal("retried an empty chat", err)
	}
	for _, text := range []string{"first", "second"} {
		if _, err := e.SendMessage(ctx, MainSession, text); err != nil {
			t.Fatal(err)
		}
	}
	small := ModelChoice{Provider: config.ProviderOpenRouter, Model: "small/text-only"}
	if err := retry(small); err != nil {
		t.Fatal(err)
	}
	last := p.seen[len(p.seen)-1].Messages
	if len(last) != 3 || luft.TextContent(last[2]) != "second" {
		t.Fatalf("the old reply reached the model %+v", last)
	}
	check := func(body string, versions, current int) []ChatMessage {
		t.Helper()
		msgs, _, _, _ := e.Messages(ctx, MainSession)
		if len(msgs) != 4 || msgs[2].Body != "second" || msgs[3].Body != body || msgs[0].Replies != nil || msgs[2].Versions != nil {
			t.Fatalf("messages %+v", msgs)
		}
		if v := msgs[2].Replies; v == nil || len(v.IDs) != versions || v.Current != current {
			t.Fatalf("replies %+v", v)
		}
		return msgs
	}
	msgs := check("reply 3", 2, 1)
	if *msgs[3].Model != small || !e.ChatModel(ctx, MainSession).Default {
		t.Fatalf("a one-off model was mislabeled or kept %+v", msgs[3])
	}
	if err := e.ShowVersion(ctx, MainSession, msgs[2].Replies.IDs[0]); err != nil {
		t.Fatal(err)
	}
	if msgs = check("reply 2", 2, 0); msgs[3].Model.Model != "anthropic/claude-x" {
		t.Fatalf("wrong model %+v", msgs[3])
	}
	// A failed retry leaves the current answer alone.
	p.err = errors.New("offline")
	if err := retry(ModelChoice{}); err == nil {
		t.Fatal("expected failure")
	}
	check("reply 2", 2, 0)
	// A message that never got a reply can be retried.
	if _, err := e.SendMessage(ctx, MainSession, "third"); err == nil {
		t.Fatal("expected failure")
	}
	p.err = nil
	if err := retry(ModelChoice{}); err != nil {
		t.Fatal(err)
	}
	msgs, _, _, _ = e.Messages(ctx, MainSession)
	if len(msgs) != 6 || msgs[4].Body != "third" || !strings.HasPrefix(msgs[5].Body, "reply") || msgs[4].Replies != nil {
		t.Fatalf("stranded message %+v", msgs)
	}
	// Archiving and restoring keeps labels and earlier answers.
	if err := e.ArchiveThread(ctx, MainSession); err != nil {
		t.Fatal(err)
	}
	all, _ := e.Archives(ctx, "")
	back, err := e.RestoreThread(ctx, all[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	msgs, _, _, _ = e.Messages(ctx, back.ID)
	if len(msgs) != 6 || msgs[2].Replies == nil || msgs[3].Model == nil {
		t.Fatalf("lost history %+v", msgs)
	}
}

func TestRetryNeverRepeatsAnAction(t *testing.T) {
	e := newTestEngine(t)
	tools := e.buildChatToolset(MainSession, e.Settings.Get())
	call := func(name string) []chats.Message {
		return []chats.Message{{Message: luft.Message{Role: luft.RoleAssistant, Content: []luft.ContentBlock{{Type: luft.TypeToolUse, ID: "1", Name: name}}}}}
	}
	for _, name := range []string{"web_fetch", "conversation_search", "notebook_read", "follow_up", "remember"} {
		if err := retryable(call(name), tools); err != nil {
			t.Errorf("%s should be repeatable", name)
		}
	}
	for _, name := range []string{"notebook_save", "notebook_propose", "artifact_write", "artifact_edit", "delegate_claude", "mcp_gmail_create_draft", "unknown"} {
		if err := retryable(call(name), tools); err == nil {
			t.Errorf("%s would run twice", name)
		}
	}
	report := luft.Message{Role: luft.RoleAssistant, Content: []luft.ContentBlock{{Type: luft.TypeText, Text: jobReportMark + "Claude Code finished, job_1]\n\nDone"}}}
	if retryable([]chats.Message{{Message: report}}, tools) == nil {
		t.Error("retry would delete a job report")
	}
}

func TestLongChatsAreCondensedOnce(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "key")
	e := newTestEngine(t)
	withCatalog(t, e)
	p := &replyProvider{}
	e.SetCustomProvider(p)
	ctx := t.Context()
	if err := e.SetChatModel(ctx, MainSession, ModelChoice{Provider: config.ProviderOpenRouter, Model: "small/text-only"}); err != nil {
		t.Fatal(err)
	}
	condensing := func() (n int) {
		for _, r := range p.seen {
			if r.System == condensePrompt {
				n++
			}
		}
		return
	}
	page := strings.Repeat("words ", 1500) // About 2,250 tokens.
	for i := range 4 {
		if _, err := e.SendMessage(ctx, MainSession, fmt.Sprintf("message %d %s", i, page)); err != nil {
			t.Fatal(err)
		}
	}
	if condensing() != 1 {
		t.Fatalf("condensed %d times", condensing())
	}
	last := p.seen[len(p.seen)-1].Messages
	first := luft.TextContent(last[0])
	if !strings.Contains(first, condensedMark) || !strings.Contains(first, "message ") || last[0].Role != luft.RoleUser {
		t.Fatalf("missing condensed context %.200s", first)
	}
	if n, _ := countTokens(last); n > 11_808 {
		t.Fatalf("sent %d tokens", n)
	}
	// A short follow-up reuses the saved notes.
	if _, err := e.SendMessage(ctx, MainSession, "short"); err != nil {
		t.Fatal(err)
	}
	if condensing() != 1 || !strings.Contains(luft.TextContent(p.seen[len(p.seen)-1].Messages[0]), condensedMark) {
		t.Fatalf("condensed %d times", condensing())
	}
	// Nothing is lost or altered in the conversation the user sees.
	msgs, _, _, _ := e.Messages(ctx, MainSession)
	if len(msgs) != 10 || !strings.HasPrefix(msgs[0].Body, "message 0") || strings.Contains(msgs[0].Body, "condensed") {
		t.Fatalf("history changed: %d messages", len(msgs))
	}
	for _, m := range msgs {
		if strings.Contains(m.Body, condensedMark) {
			t.Fatal("condensed notes leaked into the chat")
		}
	}
}

func TestTranscriptFitsItsBudget(t *testing.T) {
	long := luft.NewUserMessage("start " + strings.Repeat("é", 20_000) + " end")
	got := transcript("before", []luft.Message{long, luft.NewUserMessage("budget is $900")}, 4000)
	if len(got) > 4200 || !strings.Contains(got, "budget is $900") || !strings.Contains(got, "start") || !strings.Contains(got, " end") || !strings.Contains(got, "before") {
		t.Fatalf("%d bytes: %.200s", len(got), got)
	}
}

func TestTextOnlyModelsGetNoImages(t *testing.T) {
	msg := luft.Message{Role: luft.RoleUser, Content: []luft.ContentBlock{{Type: luft.TypeText, Text: "look"}, {Type: luft.TypeImage, Source: "data:"}}}
	history := []luft.Message{msg}
	out := withoutImages(history)
	if out[0].Content[1].Type != luft.TypeText || history[0].Content[1].Type != luft.TypeImage {
		t.Fatal("images must be replaced in the copy only")
	}
}

func TestProviderErrorsAreReadable(t *testing.T) {
	for code, want := range map[int]string{401: "Check your key", 402: "out of credit", 404: "isn't available", 429: "usage limit", 503: "having trouble", 400: "too long"} {
		got := modelProblem(fmt.Errorf("luft: loop aborted: %w", &luft.APIError{StatusCode: code, Message: "too long"}))
		if !strings.Contains(got, want) || strings.Contains(got, "luft") {
			t.Errorf("%d: %s", code, got)
		}
	}
}

// A chat on its own model must still run approved actions, and a switch of the
// saved provider must still stop them.
func TestChatModelKeepsToolApprovals(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "key")
	for _, switched := range []bool{false, true} {
		e := newTestEngine(t)
		server, calls := setupMCP(t, e)
		write := server.Tools[1]
		if _, err := e.Settings.Update(func(s *config.Settings) { s.Provider = config.ProviderLocal }); err != nil {
			t.Fatal(err)
		}
		if err := e.SetChatModel(t.Context(), MainSession, ModelChoice{Provider: config.ProviderOpenRouter, Model: "a/b"}); err != nil {
			t.Fatal(err)
		}
		e.WebTransport = roundTrip(func(*http.Request) (*http.Response, error) { return nil, errors.New("offline") })
		e.SetCustomProvider(&toolSequence{steps: []string{write.ID}})
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		done := make(chan error, 1)
		go func() { _, err := e.SendMessage(ctx, MainSession, "Book it", write.ID); done <- err }()
		for len(e.Approvals.ListPending()) == 0 && ctx.Err() == nil {
			time.Sleep(time.Millisecond)
		}
		if switched {
			_, _ = e.Settings.Update(func(s *config.Settings) { s.Provider = config.ProviderChatGPT })
		}
		for _, p := range e.Approvals.ListPending() {
			e.Approvals.Resolve(p.ID, true)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		cancel()
		if ran := strings.Contains(calls(), "reserve"); ran == switched {
			t.Errorf("settings switched=%v, approved action ran=%v", switched, ran)
		}
	}
}

func TestLocalModelsDiscoveryAndPerChatSelection(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "")
	key := filepath.Join(t.TempDir(), "vault")
	if err := os.WriteFile(key, make([]byte, 32), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BREEZE_CONNECTION_KEY_FILE", key)
	var authHeader, propsQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(w, `{"object":"list","data":[
				{"id":"qwen4-35b-a3b-uncensored","context_length":65536,"architecture":{"input_modalities":["text","image"]}},
				{"id":"qwen4-35b-a3b","architecture":{"input_modalities":["text"]},"meta":{"n_ctx":65536}},
				{"id":"qwen4-unloaded","context_length":65536,"architecture":{"input_modalities":["text"]}},
				{"id":"qwen4-35b-a3b"},
				{"id":"bad\nid"}
			]}`)
		case "/props":
			propsQuery = r.URL.RawQuery
			switch r.URL.Query().Get("model") {
			case "qwen4-35b-a3b-uncensored":
				_, _ = io.WriteString(w, `{"default_generation_settings":{"n_ctx":65536},"modalities":{"vision":true}}`)
			case "qwen4-35b-a3b":
				_, _ = io.WriteString(w, `{"default_generation_settings":{"n_ctx":32768},"modalities":{"vision":false}}`)
			default:
				http.Error(w, "unloaded", http.StatusBadRequest)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	e := newTestEngine(t)
	if _, err := e.Settings.Update(func(s *config.Settings) {
		s.Provider = config.ProviderLocal
		s.LocalBaseURL = srv.URL + "/v1"
		s.LocalModel = "qwen4-35b-a3b"
		s.LocalAPIKey = "secret-local"
	}); err != nil {
		t.Fatal(err)
	}

	list, err := e.Models(t.Context())
	if err != nil || len(list) != 3 {
		t.Fatalf("models %+v %v", list, err)
	}
	if authHeader != "Bearer secret-local" {
		t.Fatalf("missing auth header %q", authHeader)
	}
	if list[0].Model != "qwen4-35b-a3b" || list[0].Images || list[0].Context != 65536 {
		t.Fatalf("default local model should come first: %+v", list[0])
	}
	if list[1].Model != "qwen4-35b-a3b-uncensored" || !list[1].Images || list[1].Context != 65536 {
		t.Fatalf("second local model wrong: %+v", list[1])
	}

	ctx := t.Context()
	other, err := e.CreateThread(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	uncensored := ModelChoice{Provider: config.ProviderLocal, Model: "qwen4-35b-a3b-uncensored"}
	if err := e.SetChatModel(ctx, other.ID, uncensored); err != nil {
		t.Fatal(err)
	}
	if err := e.SetChatModel(ctx, other.ID, ModelChoice{Provider: config.ProviderLocal, Model: "bad\nname"}); err == nil {
		t.Fatal("accepted control character in local model")
	}
	if m := e.ChatModel(ctx, other.ID); m.Default || m.ModelChoice != uncensored {
		t.Fatalf("other chat model %+v", m)
	}
	if m := e.ChatModel(ctx, MainSession); !m.Default || m.Model != "qwen4-35b-a3b" {
		t.Fatalf("main chat model changed %+v", m)
	}
	if _, model, err := e.providerFor(uncensored.Apply(e.Settings.Get()), false); err != nil || model != "qwen4-35b-a3b-uncensored" {
		t.Fatalf("providerFor returned %q %v", model, err)
	}
	if limit, images := e.chatLimit(ctx, uncensored.Apply(e.Settings.Get())); limit != 40_000 || !images || propsQuery != "model=qwen4-35b-a3b-uncensored&autoload=false" {
		t.Fatalf("uncensored limit=%d images=%v query=%q", limit, images, propsQuery)
	}
	if limit, images := e.chatLimit(ctx, e.Settings.Get()); limit != 12_576 || images {
		t.Fatalf("default local limit=%d images=%v", limit, images)
	}
	// An unloaded router model falls back to /v1/models metadata without autoloading.
	unloaded := ModelChoice{Provider: config.ProviderLocal, Model: "qwen4-unloaded"}
	if limit, images := e.chatLimit(ctx, unloaded.Apply(e.Settings.Get())); limit != 40_000 || images {
		t.Fatalf("unloaded local limit=%d images=%v", limit, images)
	}
	// Selecting local without a model name still follows Settings.
	if err := e.SetChatModel(ctx, other.ID, ModelChoice{Provider: config.ProviderLocal}); err != nil {
		t.Fatal(err)
	}
	if m := e.ChatModel(ctx, other.ID); m.Default || m.Model != "qwen4-35b-a3b" {
		t.Fatalf("empty local model did not resolve to default: %+v", m)
	}
}
