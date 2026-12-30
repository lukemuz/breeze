// Package agentstest stands in for the installed agents in tests. It speaks
// each one's protocol and does what the last message says, one line at a time:
//
//	edit <path> <text>   ask, then write the file
//	run <command>        ask, then report the command without running it
//	try <command>        the same, but ask only in a mode that asks
//	think                work until Breeze changes when to ask
//	tool <name> <json>   call one of Breeze's tools
//	hear                 work until the user says something else
//	late                 the same, but finish the reply before reading it
//	fail, signin, hang   end badly
package agentstest

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// Run is what an agent saw during its latest turn.
type Run struct {
	Args   []string
	Dir    string
	Prompt string
	// Command is set when the message runs one of the agent's own.
	Command   string
	Images    int
	Resumed   string
	Mode      string
	Effort    string
	Reviewer  string
	Reads     []string
	Tools     []string
	Decisions []bool
	// Ran are the commands of try that went ahead.
	Ran    []string
	Leaked []string
}

// Main turns the test binary into an agent when an installed script asks for
// it. Call it first in TestMain.
func Main() {
	kind := os.Getenv("FAKE_AGENT")
	if kind == "" {
		return
	}
	f := &fake{kind: kind, in: bufio.NewScanner(os.Stdin)}
	f.in.Buffer(nil, 32<<20)
	f.log.Args = os.Args[1:]
	f.log.Dir, _ = os.Getwd()
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); strings.HasPrefix(name, "BREEZE_") || name == "OPENROUTER_API_KEY" || name == "CLAUDECODE" {
			f.log.Leaked = append(f.log.Leaked, name)
		}
	}
	switch kind {
	case "claude":
		f.claude()
	case "codex":
		f.codex()
	case "agy":
		f.acp()
	}
	os.Exit(0)
}

