# Breeze

A personal AI assistant that you host yourself. Use whichever model you like, from your computer or phone, and keep your chats, notes and everything it makes on your own machine.

> **Work in progress.** Breeze is built for one person, and features and setup may change.

- **One place to work.** Ask a quick question or start in a folder. Keep the chat with its documents, edit them by hand, and carry on from your phone. A desktop directory can stay where it is.
- **Any model.** Use your ChatGPT plan, a model on OpenRouter, a local model or an installed agent. Switch in the middle of a chat, or ask another model the same question and compare.
- **Chats that keep going.** Say “tell me when fares to Lisbon drop” and the chat checks back on its own. It writes when something matters and stays quiet otherwise.
- **Artifacts.** Ask for a trip planner, a calculator or a small game. It opens beside the chat, and you change it by talking. Each one, with every version, is a plain HTML file that you own.
- **Memory you can read.** A short **About me** list follows you to every model. Decisions, lists and tasks go into Markdown notes. You choose which notes chats can use.
- **Undo instead of asking.** Changes to your notes and artifacts happen right away and can be undone. Breeze asks before it acts in a connected service, such as adding a calendar event.
- **Connections.** Search the web without any setup. Connect Gmail, Google Calendar, GitHub or your own MCP servers.

## The app

| Place | What it is for |
| --- | --- |
| **Chat** | Where nearly everything happens. |
| **Today** | A short briefing: what needs a decision, what is due and what changed. |
| **Library** | Your folders, documents, tasks, artifacts and chats that keep going. |

