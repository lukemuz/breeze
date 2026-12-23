# Breeze

> **Work in progress.** Breeze is under active development. Features and setup instructions may change.

Breeze is a personal agent for thinking through decisions, researching options and following up. Start in **Chat**. Ask a question or give Breeze an ongoing responsibility. **Today** brings back the changes, deadlines and decisions that need you. **Library** keeps the original notes, projects, goals, tasks and optional dashboards together.

The agent can use [tools you select](docs/connectors.md) in conversations and scheduled checks. Editable Markdown guides cover research, shopping, travel, decisions, meetings, inbox work and briefings. Breeze manages permissions, scheduling, approvals and receipts. The notebook, deadlines, local account views and public URL monitors also work without a model.

- `breezed` is the Go service built on [luft](https://github.com/lukemuz/luft). It owns the data, scheduling, approvals and HTTP and WebSocket APIs.
- `ui/` is the React and TypeScript interface for Chat, Today and Library.
- `src-tauri/` is the Tauri desktop shell with a bundled copy of breezed.

Start with the [five-minute walkthrough](docs/guide.md), [local account setup](docs/guide.md#calendar-and-mail) or [connector setup](docs/connectors.md).

See the [product vision](docs/vision.md) for who Breeze serves and the [delivery plan](docs/roadmap.md) for pilot scenarios, including [purchases with approval](docs/roadmap.md#purchasing-pilot).

## Quickstart

```bash
make            # builds bin/breezed and ui/dist (needs Go and Node)
make dev        # runs breezed serving the UI
```

`breezed` prints a link like `http://127.0.0.1:8787/#token=…`. Open it once; the UI saves the token.
Then pick a model under **Settings → Model**, or start in demo mode with `-provider mock`.

With a real model, chats can already [search the web](docs/guide.md#web-search). Open **Settings → Connections** to [set up Gmail, Google Calendar and GitHub](docs/connectors.md). Connected services are available in your chats. Scheduled checks require their own approval. For example, after connecting Gmail and Calendar, ask in Chat for a [daily briefing](docs/guide.md#reading-the-morning-briefing).

> Every day at 8 AM, check Google Calendar and Gmail. Tell me what to prepare for, which messages need a reply and what you couldn’t check.

### Desktop app

```bash
make desktop    # needs Rust; copies breezed to src-tauri/binaries/breezed-<target-triple>
./src-tauri/target/release/breeze-desktop
```

The desktop app creates the token if needed, starts its bundled `breezed` on `127.0.0.1:8787`
(unless one is already running) and stops it on exit. You don't need to copy a token.

### Run checks while the desktop app is closed

On Linux with systemd, close the desktop app and stop any standalone copy of breezed first. To opt into an API-only user service, run the following from the repository.

```bash
make install-service
systemctl --user daemon-reload
systemctl --user enable --now breezed.service
```

Reopen the desktop app and it will use the service on port 8787. The unit uses the default data directory and inherits your systemd user environment. On a fresh setup it starts with a dedicated workspace. Check Settings for worker paths and model credentials. Restart the service after installing an updated binary. Run `systemctl --user disable --now breezed.service` to return to the desktop-managed daemon. Checks require the machine and service to be awake and running. An overdue goal is checked on startup.

### Models

Choose **ChatGPT**, **Local** or **OpenRouter** under **Settings → Model**. With an eligible ChatGPT plan, choose **Continue with ChatGPT** on this computer. No API key is required for that option. Grant access for goals separately. See [model setup and CLI delegation](docs/guide.md#choose-a-model) for permissions, storage and optional use of Claude Code or Codex.

```bash
# OpenRouter: any hosted model
export OPENROUTER_API_KEY="sk-or-..."
./bin/breezed -static ui/dist

# Local model through any OpenAI-compatible server (Ollama, llama.cpp, LM Studio)
BREEZE_PROVIDER=local BREEZE_LOCAL_URL=http://127.0.0.1:8080 BREEZE_LOCAL_MODEL=ornith-9b \
  ./bin/breezed -static ui/dist
```

Example llama.cpp server for the local option:

```bash
~/.local/share/local-llm/llama.cpp-b12503/llama-server \
  -m ~/.local/share/local-llm/models/Ornith-1.5-9B-Q4_K_M.gguf \
  --alias ornith-9b -ngl 999 -t 8 -c 16384 \
  --jinja --reasoning-budget 0 --repeat-penalty 1.05 --host 127.0.0.1 --port 8080
```

You can change the provider, model and keys later in Settings. Before saving credentials or upgrading an installation that has saved keys, [set up the keyring](docs/guide.md#credential-storage).

### Phone notifications

Phone alerts are optional and require a self-hosted ntfy server. Subscribe to a topic on your
server, enter its full URL in **Settings → Phone notifications**, and save. You can add an access
token, set quiet hours and choose whether alerts include details. Clear the URL to turn off pushes.

Breeze ignores previously saved public ntfy topics. Goal updates still appear in Breeze.

### Other devices (Tailscale)

```bash
./bin/breezed -static ui/dist
tailscale serve https / http://127.0.0.1:8787
```

Open `https://<machine>.<tailnet>.ts.net/#token=<contents of ~/.breeze/token>` on your phone. If you
serve the UI from somewhere else or your proxy rewrites the Host header, pass the browser origin to
`breezed` with `-allow-origin https://<machine>.<tailnet>.ts.net`. Breeze ignores `X-Forwarded-Host` for origin checks.

## Pick up a project in Chat

Try “Save our decision to live near family in the Colorado project. Add a task to compare commute times.” Review the Markdown, edit it if needed and approve. Next week, ask “Why did we choose that neighborhood?” or “Update the commute limit to 30 minutes and review it daily at 8 am.” A recurring check has its own approval and schedule. Use a model that supports tools.

Breeze keeps a short [About me](docs/guide.md#about-me) list that every model receives, and shows each change with an Undo. You choose for each note whether chats read it always, when it’s relevant or only when you attach it. You approve every note Breeze writes or edits. Archived chats can be searched and restored.

## How goals work

Ask in Chat for ongoing work. Manage the saved goal in **Library → Goals**. Choose its source, tool access, model profile and schedule. A model-free monitor stores a baseline and compares public text. An AI goal uses working notes and recent runs, then reports progress, nothing new, a question, completion or a blocker. AI checks with Web or read-only MCP access require a successful source read for progress, completion or no change.

Each goal lives in `~/.breeze/goals/<id>/` with `goal.json`, `notes.md` and `runs.jsonl`. The check log keeps the latest 400 records, including deadlines, attempts, outcomes, sources, usage and errors. Today highlights current blockers. Library → Goals keeps the last gap in coverage visible after later successful checks. Review and snooze state lives in `briefing.json`. A proposed action waits for a decision, even after a restart. Review the full request and any proposed replacement data before approving.

Three consecutive errors stop a goal. Each goal has a daily run allowance and an optional token limit. Allowances are checked before starting another run. An in-flight run may exceed a token threshold. Limits reset by local calendar day.

## Access and storage

- Treat the API token as access to the entire notebook, configured accounts and approvals. Routes under `/api/` except health require the bearer token. It is generated in `~/.breeze/token` on first use. Keep the printed browser link private.
- The desktop, Vite and same-origin clients are allowed by default. Configure additional origins with `-allow-origin`. Use a trusted encrypted connection for remote access.
- Chats cannot look up notes set to **Only when I attach it**, local-only notes or archived notes. Project membership preserves each item’s permissions. Notes, conversation archives and worker summaries are local plaintext. Anyone with data directory access or the API token can read them.
- The built-in web fetcher rejects private and loopback network destinations. Local MCP programs run with the daemon’s account permissions. Only a numeric loopback model URL is accepted for local-only goals. Choose a model server you trust.
- HTML dashboards run in a sandboxed iframe with a restricted content policy. They can access their own JSON. Reading shared memory or a task list requires explicit user consent. An app could retain a copy or navigate its own frame to an external URL. Share only with apps you trust.
- Real-model chat updates **About me** without asking, with a receipt and Undo. It asks first if the reply used a web page, search result, connected service or attachment that Breeze read. Real-model chat asks for approval before saving notes, creating or editing goals, or reading or writing app content. Chat worker approval follows worker settings. Sharing selected reads with a worker always requires approval. Goal workers and external actions need a decision. Connected service reads and custom MCP tools explicitly listed in `read_only` can run unattended within their grants. Demo chat simulates delegation. Manually starting a CLI job in Goals runs the installed worker.

## Development

[Engineering notes](docs/engineering-notes.md) collect optional ideas outside the delivery plan.

```bash
make test       # gofmt check, go vet, go test -race
make check      # test + UI build + cargo check
npm --prefix ui test       # calendar file tests with Node 22.6 or newer
npm --prefix ui run dev   # Vite on :5173, proxied to breezed on :8787
```