// Install puts the fakes on PATH ahead of any real agent.
func Install(t *testing.T) (dir string) {
	t.Helper()
	dir = t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"claude", "codex", "agy"} {
		script := fmt.Sprintf("#!/bin/sh\nFAKE_AGENT=%s FAKE_DIR='%s' exec '%s' \"$@\"\n", kind, dir, exe)
		if err := os.WriteFile(filepath.Join(dir, kind), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Setenv("OPENROUTER_API_KEY", "secret")
	t.Setenv("BREEZE_TOKEN", "secret")
	return dir
}

// Last returns the latest turn of an agent.
func Last(t *testing.T, dir, kind string) Run {
	t.Helper()
	var r Run
	b, err := os.ReadFile(filepath.Join(dir, kind+".json"))
	if err == nil {
		err = json.Unmarshal(b, &r)
	}
	if err != nil {
		t.Fatal(err)
	}
	return r
}

type object = map[string]any

type fake struct {
	kind        string
	in          *bufio.Scanner
	log         Run
	url, secret string
	version     bool
	calls       int
	session     string
	// hear waits for a message during a step and returns it.
	hear func() string
	late object
	// auto is set in a mode that does not ask about commands. free is a step
	// it then takes by itself.
	auto, free bool
	// think waits for Breeze to change that. An agent that has to stop for it
	// keeps the rest of its work for the next turn.
	think   func()
	stopped bool
	rest    []string
}

func (f *fake) save() {
	b, _ := json.Marshal(f.log)
	// A test may be waiting for this file, so it must never see half of it.
	path := filepath.Join(os.Getenv("FAKE_DIR"), f.kind+".json")
	_ = os.WriteFile(path+".tmp", b, 0600)
	_ = os.Rename(path+".tmp", path)
}

func (f *fake) send(m object) {
	if f.version {
		m["jsonrpc"] = "2.0"
	}
	b, _ := json.Marshal(m)
	fmt.Println(string(b))
}

func (f *fake) read() object {
	if !f.in.Scan() {
		os.Exit(0)
	}
	var m object
	_ = json.Unmarshal(f.in.Bytes(), &m)
	return m
}

func at(v any, path ...string) any {
	for _, p := range path {
		m, _ := v.(object)
		v = m[p]
	}
	return v
}

func str(v any, path ...string) string { s, _ := at(v, path...).(string); return s }

func (f *fake) flag(name string) string {
	if i := slices.Index(f.log.Args, name); i >= 0 && i+1 < len(f.log.Args) {
		return f.log.Args[i+1]
	}
	return ""
}

// rpc calls Breeze's tool server.
func (f *fake) rpc(method string, params object) object {
	body, _ := json.Marshal(object{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	req, _ := http.NewRequest("POST", f.url, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+f.secret)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	var out object
	_ = json.Unmarshal(b, &out)
	return out
}

func (f *fake) listTools() {
	if f.url == "" {
		return
	}
	list, _ := at(f.rpc("tools/list", object{}), "result", "tools").([]any)
	for _, t := range list {
		f.log.Tools = append(f.log.Tools, str(t, "name"))
	}
}

// act follows the message. ask requests permission for a step and report says
// how it went, both in the agent's own protocol.
func (f *fake) act(ask func(id, kind, subject, text string) bool, report func(id, kind, subject, text string, ok bool)) string {
	f.listTools()
	f.save()
	defer f.save()
	_, message, ok := strings.Cut(f.log.Prompt, "Current user message:\n")
	if !ok {
		message = f.log.Prompt
	}
	// After a move to another folder it goes on behind the last work_in.
	message, record, _ := strings.Cut(message, "\nYou already began to answer")
	answer := f.kind + " answer"
	lines := strings.Split(message, "\n")
	for range strings.Count(record, "tool call work_in:") {
		at := slices.IndexFunc(lines, func(line string) bool { return strings.HasPrefix(line, "tool work_in") })
		lines = lines[at+1:]
	}
	if f.rest != nil {
		lines, f.rest = f.rest, nil
	}
	for i, line := range lines {
		verb, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		f.calls++
		id := fmt.Sprintf("call-%d", f.calls)
		switch verb {
		case "edit", "run":
			subject, text := rest, ""
			if verb == "edit" {
				subject, text, _ = strings.Cut(rest, " ")
				if !filepath.IsAbs(subject) {
					subject = filepath.Join(f.log.Dir, subject)
				}
			}
			ok := ask(id, verb, subject, text)
			f.log.Decisions = append(f.log.Decisions, ok)
			if ok && verb == "edit" {
				_ = os.WriteFile(subject, []byte(text+"\n"), 0600)
			}
			report(id, verb, subject, text, ok)
		case "try":
			f.free = f.auto
			ok := ask(id, "run", rest, "")
			f.free = false
			if f.stopped {
				f.rest = lines[i:]
				return ""
			}
			if ok {
				f.log.Ran = append(f.log.Ran, rest)
			}
			report(id, "run", rest, "", ok)
		case "think":
			f.think()
			if f.stopped {
				f.rest = lines[i+1:]
				return ""
			}
		case "tool":
			name, args, _ := strings.Cut(rest, " ")
			// Antigravity reports these like any other step and asks first.
			if f.kind == "agy" {
				ok := ask(id, verb, name, args)
				report(id, verb, name, args, ok)
				if !ok {
					continue
				}
			}
			result := f.rpc("tools/call", object{"name": name, "arguments": json.RawMessage(args)})
			blocks, _ := at(result, "result", "content").([]any)
			if len(blocks) > 0 {
				answer += ". " + str(blocks[0], "text")
			}
		case "hear":
			if f.hear != nil {
				answer += ". Heard " + strings.TrimSpace(f.hear())
			}
		case "late":
			f.late = f.read()
		case "signin":
			fmt.Fprintln(os.Stderr, "Error: authentication required. private diagnostic")
			time.Sleep(time.Minute)
		case "hang":
			time.Sleep(time.Minute)
		case "fail":
			f.save()
			return ""
		}
	}
	return answer
}

func (f *fake) claude() {
	f.log.Mode, f.log.Resumed, f.log.Effort = f.flag("--permission-mode"), f.flag("--resume"), f.flag("--effort")
	f.auto = f.log.Mode == "auto"
	f.think = func() {
		if m := f.read(); str(m, "request", "subtype") == "set_permission_mode" {
			f.auto = str(m, "request", "mode") == "auto"
			f.send(object{"type": "control_response", "response": object{"subtype": "success", "request_id": m["request_id"]}})
		}
	}
	if path := f.flag("--mcp-config"); path != "" {
		var cfg object
		b, _ := os.ReadFile(path)
		_ = json.Unmarshal(b, &cfg)
		f.url = str(cfg, "mcpServers", "breeze", "url")
		f.secret = strings.TrimPrefix(str(cfg, "mcpServers", "breeze", "headers", "Authorization"), "Bearer ")
	}
	take := func(m object) string {
		content, _ := at(m, "message", "content").([]any)
		var text string
		for _, b := range content {
			if str(b, "type") == "image" {
				f.log.Images++
			}
			text += str(b, "text")
		}
		if last := str(content[len(content)-1], "text"); strings.HasPrefix(last, "/") {
			f.log.Command = last
		}
		if f.log.Command == "/compact" {
			f.send(object{"type": "user", "uuid": "printed", "isReplay": true, "message": object{"role": "user", "content": "<local-command-stdout>Compacted </local-command-stdout>"}})
		}
		// It repeats a command only if that has an ID.
		if slices.Contains(f.log.Args, "--replay-user-messages") && (f.log.Command == "" || m["uuid"] != nil) {
			m["isReplay"] = true
			f.send(m)
		}
		return text
	}
	first := f.read()
	if str(first, "type") == "control_request" {
		f.save()
		f.send(object{"type": "control_response", "response": object{"response": object{"models": []object{
			{"value": "default", "displayName": "Default", "supportedEffortLevels": []string{"low", "high"}},
			{"value": "sonnet", "displayName": "Sonnet", "supportedEffortLevels": []string{"low", "high", "max"}}, {"value": "opus", "displayName": "Opus"}}, "commands": []object{
			{"name": "compact", "description": "Free up context"},
			{"name": "clear", "description": "Start over", "aliases": []string{"reset"}},
			{"name": "check", "description": "Everything about it", "menuDescription": "Check a file", "argumentHint": "<path>", "aliases": []string{"inspect"}},
			{"name": "not a name", "description": "Odd"},
		}}}})
		return
	}
	f.log.Prompt = take(first)
	say := func(role string, block object) {
		f.send(object{"type": role, "message": object{"role": role, "content": []object{block}}})
	}
	text := func(s string) {
		f.send(object{"type": "stream_event", "event": object{"type": "content_block_delta", "delta": object{"type": "text_delta", "text": s}}})
		say("assistant", object{"type": "text", "text": s})
	}
	f.hear = func() string {
		say("assistant", object{"type": "tool_use", "id": "slow", "name": "Bash", "input": object{"command": "make slow"}})
		heard := f.read()
		say("user", object{"type": "tool_result", "tool_use_id": "slow", "content": "made", "is_error": false})
		return take(heard)
	}
	if f.log.Command != "" {
		f.save()
		answer := ""
		if f.log.Command != "/compact" {
			answer = "Ran " + f.log.Command + "\nwithout a model"
			f.send(object{"type": "assistant", "message": object{"model": "<synthetic>", "content": []object{{"type": "text", "text": answer}}}})
		}
		f.send(object{"type": "result", "subtype": "success", "session_id": "session-claude", "result": answer})
		f.read()
		return
	}
	text("Looking.")
	answer := f.act(func(id, kind, subject, body string) bool {
		name, input := "Edit", object{"file_path": subject, "old_string": "", "new_string": body}
		if kind == "run" {
			name, input = "Bash", object{"command": subject}
		}
		say("assistant", object{"type": "tool_use", "id": id, "name": name, "input": input})
		if f.free {
			return true
		}
		f.send(object{"type": "control_request", "request_id": "r-" + id, "request": object{"subtype": "can_use_tool", "tool_name": name, "tool_use_id": id, "input": input}})
		m := f.read()
		for str(m, "type") == "control_request" {
			f.auto = str(m, "request", "mode") == "auto"
			m = f.read()
		}
		return str(m, "response", "response", "behavior") == "allow"
	}, func(id, _, _, _ string, ok bool) {
		say("user", object{"type": "tool_result", "tool_use_id": id, "content": "result of " + id, "is_error": !ok})
	})
	if answer == "" {
		f.send(object{"type": "result", "subtype": "error_during_execution", "is_error": true, "result": "usage limit reached", "session_id": "s"})
		return
	}
	text(answer)
	f.send(object{"type": "result", "subtype": "success", "session_id": "session-claude", "result": answer})
	if f.late != nil {
		answer = "Also " + strings.TrimSpace(take(f.late))
		text(answer)
		f.send(object{"type": "result", "subtype": "success", "session_id": "session-claude", "result": answer})
	}
	f.read() // It waits for more until Breeze closes it.
}

var tomlString = regexp.MustCompile(`(url|bearer_token_env_var)="([^"]+)"`)

func (f *fake) codex() {
	for _, m := range tomlString.FindAllStringSubmatch(f.flag("-c"), -1) {
		if m[1] == "url" {
			f.url = m[2]
		} else {
			f.secret = os.Getenv(m[2])
		}
	}
	for {
		m := f.read()
		reply := func(result any) { f.send(object{"id": m["id"], "result": result}) }
		switch str(m, "method") {
		case "initialize":
			reply(object{})
		case "model/list":
			reply(object{"data": []object{{"id": "gpt-large", "displayName": "GPT Large", "isDefault": true, "supportedReasoningEfforts": []object{{"reasoningEffort": "low"}, {"reasoningEffort": "high"}}}, {"id": "gpt-old", "displayName": "Old", "hidden": true}, {"id": "gpt-small", "displayName": "GPT Small"}}})
		case "thread/start", "thread/resume":
			f.log.Resumed = str(m, "params", "threadId")
			f.log.Mode = str(m, "params", "approvalPolicy") + " " + str(m, "params", "sandbox")
			f.auto = str(m, "params", "approvalPolicy") == "on-request"
			profile := str(m, "params", "config", "default_permissions")
			files, _ := at(m, "params", "config", "permissions", profile, "filesystem").(object)
			f.log.Reads = slices.Sorted(maps.Keys(files))
			f.log.Reviewer = str(m, "params", "approvalsReviewer")
			reply(object{"thread": object{"id": "session-codex"}, "activePermissionProfile": object{"id": profile}})
		case "skills/list":
			reply(object{"data": []object{{"skills": []object{
				{"name": "check", "description": "Everything about it", "shortDescription": "Check a file", "path": "/skills/check", "enabled": true},
				{"name": "review", "description": "Not the one built in", "path": "/skills/review", "enabled": true},
				{"name": "off", "description": "Turned off", "path": "/skills/off", "enabled": false},
			}}}})
		case "thread/inject_items":
			items, _ := at(m, "params", "items").([]any)
			for _, i := range items {
				content, _ := at(i, "content").([]any)
				f.log.Prompt += str(content[0], "text")
			}
			reply(object{})
		case "thread/compact/start", "review/start":
			note := func(method string, params object) { f.send(object{"method": method, "params": params}) }
			f.log.Command = map[bool]string{true: "/review", false: "/compact"}[str(m, "method") == "review/start"]
			f.save()
			reply(object{"turn": object{"id": "t"}})
			note("turn/started", object{"turn": object{"id": "t"}})
			if target := str(m, "params", "target", "type"); target != "" {
				note("item/completed", object{"item": object{"type": "agentMessage", "id": "m", "text": "Reviewed " + target + str(m, "params", "target", "instructions")}})
			}
			note("turn/completed", object{"turn": object{"status": "completed"}})
		case "turn/start":
			input, _ := at(m, "params", "input").([]any)
			for _, b := range input {
				if str(b, "type") == "image" {
					f.log.Images++
				}
				if str(b, "type") == "skill" && str(b, "path") == "/skills/"+str(b, "name") {
					f.log.Command = "/" + strings.TrimPrefix(str(input[0], "text"), "$")
				}
				f.log.Prompt += str(b, "text")
			}
			f.auto = str(m, "params", "approvalPolicy") == "on-request"
			f.log.Effort = str(m, "params", "effort")
			reply(object{"turn": object{"id": "t"}})
			note := func(method string, params object) { f.send(object{"method": method, "params": params}) }
			text := func(s string) {
				note("item/agentMessage/delta", object{"delta": s})
				note("item/completed", object{"item": object{"type": "agentMessage", "id": "m", "text": s}})
			}
			item := func(id, kind, subject, body, status string) object {
				if kind == "run" {
					return object{"type": "commandExecution", "id": id, "command": "/usr/bin/bash -lc '" + subject + "'", "status": status, "aggregatedOutput": "result of " + id, "exitCode": 0}
				}
				return object{"type": "fileChange", "id": id, "status": status, "changes": []object{{"path": subject, "kind": object{"type": "update"}, "diff": "@@ -1,0 +1,1 @@\n+" + body + "\n"}}}
			}
			steer := func(m object, ok bool) string {
				if str(m, "method") != "turn/steer" || str(m, "params", "expectedTurnId") != "t" {
					return ""
				}
				if !ok {
					f.send(object{"id": m["id"], "error": object{"message": "no active turn"}})
					return ""
				}
				f.send(object{"id": m["id"], "result": object{"turnId": "t"}})
				input, _ := at(m, "params", "input").([]any)
				return str(input[0], "text")
			}
			f.hear = func() string {
				slow := item("slow", "run", "make slow", "", "completed")
				note("item/started", object{"item": slow})
				defer note("item/completed", object{"item": slow})
				return steer(f.read(), true)
			}
			f.think = func() {
				m := f.read()
				f.stopped = str(m, "method") == "turn/interrupt" && str(m, "params", "turnId") == "t"
				f.send(object{"id": m["id"], "result": object{}})
			}
			if f.log.Command != "" {
				f.save()
				text("Ran " + f.log.Command)
				note("turn/completed", object{"turn": object{"status": "completed"}})
				continue
			}
			text("Looking.")
			answer := f.act(func(id, kind, subject, body string) bool {
				note("item/started", object{"item": item(id, kind, subject, body, "inProgress")})
				if f.free {
					return true
				}
				method, params := "item/fileChange/requestApproval", object{"itemId": id}
				if kind == "run" {
					method, params["command"] = "item/commandExecution/requestApproval", "/usr/bin/bash -lc '"+subject+"'"
				}
				f.send(object{"id": 900, "method": method, "params": params})
				decision := str(f.read(), "result", "decision")
				if f.stopped = decision == "cancel"; f.stopped {
					note("item/completed", object{"item": item(id, kind, subject, body, "declined")})
				}
				return decision == "accept"
			}, func(id, kind, subject, body string, ok bool) {
				note("item/completed", object{"item": item(id, kind, subject, body, map[bool]string{true: "completed", false: "declined"}[ok])})
			})
			if f.stopped {
				f.stopped = false
				note("turn/completed", object{"turn": object{"status": "interrupted"}})
				continue
			}
			if answer == "" {
				note("turn/completed", object{"turn": object{"status": "failed", "error": object{"message": "usage limit reached"}}})
				continue
			}
			text(answer)
			note("turn/completed", object{"turn": object{"status": "completed"}})
			if f.late != nil {
				steer(f.late, false)
				f.late, f.log.Prompt = nil, ""
			}
		}
	}
}

func (f *fake) acp() {
	f.version = true
	for {
		m := f.read()
		reply := func(result any) { f.send(object{"id": m["id"], "result": result}) }
		switch str(m, "method") {
		case "initialize":
			reply(object{"protocolVersion": 1, "agentCapabilities": object{"mcpCapabilities": object{"http": true}, "promptCapabilities": object{"image": true}, "_meta": object{"antigravity": object{"systemPrompt": object{"append": true}}}}})
		case "session/new", "session/resume":
			f.log.Resumed = str(m, "params", "sessionId")
			servers, _ := at(m, "params", "mcpServers").([]any)
			for _, s := range servers {
				f.url = str(s, "url")
				headers, _ := at(s, "headers").([]any)
				f.secret = strings.TrimPrefix(str(headers[0], "value"), "Bearer ")
			}
			// An agent replays the earlier conversation when it resumes.
			f.send(object{"method": "session/update", "params": object{"update": object{"sessionUpdate": "agent_message_chunk", "content": object{"type": "text", "text": "REPLAYED"}}}})
			f.log.Prompt = str(m, "params", "_meta", "antigravity", "systemPrompt", "append")
			reply(object{
				"sessionId": "session-agy",
				"models":    object{"availableModels": []object{{"modelId": "example-high", "name": "Example (High)"}, {"modelId": "example-low", "name": "Example (Low)"}}},
				"configOptions": []object{
					{"id": "model", "category": "model", "options": []object{{"value": "example"}}},
					{"id": "thinking", "category": "thought_level", "options": []object{{"value": "low"}, {"value": "high"}}},
				},
			})
			f.send(object{"method": "session/update", "params": object{"update": object{"sessionUpdate": "available_commands_update", "availableCommands": []object{
				{"name": "compact", "description": "Free up context"},
				{"name": "schedule", "description": "Run it again and again"},
				{"name": "check", "description": "Check a file", "input": object{"hint": "<path>"}},
			}}}})
		case "session/set_config_option":
			if str(m, "params", "configId") == "thinking" {
				f.log.Effort = str(m, "params", "value")
			}
			reply(object{})
		case "session/set_mode":
			f.log.Mode = str(m, "params", "modeId")
			f.auto = f.log.Mode == "auto"
			reply(object{})
		case "session/set_model":
			f.log.Args = append(f.log.Args, "--model", str(m, "params", "modelId"))
			reply(object{})
		case "session/prompt":
			prompt, _ := at(m, "params", "prompt").([]any)
			for _, b := range prompt {
				if str(b, "type") == "image" {
					f.log.Images++
				}
				f.log.Prompt += str(b, "text")
			}
			update := func(u object) { f.send(object{"method": "session/update", "params": object{"update": u}}) }
			text := func(s string) {
				update(object{"sessionUpdate": "agent_message_chunk", "content": object{"type": "text", "text": s}})
			}
			f.think = func() { f.stopped = str(f.read(), "method") == "session/cancel" }
			// Anything next to a command makes it an ordinary message.
			if only := str(prompt[0], "text"); len(prompt) == 1 && strings.HasPrefix(only, "/") {
				f.log.Command = only
				f.save()
				if only != "/compact" {
					text("Ran " + only)
				}
				reply(object{"stopReason": "end_turn"})
				continue
			}
			text("Looking.")
			answer := f.act(func(id, kind, subject, body string) bool {
				call := object{"toolCallId": id, "title": subject, "kind": "edit", "status": "pending"}
				switch kind {
				case "run":
					call["kind"], call["name"], call["rawInput"] = "execute", "run_command", object{"CommandLine": subject}
				case "tool":
					call["kind"], call["name"], call["title"] = "execute", "call_mcp_tool", "MCP Tool "+subject
					call["rawInput"] = object{"ServerName": "breeze", "ToolName": subject, "Arguments": json.RawMessage(body)}
				default:
					call["content"] = []object{{"type": "diff", "path": subject, "oldText": "", "newText": body}}
				}
				u := object{"sessionUpdate": "tool_call"}
				for k, v := range call {
					u[k] = v
				}
				update(u)
				if f.free {
					return true
				}
				f.send(object{"id": 900, "method": "session/request_permission", "params": object{"toolCall": object{"toolCallId": id}, "options": []object{{"kind": "allow_once", "optionId": "yes"}, {"kind": "reject_once", "optionId": "no"}}}})
				m := f.read()
				if f.stopped = str(m, "method") == "session/cancel"; f.stopped {
					m = f.read()
					update(object{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "failed"})
				}
				return str(m, "result", "outcome", "optionId") == "yes"
			}, func(id, _, _, _ string, ok bool) {
				update(object{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": map[bool]string{true: "completed", false: "failed"}[ok]})
			})
			if f.stopped {
				f.stopped = false
				reply(object{"stopReason": "cancelled"})
				continue
			}
			if answer == "" {
				reply(object{"stopReason": "refusal"})
				continue
			}
			text(answer)
			reply(object{"stopReason": "end_turn"})
		}
	}
}
