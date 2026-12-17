# Original goals design

> Historical design sketch from 2026-12-16. Its milestone status describes the initial release. See the [current guide](guide.md), [product vision](vision.md) and [delivery plan](roadmap.md).

## Summary

A **goal** is a standing responsibility the assistant keeps working on between conversations. Examples: "watch for the Go 1.26 release and tell me what breaks for my repos", "keep my week planner in sync with my calendar", "find a cabin under $300/night for the March long weekend". Each goal has its own notes file, a schedule, a choice of model, a list of tools it's allowed to use, and a record of every run.

A run reads the goal's notes and its recent history and does some work. When it's done it files a structured report. Anything consequential becomes an approval card instead of blocking. Results show up in Today, which becomes an activity view (needs you, working on, done, monitoring), and urgent ones trigger a push notification.

Goals replace watchers. Everything stays in plain files, so the assistant's working state survives switching models.

---

## 1. Data model

```go
// internal/goals/goal.go
type Goal struct {
    ID          string     `json:"id"`           // g_<hex>
    Title       string     `json:"title"`
    Objective   string     `json:"objective"`    // the user's words, never rewritten by the model
    DoneWhen    string     `json:"done_when"`    // optional completion criterion
    Status      Status     `json:"status"`       // active | paused | waiting_approval | needs_user | done | failed
    Profile     string     `json:"profile"`      // model profile: "fast" (default), "smart", "private", or a custom one
    Tools       []string   `json:"tools"`        // allowlist: "web", "memory", "artifacts", "worker:claude", "mcp:calendar", ...
    MinInterval Duration   `json:"min_interval"` // floor for model-chosen next_check (default 15m)
    MaxInterval Duration   `json:"max_interval"` // ceiling (default 24h)
    NextRunAt   time.Time  `json:"next_run_at"`
    Budget      Budget     `json:"budget"`       // runs/day, max iterations per run, max output tokens
    LastRun     *RunRef    `json:"last_run,omitempty"`
    LastSurfacedHash string `json:"last_surfaced_hash,omitempty"`
    CreatedBy   string     `json:"created_by"`   // "user" | "assistant"
    CreatedAt   time.Time  `json:"created_at"`
}
```

On disk, consistent with `memory/`:

```
~/.breeze/goals/<id>/goal.json     the struct above
~/.breeze/goals/<id>/notes.md      the goal's working memory, readable and editable by the user
~/.breeze/goals/<id>/runs.jsonl    one line per run: time, profile/model, outcome, summary, tool calls, token usage, error
~/.breeze/approvals.json           persisted pending and recent approvals (see §3)
```

Store timestamps as `time.Time`, not strings. The current RFC3339 string comparisons work only by accident.

---

## 2. The run loop

**Scheduling.** A single loop in `internal/goals` wakes every 30 seconds. It picks `active` goals whose `NextRunAt` has passed and runs them with bounded concurrency (default 2). A per-goal mutex stops the timer and a manual "Run now" from overlapping, which fixes the duplicate-heartbeat race. Budget checks happen before each run.

**Context for a run:**
1. The assistant system prompt: identity plus user memory from `memory.PromptContext`.
2. A goal block: objective, done-when, current time, `notes.md`, and summaries from the last 5 runs. That includes the last thing surfaced to the user, so the model can judge what's new.
3. Results of any approvals resolved since the last run (see §3).
4. Any new messages the user posted in the goal's thread (see §7).

**Ending a run: the `goal_report` tool.** A run ends by calling one tool with a fixed schema. Today's watchers rely on the model replying with the word `QUIET`. A typed tool call is more reliable across models, small local models included, than an agreed magic word.

```json
{
  "outcome": "progress | nothing_new | needs_user | done | blocked",
  "summary": "1–3 sentences for the user",
  "notes_append": "facts/state to remember for next run (optional)",
  "question": "what you need from the user (required if needs_user)",
  "next_check": "duration like 2h, or 'tomorrow 09:00' (optional)"
}
```

What the engine does with the report:
- Append to `runs.jsonl` and `notes.md`.
- Clamp `next_check` to `[MinInterval, MaxInterval]`.
- Surface to Today if the outcome is `progress`, `needs_user`, `done` or `blocked`, **and** the summary's hash differs from `LastSurfacedHash`.
- `nothing_new` updates only the "monitoring" line.

