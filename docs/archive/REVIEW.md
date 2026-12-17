> Historical review of an earlier release. See the [current guide](../guide.md) and [delivery plan](../roadmap.md) for current behavior.

# Breeze repository review

## 1. Design & Niche

**I would keep Breeze as a single-user tool and build the product around Today.** The strongest reason to run it is to hand off work, leave the desk, and come back to a trustworthy account of what changed. I would hesitate to rely on it for real commitments today. Breeze can report a failed job as completed, a skipped check as quiet, and a rejected save as successful.

### Where it earns a place

`README.md` sells an always-on companion and CLI orchestrator. A more compelling description is a personal inbox for work spread across several AI tools. Someone tracking a dependency upgrade could record constraints in Markdown, ask a worker to review the repository, watch the release feed, then consult the results and a task board in one place. The ingredients already exist in `internal/engine/engine.go` through `buildToolset`, `evaluateWatcher` and `onWorkerJobDone`. Today puts approvals, pinned dashboards and briefings together in `ui/src/App.tsx:1274–1394`.

That combination matters because remote access alone is a weak selling point. [Claude Code Remote Control](https://code.claude.com/docs/en/remote-control) already lets someone continue a local session from a phone or browser. For a single coding task, I'd stay in the CLI. Breeze earns the extra setup when the user wants one record across `agy`, Claude and Codex, recurring checks between conversations, and notes they can inspect outside the app. Oddly, the README omits the interactive dashboards entirely.

The natural customer is a technically comfortable individual with an existing CLI subscription, a reliable host and an interest in owning their files. Teams would inherit one optional bearer token, a shared approval queue and one active chat turn across the engine. The documented desktop setup asks a nontechnical user to navigate Go, npm and Cargo before choosing a model. Anyone expecting fully local processing should also pause. `config.Default` selects OpenRouter, and `Engine.systemPrompt` includes personal memory and artifact descriptions even for a background check. Choosing where files live and choosing who processes their contents are separate decisions the UI should explain.

## 2. User Value

### The first click is a poor test of the product

Chat opens with four specific suggestions, including remembering a Friday review and asking Claude to research integrations (`App.tsx:897–926`). They're good examples of intent. They send immediately, regardless of configuration. With no key, I confirmed that `buildClient` fails before `SendMessage` saves the user's text. Meanwhile `handleSend` has cleared the composer. The error points to “Settings,” the navigation calls it “Memory,” and `showToast` gives the reader 3.2 seconds. The green dot beside the model name reflects the WebSocket connection alone. A perfectly healthy connection can lead straight to a failed first message.

The zero-key demo could solve this, but it needs boundaries. `builtInMockProvider.Stream` picks the first available delegation tool when it recognizes any worker name. With all three fake workers available, my request for Claude produced an Antigravity approval. I denied it, saw zero jobs, and still got “Done” and a claim that the workspace had changed. In the actual app the demo uses the ordinary worker bindings, so approving can launch a real CLI. I would offer a clearly simulated walkthrough with a fake runner and a visible result in Today.

### The useful moments come after the first reply

The best interaction is opening Focus & Tasks beside Chat. A user can read a streaming answer, turn a suggestion into a priority, and see entries from `loops.md` without asking the model to restate them. `internal/artifacts/artifacts.go` separates HTML, metadata and JSON, so changing a task needn't regenerate the board. The split view, inline `ApprovalCard`, expandable `JobCard`, separate Stop and Cancel controls, and code copy in `ui/src/components/Markdown.tsx` all help someone supervise work while doing something else.

Three everyday actions can undo that good experience.

- **Return from a phone.** The README recommends a token for remote use. Both starter pages make their own requests without the authorization header that `BreezeClient.request` supplies. Their `persist` and `save` functions ignore the HTTP response. With a simulated 401, both displayed “Saved.” A reload can leave the user looking at sample tasks or blank notes. This is the most damaging UX defect because it encourages people to discard the only copy of their work.
- **Start another conversation.** Desktop “New Chat” calls `handleClearChat`. The client hard-codes `main`, and `Engine.ClearSession` saves an empty history under that same ID. There is no confirmation, archive or way back in the UI. The assistant's Markdown memory survives, which makes the scope of the reset even harder to predict.
- **Delete the example routine.** When I removed the last watcher, `Snapshot` in `internal/scheduler/scheduler.go` returned a nil slice, serialized as `"watchers": null`. I rendered Routines with that response and reproduced a TypeError at `state?.watchers.length` (`App.tsx:1412`). An empty array rendered correctly. Cleaning out the example can break the screen needed to add a real routine.

### Silence needs a meaning

The seeded Open Loops check is enabled every six hours. With no provider key, I ran a check and got zero items, a fresh run timestamp and status `quiet`. `evaluateWatcher` converts client construction errors into an empty successful result. `RunHeartbeat` advances the clock, and `handleHeartbeat` announces “All quiet.” Configuring the provider a minute later can leave the routine waiting nearly six hours for its first real automatic check.

Even when configured, the watcher receives its title, instructions and current system context, with no previous observation to compare against. Every nonempty result that passes the `QUIET` filter becomes a new briefing. Dismissal only hides that card. The routine editor promises silence unless something changed, yet the application never establishes what changed. I'd prioritize a dependable answer to “Did you check, and what's different?” over adding more sources.

The default check also has a blind spot. `AppendLine` in `internal/memory/memory.go` adds new commitments at the end, while `PromptContext` takes the first 3,000 bytes of each document. The watcher has only clock and web tools. Once `loops.md` grows past that cutoff, the newest reminders are precisely the ones it cannot see. Give this routine the open items directly and exclude completed checkboxes.

## 3. Architecture & Implementation

### Good boundaries around a busy engine

`cmd/breezed/main.go` parses flags and environment defaults, constructs the engine, starts the scheduler and serves the API plus optional static files. `engine.New` wires config, Markdown memory, artifacts, a Luft file session store, the approval broker, worker manager and scheduler. The packages have understandable responsibilities. `Settings.Public` redacts keys, `Store.Get` copies the workers map, and `memory.Store.Put` uses a temporary file and rename. `Broker.Request` waits on a per-request channel or context cancellation without holding its mutex. `SetCustomProvider` and `SetRunner` make meaningful tests possible without a subscription.

The native shell stays small. `src-tauri/tauri.conf.json` packages the Vite build and declares `binaries/breezed` as an external binary. `src-tauri/src/lib.rs` skips sidecar startup on mobile and tracks the child it starts on desktop. But `breezed_already_running` treats any TCP listener on port 8787 as Breeze, and exiting kills the owned child. A bundled desktop session therefore stops checking routines when the app exits. An independently managed daemon is the credible always-on configuration. The shell should identify the service via `/api/health` and show which lifecycle is active.

### How work gets accepted, saved and displayed

**Request handling.** The asynchronous branch of `handleChat` in `internal/server/server.go` starts a goroutine, discards its error and returns 202 without waiting for `Engine.SendMessage` to check the global `chatBusy` flag. A second device can receive success for a request that never enters history. The busy branch emits no `turn_error`. Artifact refresh has the same problem because `RefreshArtifact` sends another message into `main`. Session IDs appear in the protocol, but busy state, draft, activity and cancellation belong to the entire engine.

**Persistence.** I paused a fake provider during `StepStream`, delivered a worker completion through `onWorkerJobDone`, then resumed the turn. The report was visible in Chat during the pause and gone afterward. Today retained it. The callback loads, appends and saves under `e.mu`, while `SendMessage` later replaces the session with `result.Messages` from its earlier snapshot (`engine.go:535–552, 669–715`). Locking individual file operations cannot protect that whole sequence. This is a lost update that a clean race-detector run can miss.

**Delivery.** A snapshot plus live events is a good fit for reconnecting phones. But `Engine.publish` silently drops events when a subscriber's 64-slot buffer fills. `App.tsx:262–390` ignores `seq`, appends tokens locally and starts a full `refreshState` for every job event, including progress lines. Responses can arrive out of order. Polling only runs when the socket is down. Each refresh makes `handleState` read the transcript, memory, artifact metadata and every job. The manager caps logs per job but retains every job in memory until exit, so an always-on host pays progressively more for each progress update.

**Write failures.** `Store.Update` in `internal/config/config.go` mutates live settings before saving them. A failed rename returns an error but leaves the new settings active until restart. Apply the change to a deep copy and publish it only after the write succeeds.

### Execution policy depends on the entry point

Chat registers only enabled, installed workers and consults `luft.WithConfirmation`. The Routines picker checks installation alone. `handleWorkerRun` calls `StartBackground` directly, without enforcing the enabled flag or consulting the broker. A manual click could reasonably count as consent, but “OFF” should apply everywhere. The direct path also labels any nonempty summary “job completed.” I reproduced a failed job with partial output that appeared as completed in Today. The chat callback already distinguishes failure, cancellation and success.

Even in Chat, the approval card can omit what matters most. `Broker.Request` in `internal/approvals/broker.go` clips the serialized input at 600 bytes, sometimes mid-prompt. If the model omits the folder, `formatDetail` displays no directory. The worker still gets the configured workspace, initially the daemon's working directory. I would want to see that path and the effective edit permissions before approving.

In `internal/workers/workers.go`, `BuildArgs` and `exec.CommandContext` keep arguments structured, and the three-minute timeout bounds ordinary runs. But `defaultRunner` stops reading stderr after 32 KiB. A verbose child can block once the pipe fills. The stdout scanner also ignores `Err()`. Retain a bounded diagnostic tail while continuing to drain both streams.

### Generated pages need a separate trust boundary

`server.ServeHTTP` allows all origins and applies optional authentication to API routes. `handleArtifactRawHTML` serves generated HTML outside that check. Both iframes in `App.tsx:1090,1259` lack a sandbox. In the standalone same-origin web deployment, generated scripts share the origin where `ui/src/lib/api.ts` stores the bearer token. `wsUrl` also puts that token in the URL, and `internal/server/ws.go` implements its own handshake without an origin check. I would address these together before encouraging remote use. Giving generated pages the main token to fix saves would compound the problem.

### Build and verification

`go.mod:5–7` replaces Luft v0.0.0 with an absolute path in one developer's scratch directory. It exists here. A fresh checkout elsewhere cannot follow the quickstart as written. The supplied Linux sidecar and `bin/breezed` are identical, dynamically linked ELF files despite the README's static binary claim. Only a Linux x86-64 sidecar is present. The five `.exact-build-*.json` snapshots refer to `app` and `dist-web`, neither part of the current Vite build.

The UI production build and Linux `cargo check --locked --offline` passed in a temporary copy. Go needed `-buildvcs=false` because this workspace lacked usable Git metadata. The resulting binary matched the supplied one. `go vet ./...` flagged an unchecked response in `internal/server/server_test.go:123`.

The sandbox blocked TCP listeners, so the stock Go suite stopped at `httptest.NewServer`. In a temporary copy I substituted an in-memory HTTP transport and `net.Pipe` for the socket, leaving production code unchanged. All five tests passed under `-race`. A separate coverage run measured 52.5% of Go statements across `./...` with that harness. The tests cover memory, settings, approval, quiet checks, authentication, WebSocket startup and artifacts. They miss direct dispatch, cancellation, clearing and the real subprocess runner. I found no UI or Rust tests. The targeted checks above used fixtures, without live providers, real CLI jobs or native device testing.

## 4. Improvements I Would Make

### P0 — Before distributing another build

1. **Make the build reproducible.** Pin Luft to a reachable revision and keep local overrides in an untracked `go.work`. Automate the target-specific sidecar build, verify linkage in CI, and move obsolete Exact snapshots out of the distribution. Test the README from a clean directory.
2. **Protect dashboard data.** Authenticate HTML retrieval, render it in a [sandboxed frame](https://cheatsheetseries.owasp.org/cheatsheets/HTML5_Security_Cheat_Sheet.html#sandboxed-frames) and let the parent mediate narrowly scoped reads and writes for that artifact. Require positive save acknowledgments and preserve failed edits for retry. Restrict HTTP and [WebSocket origins](https://cheatsheetseries.owasp.org/cheatsheets/WebSocket_Security_Cheat_Sheet.html#origin-header-validation), authenticate the sidecar by default and retire long-lived credentials in URLs. Test a token-protected edit through reload.
3. **Fix the small destructive surprises.** Return `[]` from `Snapshot` for zero watchers. Rename New Chat to Clear Conversation and confirm it until archives exist. Keep rejected drafts. Show provider readiness and link directly to Companion Brain. Make an unconfigured check say “Setup required.”

### P1 — Make one handoff reliable

4. **Unify dispatch and completion.** Put eligibility, workspace selection, permission mode, approval and result handling in one engine operation. Show the full proposed action before consent. Return a job ID. Persist terminal results by ID so Chat and Today reference the same outcome after restart.
5. **Serialize session changes.** Reserve a turn before returning 202 or return a visible busy response. Serialize commits per session, preserving worker reports arriving during inference. Add deterministic regression tests for the paused-provider case, a second device sending, and clearing during a turn.
6. **Make recurring checks accountable.** Persist the last successful observation, deduplicate unchanged reports, show the next due time and retry failures separately. Count unread results alongside pending approvals in the Today badge. Offer an explicit background service option.

### P2 — Simplify before expanding

Extract connection and event handling from the 1,881-line `App.tsx` into a tested hook, coalesce snapshot requests, and resync on sequence gaps. Split the five views and move starter HTML into embedded files with browser tests. Defer new providers and dashboard templates until one acceptance test passes end to end. A user should be able to approve a brief, disconnect, return to exactly one accurate result, save a priority, and find it there the next morning.