Try [working in a folder](docs/guide.md#folders), or read the [design and release checks](docs/workspaces.md).

## Install

[Download Breeze Desktop](https://github.com/lukemuz/breeze/releases/latest) and extract the archive for your computer. Open **Breeze** and choose **Try the demo without an account** or connect a model. The app opens in your browser. Leave it running to use your phone.

See [which download to choose, how to update and how to quit](docs/install.md). Until a release is published, build a preview with `make desktop` or use a desktop artifact from [Actions](https://github.com/lukemuz/breeze/actions/workflows/desktop.yml).

## Build from source

You need Git, Make, [Go](https://go.dev/dl/) 1.26 or newer and [Node.js](https://nodejs.org) 22.6 or newer. Breeze builds on Linux, macOS and Windows. The background service below is for Linux.

On Arch or Omarchy:

```bash
sudo pacman -S --needed git make go nodejs npm
```

To let Breeze read PDFs, add `poppler`. To store sign-ins and API keys, keep your desktop keyring running and unlocked. [Credential storage](docs/guide.md#credential-storage) covers other systems and computers without a desktop.

### Try it

```bash
git clone https://github.com/lukemuz/breeze.git
cd breeze
make dev
```

Open the link it prints, which looks like `http://127.0.0.1:8787/#token=…`. The browser remembers the token, so you need the link only once. Press Ctrl+C in the terminal to stop.

### Keep it running

Breeze can only check on things while it runs and the computer is awake. On Linux with systemd, stop the copy from the last step, then install it as a service:

```bash
make install-service
systemctl --user daemon-reload
systemctl --user enable --now breezed.service
```

It starts when you log in, at `http://127.0.0.1:8787`. If it asks for a token, use the one in `~/.breeze/token`. To start it with the computer, before you log in, also run `loginctl enable-linger`. Saved sign-ins may not work until the keyring is unlocked.

To see what it is doing, run `journalctl --user -u breezed -f`.

### Update

```bash
git pull
make install-service
systemctl --user daemon-reload
systemctl --user restart breezed.service
```

Your data stays where it is, and checks that were due in the meantime run after the restart. Copy `~/.breeze` first if you want a backup.

## Choose a model

Open **Settings → Model** and pick the default for new chats. The model name in the message box changes it for one chat.

| Option | What you need |
| --- | --- |
| **ChatGPT** | An eligible ChatGPT plan. Choose **Continue with ChatGPT** on the computer that runs Breeze. No API key. |
| **OpenRouter** | An API key. Gives you Claude, Gemini and many other models, billed by use. |
| **Claude Code or Antigravity** | Open the installed CLI on the host to sign in and choose a model. Enable it under **Installed agents**. [How native chat works](docs/guide.md#claude-code-and-other-clis) |
| **Local** | An OpenAI-compatible server such as Ollama, llama.cpp or LM Studio. Enter its address without `/v1`, for example `http://127.0.0.1:11434`. |

For Breeze tools and background work, choose a tool-capable model on ChatGPT, OpenRouter or Local. To look around without one, choose **Try Demo**, which gives scripted replies. [More about models](docs/guide.md#choose-a-model), including handing long jobs to Claude Code or Codex.

## On your phone

Breeze installs from the browser on an iPhone (iOS 16.4 or newer) or Android phone, with no app store. The phone shows what your computer is running, so the computer has to be on. [Tailscale](https://tailscale.com/download) gives Breeze a private HTTPS address that only your own devices can reach.

1. On the computer that runs Breeze, install Tailscale and sign in. These commands also work on Arch and Omarchy.

   ```bash
   curl -fsSL https://tailscale.com/install.sh | sh
   sudo tailscale up
   sudo tailscale serve --bg 8787
   ```

   The last command may print a link for turning on HTTPS. Open it, then run the command again. The address keeps working after a restart.
2. Install Tailscale on your phone and sign in with the same account.
3. In Breeze on the computer, open **Settings → Connect a phone → Set up a phone** and scan the code with your phone's camera.
4. On an iPhone, follow the steps to add Breeze to your Home Screen and open it from there. If it asks for a code, enter the one shown.
5. Choose **Turn on** when Breeze offers notifications.

Turn off Wi-Fi and try a conversation before you leave. If the host becomes unreachable, Breeze keeps the text of an unsent draft on that device. Reattach files after a reload. Breeze checks delivery if a connection drops during Send. It never sends a late draft on its own.

Each paired phone has a separate credential. You can sign it out under **Settings → Connect a phone** even if notifications are off. Pair only devices you trust with your chats, files and approvals. Use the desktop for server settings and linking directories.

Using your own HTTPS proxy instead? Enter its address under **Settings → Connect a phone → Use a different address**. If the proxy rewrites the Host header, start `breezed` with `-allow-origin https://<address>`. Breeze ignores `X-Forwarded-Host` for origin checks.

On a computer, Chrome and Edge can also **Install** Breeze as an app. In Safari, choose **File → Add to Dock**.

## Your data

The host keeps Breeze data in `~/.breeze`. To back it up, stop Breeze and copy that folder. Back up linked directories separately. Device drafts and navigation preferences live in that browser.

| Path | Contents |
| --- | --- |
| `chats.db` | Conversations and send receipts |
| `projects.json` | Folder names and directory links |
| `devices.json` | Paired devices and credential digests |
| `notebook/` | Notes and tasks, as Markdown files |
| `memory/profile.md` | About me |
| `artifacts/` | Artifacts as HTML files, with every version in `versions/` |
| `settings.json` | Settings, with saved keys encrypted |
| `token` | The key to your Breeze |

Breeze has no server of its own. What you send, and the notes and tool results a chat uses, go to the model you picked. Search terms go to the search service. With a local model, no AI company receives your chats, but searches, opened links and connected services still go out.

Worth knowing:

- **The token opens everything:** your notes, your connected accounts and your approvals. Keep it and the link that contains it private. Keep Breeze on its default local address and use Tailscale or another encrypted connection to reach it from elsewhere.
- **Chats and notes are not encrypted on disk.** Anyone who can read `~/.breeze` can read them.
- **Chats respect each note's setting.** They cannot look up archived notes or notes set to **Never** or **Only when I attach it**.
- **Artifacts run in a sandbox** without access to your token or chats, and ask before they see your tasks or About me. One could still keep what you share with it, or lead its own frame to another site, so share only with artifacts you trust.
- **Text from outside is treated with care.** If a reply read a web page, a file or a connected service, Breeze asks before changing About me or a note that every chat reads. See [what needs your OK](docs/guide.md#what-needs-your-ok).
- **Chats that keep going follow the same rules.** They can read from the services you turned on while you are away, and wait for you before acting in one, unless you allowed that for the chat.
- **Local tools have your permissions.** Custom MCP servers and CLI workers run as your user account. The built-in web reader refuses private network addresses.

[Connections](docs/connectors.md) covers connected accounts and what each one can do.

## Development

`breezed` in `cmd/` and `internal/` is a Go service built on [luft](https://github.com/lukemuz/luft). It owns the data, scheduling, approvals and the HTTP and WebSocket API. `ui/` is the React and TypeScript app.

```bash
make check                # gofmt, go vet, Go tests with -race, and the UI build
npm --prefix ui test      # UI tests
make all && npm --prefix ui run test:devices  # Chromium on loopback with a temporary demo host
npm --prefix ui run dev   # UI on :5173 with live reload, using breezed on :8787
```

`./bin/breezed -h` lists the startup options. Each also has an environment variable, except `-provider`. `BREEZE_PROVIDER`, `BREEZE_LOCAL_URL`, `BREEZE_LOCAL_MODEL` and `BREEZE_OPENROUTER_MODEL` set the first-run defaults, and `OPENROUTER_API_KEY` supplies a key without saving it.

## License

[MIT](LICENSE)
