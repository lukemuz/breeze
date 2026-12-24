package chatgpt

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/lukemuz/luft"
)

func TestNoPartialOrUnauthorizedToolCalls(t *testing.T) {
	p := &Provider{}
	for _, tc := range []struct {
		data  string
		limit bool
	}{
		{`{"type":"response.output_item.done","item":{"type":"function_call","name":"danger"}}`, false},
		{`{"type":"response.incomplete","response":{"output":[]}}`, false},
		{`{"type":"response.failed","response":{"error":{"code":"subscription_sharing_usage_limit_exceeded","message":"private-data"}}}`, true},
		{`{"type":"response.completed","response":{"output":[{"type":"function_call","name":"danger","arguments":"{}","call_id":"id"}]}}`, false},
	} {
		out, err := p.readStream(strings.NewReader("data: "+tc.data+"\n\n"), []luft.Tool{{Name: "read"}}, nil)
		if err == nil || strings.Contains(err.Error(), "private-data") || errors.Is(err, ErrLimit) != tc.limit || len(out.Content) != 0 {
			t.Fatal(tc, err)
		}
	}
}

func TestReplayMixedAssistantOutputOnce(t *testing.T) {
	p := &Provider{}
	tools := []luft.Tool{{Name: "read"}}
	out, err := p.complete(response{Output: []json.RawMessage{
		json.RawMessage(`{"type":"message","content":[{"type":"output_text","text":"Checking now"}]}`),
		json.RawMessage(`{"type":"reasoning","encrypted_content":"reasoning-token"}`),
		json.RawMessage(`{"type":"function_call","namespace":"breeze","name":"read","arguments":"{}","call_id":"one"}`),
		json.RawMessage(`{"type":"function_call","namespace":"breeze","name":"read","arguments":"{}","call_id":"two"}`),
	}}, tools)
	if err != nil {
		t.Fatal(err)
	}
	req := luft.ProviderRequest{Tools: tools, Messages: []luft.Message{
		{Role: luft.RoleAssistant, Content: out.Content},
		{Role: luft.RoleUser, Content: []luft.ContentBlock{
			{Type: luft.TypeToolResult, ToolUseID: "one", Content: "first"},
			{Type: luft.TypeToolResult, ToolUseID: "two", Content: "second"},
		}},
	}}
	data, err := p.payload(req)
	if err != nil {
		t.Fatal(err)
	}
	for text, n := range map[string]int{"Checking now": 1, "reasoning-token": 1, `"type":"function_call"`: 2, "function_call_output": 2} {
		if strings.Count(string(data), text) != n {
			t.Fatal(text, string(data))
		}
	}
	imgData, err := p.payload(luft.ProviderRequest{
		Model: "gpt-5",
		Messages: []luft.Message{{
			Role: luft.RoleUser,
			Content: []luft.ContentBlock{
				{Type: luft.TypeText, Text: "Read this screenshot"},
				{Type: luft.TypeImage, Source: "data:image/png;base64,AAAA", MediaType: "image/png"},
			},
		}},
	})
	if err != nil || !strings.Contains(string(imgData), `"type":"input_image"`) || !strings.Contains(string(imgData), `"type":"input_text"`) {
		t.Fatalf("unexpected image payload: %s %v", imgData, err)
	}
}

func TestHostedSearch(t *testing.T) {
	p := &Provider{}
	req := luft.ProviderRequest{Model: "m", ProviderTools: []luft.ProviderTool{WebSearch()}, Tools: []luft.Tool{{Name: "x"}}}
	data, err := p.payload(req)
	if err != nil || !strings.Contains(string(data), `"tools":[{"type":"web_search"},{`) {
		t.Fatal(string(data), err)
	}
	req.ProviderTools = []luft.ProviderTool{{Provider: "chatgpt", Raw: []byte(`{"type":"code_interpreter"}`)}}
	if _, err := p.payload(req); err == nil {
		t.Fatal("accepted another hosted tool")
	}
	out, err := p.complete(response{Output: []json.RawMessage{
		[]byte(`{"type":"web_search_call","id":"ws_1","status":"completed"}`),
		[]byte(`{"type":"message","content":[{"type":"output_text","text":"Found it"}]}`),
	}}, nil)
	if err != nil || len(out.Content) != 1 || out.Content[0].Text != "Found it" || out.StopReason != "end_turn" {
		t.Fatalf("%+v %v", out, err)
	}
}

func TestStreamSaysWhatIsBeingWritten(t *testing.T) {
	var got []luft.ContentBlock
	p := &Provider{}
	stream := `data: {"type":"response.output_item.added","item":{"type":"function_call","name":"artifact_write"}}` + "\n\n" +
		`data: {"type":"response.output_item.added","item":{"type":"message"}}` + "\n\n"
	// The stream ends early, so nothing may run.
	out, err := p.readStream(strings.NewReader(stream), []luft.Tool{{Name: "artifact_write"}}, func(b luft.ContentBlock) { got = append(got, b) })
	if err == nil || len(out.Content) != 0 || len(got) != 1 || got[0].Name != "artifact_write" || got[0].Type != luft.TypeToolUse {
		t.Fatal(out, err, got)
	}
}
