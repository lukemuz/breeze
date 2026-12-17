# Breeze

A personal assistant that keeps working on things for you, with the model of your choice.

You chat with Breeze like any assistant. You can also hand it **goals** ("watch the Tauri changelog
and tell me when v3 ships", "tell me if a flight to Tokyo in April drops under $700"). Breeze checks
on each goal in the background on its own schedule, keeps notes, and only interrupts you when
something changed, it needs a decision, or it got stuck. Your memory is plain Markdown on your own
machine, and you pick the model: OpenRouter, a local model, or a demo mode that needs no key.

- **`breezed`** is a single Go binary built on [`luft`](https://github.com/lukemuz/luft). It
  holds memory, goals, chat, artifacts and the background runner, and serves an HTTP + WebSocket API.
- **`ui/`** is a React + TypeScript + Tailwind app: Chat, Today, Goals, Artifacts and Settings.
- **`src-tauri/`** is a Tauri v2 desktop shell that bundles `breezed` as a sidecar.

See [docs/goals.md](docs/goals.md) for the design and roadmap.

## Quickstart

```bash
make            # builds bin/breezed and ui/dist (needs Go and Node)
make dev        # runs breezed serving the UI
```

`breezed` prints a link like `http://127.0.0.1:8787/#token=…`. Open it once; the UI saves the token.
Then pick a model under **Settings → Model**, or start in demo mode with `-provider mock`.

### Desktop app

```bash
make desktop    # needs Rust; copies breezed to src-tauri/binaries/breezed-<target-triple>
./src-tauri/target/release/breeze-desktop
```

The desktop app creates the token if needed, starts its bundled `breezed` on `127.0.0.1:8787`
(unless one is already running) and stops it on exit. You don't need to copy a token.

### Models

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

You can change the provider, model and keys later in Settings.

### Phone notifications

Breeze pushes goal updates through [ntfy](https://ntfy.sh). Install the ntfy app, subscribe to a
long, random topic, and paste the topic URL into **Settings → Phone notifications**. You can set quiet
hours (only "needs you" and "stopped" get through) and choose whether pushes include details.
Public ntfy topics can be read by anyone who knows the name, so use a random one or your own server
with a token.

### Other devices (Tailscale)

```bash
./bin/breezed -static ui/dist
tailscale serve https / http://127.0.0.1:8787
```

Open `https://<machine>.<tailnet>.ts.net/#token=<contents of ~/.breeze/token>` on your phone. If you
serve the UI from somewhere else, allow that origin with `-allow-origin https://…`.

## How goals work

A goal has an objective, an optional "done when", the tools it may use (web, memory), and a check
window (for example every 6h to 1d). On each run the model reads the goal's notes and recent runs,
does its checking, and must file a `goal_report`. The outcome is one of progress, nothing new,
needs you, done, or blocked, and the report says when to check next. Breeze then:

- surfaces progress in **Today** (and pushes to your phone) only when the summary is new;
- stays quiet when nothing changed;
- asks you when it needs a decision, then picks up again with your answer;
- backs off on errors and stops the goal after three in a row, telling you why;
- caps runs per goal per day.

You can create goals from chat ("keep an eye on…") or from the Goals tab. Each goal's notes,
history, schedule and tools are visible and editable there. Data lives in `~/.breeze/goals/<id>/`
as `goal.json`, `notes.md` and `runs.jsonl`.

## Security model

- Every `/api/*` route except `/api/health` requires the bearer token from `~/.breeze/token`
  (created with mode 0600 on first run; override with `-token` or `BREEZE_TOKEN`).
- CORS is answered only for the desktop shell, the Vite dev server, same-origin, and origins you pass
  with `-allow-origin`. The WebSocket checks `Origin` too.
- Artifacts (model-written HTML dashboards) run in a sandboxed iframe with an opaque origin and a
  CSP that blocks network access. They never see the token. They can only read and write their own
  saved data and read memory, through `breeze.getData()`, `breeze.setData()` and
  `breeze.readMemory()`.
- Web tools refuse private, loopback, link-local and Tailscale (CGNAT) addresses, checked after DNS
  resolution.
- CLI workers (`claude`, `codex`, `agy`) only run when enabled, only inside the workspace folder, and
  ask for approval when delegated from chat (configurable). Prompts can't be read as CLI flags.

Known limits: an artifact can still navigate its own frame to an external URL, which could leak
data it has read. Treat artifacts like any other model output.

## Development

```bash
make test       # gofmt check, go vet, go test -race
make check      # test + UI build + cargo check
npm --prefix ui run dev   # Vite on :5173, proxied to breezed on :8787
```
