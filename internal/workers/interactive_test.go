package workers

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestACPResumesWithScopedPermissions(t *testing.T) {
	const messages = `{"id":1,"result":{"protocolVersion":1}}
{"id":2,"result":{"sessionId":"existing"}}
{"id":3,"result":{}}
{"id":4,"result":{}}
{"method":"session/update","params":{"sessionId":"existing","update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"private"}}}}
{"id":"check","method":"session/request_permission","params":{"sessionId":"existing","toolCall":{"title":"Read sibling","rawInput":{"path":"../beta"}},"options":[{"kind":"allow_always","optionId":"always"},{"kind":"allow_once","optionId":"yes"},{"kind":"reject_once","optionId":"no"}]}}
{"method":"session/update","params":{"sessionId":"existing","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Done"}}}}
{"id":5,"result":{"stopReason":"end_turn"}}
`
	for _, permit := range []bool{false, true} {
		var requests, text bytes.Buffer
		p := agentPipe{ctx: t.Context(), in: json.NewEncoder(&requests), out: bufio.NewScanner(strings.NewReader(messages)), remaining: 1 << 20,
			approve: func(_ context.Context, name, detail string) (bool, error) {
				if name != "Read sibling" || !strings.Contains(detail, "../beta") {
					t.Fatal(name, detail)
				}
				return permit, nil
			}, stream: func(s string) { text.WriteString(s) }}
		answer, id, err := p.antigravity("/project", "existing", "test", "default", "model-a")
		if err != nil || id != "existing" || answer != "Done" || text.String() != "Done" {
			t.Fatal(answer, id, err)
		}
		want := "no"
		if permit {
			want = "yes"
		}
		for _, snippet := range []string{`"method":"session/resume"`, `"modeId":"default"`, `"modelId":"model-a"`, `"optionId":"` + want + `"`} {
			if !strings.Contains(requests.String(), snippet) {
				t.Fatal(requests.String())
			}
		}
	}
}

func TestACPNoPersistentGrant(t *testing.T) {
	var request acpMessage
	if err := json.Unmarshal([]byte(`{"id":7,"method":"session/request_permission","params":{"toolCall":{"title":"Edit"},"options":[{"kind":"allow_always","optionId":"always"}]}}`), &request); err != nil {
		t.Fatal(err)
	}
	var response bytes.Buffer
	p := agentPipe{ctx: t.Context(), in: json.NewEncoder(&response)}
	if err := p.acpPermission(request); err != nil || !strings.Contains(response.String(), `"outcome":"cancelled"`) {
		t.Fatal(response.String(), err)
	}
}