If the model ends without calling `goal_report`, nudge it once ("Call goal_report now"). If it still doesn't, record `outcome=error`. Three errors in a row change the status to `failed` and surface it to the user. Missing configuration (no key, provider unreachable) is an error, never `nothing_new`. That fixes today's silent "quiet" watchers.

**Notes compaction.** When `notes.md` goes over about 8 KB, a separate call on the `smart` profile rewrites it into a summary. The previous version is kept as `notes.md.prev`.

---

## 3. Approvals that don't block

Today's `approvals.Broker` blocks a goroutine until someone clicks. That's fine in chat, where the user is present, but wrong for background work, where the click may come hours later or after a restart.

For goal runs the flow becomes:
1. A tool marked `RequiresConfirmation` is called. The engine saves `{id, goal_id, tool, input, tool_use_id}` to `approvals.json`, sends a push notification, and returns this to the model: `"Queued for user approval (apr_x). Do not retry; continue with other work or call goal_report."`
2. The run ends with status `waiting_approval`. The approval card shows the **full** input.
3. **Approve:** the engine runs the tool and stores the result under `tool_use_id` (luft's `WithDurability` store fits). The goal then runs again immediately, with "Approved: <tool> → <result>" in its context.
4. **Deny:** the goal runs again with "User denied <tool>" plus an optional reason.

Chat keeps the current blocking behaviour. The broker gains an `Enqueue` method next to `Request`, both backed by the same persisted list, so pending approvals survive restarts.

---

## 4. Model profiles

Model choice per job is the core of being model-agnostic, so it should be visible in the UI, not buried in settings.

```go
type Profile struct {
    Name     string // "fast", "smart", "private", or user-defined
    Provider string // openrouter | openai_compat | anthropic | openai | bedrock | vertex
    Model    string
    BaseURL  string // for openai_compat (llama.cpp, Ollama, LM Studio)
    KeyRef   string // name of a secret in ~/.breeze/secrets.json (0600) or an env var
}
```

- **Defaults:** chat uses `smart`, goals use `fast`, and goals marked private use `private` (a local model).
- **Providers:** luft already ships providers for all six of these. Breeze currently exposes only OpenRouter and OpenAI-compatible (`engine.buildClient`).
- **Escalation:** give `fast` runs luft's `subagent` tool with tiers `{fast, smart}`, so a cheap model can hand one hard sub-step to a stronger one.
- **UI:** a model picker in the chat composer and on each goal. `runs.jsonl` records which model did what, so you can compare cost and quality over time.
- **Privacy rule:** a `private` goal never sends memory or notes to a cloud model, including through escalation.

---

## 5. Connected apps (MCP)

luft's `mcp.Connect` turns any stdio MCP server into a toolset. That gets Breeze calendar, email, notes and GitHub without writing integrations, and it works with any model.

```go
type Connector struct {
    ID            string   // "calendar"
    Command       string
    Args          []string
    Env           []string
    Enabled       bool
    ReadOnlyTools []string // tools the user has marked safe to run without approval
}
```

- **New package** `internal/connectors`: connects at startup, restarts with backoff if a server exits, shows status in Settings, and prefixes tool names (`calendar__list_events`).
- **Approval policy:** luft tags MCP tools only with `Source: "mcp"` and has no read-only information. So **every MCP tool requires approval by default**. The user marks individual tools read-only in Settings → Connectors.
- **Per goal:** a goal can use a connector only if it's in the goal's `Tools` list.

---

## 6. Push notifications

`internal/notify` defines a `Notifier` interface:
- **ntfy first:** one HTTP POST to a topic URL, and the phone app already exists.
- **Desktop:** `tauri-plugin-notification`.
- **Later:** Web Push for the PWA.

Push fires on: approval requested, `needs_user`, `done`, `failed`, and surfaced progress (the last can be turned off per goal). Add a quiet-hours setting.

---

## 7. What the user sees

**Today becomes the activity view:**
- **Needs you:** approvals and `needs_user` questions, answerable inline.
- **Working on:** active goals, with the last progress line and next check time.
- **Recently done:** completed goals and finished worker jobs.
- **Monitoring:** active goals with nothing new, collapsed.

**Goal detail view:** objective, editable `notes.md`, run history with tool calls, model/tools/schedule controls, a "Run now" button, and a **goal thread**. The thread is a chat session with ID `goal:<id>`. Its new user messages become instructions for the next run ("also check Airbnb", "stop, I booked it").

**Chat tools:** `goal_create`, `goal_list`, `goal_update`, `goal_pause` replace `create_watcher`. Goals the assistant creates appear in Today with one-click undo. The system prompt lists active goals in one line each, so chat knows what's in flight.

---

## 8. Changes to the existing code

| Where | Change |
|---|---|
| `internal/scheduler` | Becomes `internal/goals` (store, due loop, run records). On first start, migrate `scheduler.json` watchers into goals with `Tools: ["web"]`. Briefing items become surfaced run records |
| `internal/approvals` | Add `Enqueue` and persistence to `approvals.json`; keep `Request` for chat |
| `internal/engine/engine.go` | Split into `provider.go` (profiles → `luft.Client`), `tools.go` (one tool registry with per-context allowlists and approval policy), `chat.go`, and `goalrun.go` (run assembly, `goal_report`, outcome handling) |
| `internal/workers` | A finished job runs its parent goal again, instead of being spliced into the chat session. This also fixes the lost-update bug in `onWorkerJobDone` |
| `internal/server` | `GET/POST /api/goals`, `GET/PATCH/DELETE /api/goals/{id}`, `POST /api/goals/{id}/run`, `GET /api/goals/{id}/runs`. Use Go 1.22 route patterns. Slim `/api/state` down to a summary |
| `internal/connectors`, `internal/notify` | New |
| `ui/` | Split `App.tsx` first. Then: Today activity view, Goal detail, Settings → Models / Connectors / Notifications, model picker in the composer |

---

## 9. Build order

| Milestone | Scope | What you get |
|---|---|---|
| **M0** (prerequisite) | Security P0 from the review: token always on, CORS allowlist, isolated artifacts, gated `/api/workers/run`. Git, `luft` pinned to a real version | Safe enough to give an agent connected apps |
| **M1** | `internal/goals`, `goal_report`, migrate watchers, Today activity view, ntfy. Read-only tools only (clock, web, memory_read), `fast` profile | Breeze monitors a source and stays quiet when nothing changes |
| **M2** | Non-blocking persisted approvals; goals can use memory, artifacts and CLI workers; finished jobs trigger goal runs | Breeze takes action with your approval |
| **M3** | Model profiles plus the Anthropic, OpenAI, Bedrock and Vertex providers; per-goal model; private goals; escalation tier | The model-agnostic part, visible to the user |
| **M4** | MCP connectors with the per-tool approval UI | Calendar, email, notes |
| **M5** | Multi-session chat, goal threads | A full chat experience |

M1 is small. It's mostly a rename of the scheduler plus the report tool, and it's the first point where Breeze behaves like the product you have in mind.

---

## 10. Open questions

1. **Budget:** should limits be runs per day per goal, a global daily token or dollar cap, or both? OpenRouter and the direct providers report usage, which `runs.jsonl` can total.
2. **Initiative:** can the assistant create goals unprompted (for example after you mention a deadline in chat), or only when asked?
3. **Cloud privacy default:** should goals on cloud models see all of your memory, or only the notes for that goal plus memory sections you've chosen?
4. **First connectors:** calendar plus email is the classic chief-of-staff pair. GitHub is the easiest to test.
5. **Where the daemon runs:** goals only make progress while `breezed` is running. Is the target an always-on home box or VPS, or the laptop? That decides whether running on wake and catching up on missed runs matter.

---

## Build status (2026-12-16)

**M0 and M1 are built.** What differs from the plan above:

- `luft` is pinned to commit `9e97b83` (pseudo-version `v0.2.1-0.20261217023114-9e97b83d1db7`): luft `main` plus `web.Config.Transport`, which the SSRF guard uses. The commit came in through lukemuz/luft#36, merged 2026-12-16. Move to a tagged release once one exists.
- There are no model profiles yet. Goal runs use the configured provider with a smaller token budget (4096). The `fast` profile arrives with M3.
- Goal tools are `clock`, `goal_report`, and optionally `web` (search and fetch, with private addresses blocked) and `memory` (read-only). Assistant-created goals get `web` by default.
- Initiative (open question 2): the assistant creates goals only when asked. The chat prompt tells it to.
- Budget (open question 1): runs per goal per day (default 48). Token usage is recorded per run in `runs.jsonl` but not capped.
- The legacy heartbeat is gone. Watchers in `scheduler.json` migrate to goals on first start, keeping their interval and paused state. The file is renamed to `scheduler.json.migrated`.
- Push for chat approvals is not sent, because the user is in the chat. Background approvals come with M2.
