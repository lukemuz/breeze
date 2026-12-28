# Breeze

A personal AI assistant that you host yourself. Use whichever model you like, from your computer or phone, and keep your chats, notes and everything it makes on your own machine.

[Install Breeze](#install) · [User guide](docs/guide.md)

![A Breeze folder with a shared itinerary](docs/images/folder-desktop.png)

- **One chat for everything.** Just start typing. Ask about your day, then have the same chat fix a failing test, keep an eye on it and tell you when it breaks. It asks once before it works in a folder on your computer. Carry on from your phone.
- **Any model, for anything.** Use your ChatGPT plan, a model on OpenRouter, a local model or an installed agent such as Claude Code. Each one can chat, work on your code and use your notes. Switch in the middle of a chat, or ask another model the same question and compare.
- **Work in the background.** Say “tell me when fares to Lisbon drop” and the chat checks back on its own. Longer work gets a chat of its own and reports back.
- **Artifacts.** Ask for a trip planner, a calculator or a small game. It opens beside the chat, and you change it by talking. Each one, with every version, is a plain HTML file that you own.
- **Memory you can read.** Everything Breeze remembers is a Markdown note, including **About me**, which every chat reads. You choose which notes chats can use.
- **Undo instead of asking.** Changes to your notes and artifacts happen right away and can be undone. Breeze asks before it acts in a connected service, such as adding a calendar event.
- **Connections.** Search the web without any setup. Connect Gmail, Google Calendar, GitHub or your own MCP servers.

## The app

| Place | What it is for |
| --- | --- |
| **Chat** | Where nearly everything happens. |
| **Today** | A short briefing: what needs a decision, what is due and what changed. |
| **Library** | Your notes, folders, tasks, artifacts and chats that keep going. |

Try [working in a folder](docs/guide.md#folders).

## Install

Build Breeze Desktop from source on Linux, macOS or Windows. You'll need [Git](https://git-scm.com/downloads), [Go 1.26+](https://go.dev/dl/) and [Node.js 22.6+](https://nodejs.org/) with npm.

```sh
git clone https://github.com/lukemuz/breeze.git
cd breeze
node setup.mjs
```

Setup builds a standalone app in `bin`. Open it whenever you want to use Breeze.

| System | Run from the `breeze` folder |
| --- | --- |
| Linux | `./bin/Breeze` |
| macOS | `open bin/Breeze.app` |
| Windows (PowerShell) | `.\bin\Breeze.exe` |

Your browser opens and signs you in. [Connect a model](#choose-a-model) or choose **Set up later** to browse your Library. Closing the tab leaves Breeze running. Choose **Settings → Quit Breeze** to stop it.

See [installation help](docs/install.md), [how to update](docs/install.md#update) or [run at login on Linux](docs/install.md#linux-service).

## Choose a model

Open **Settings → Model** and pick the default for new chats. The model name at the message box changes it for one chat.

| Option | What you need |
| --- | --- |
| **ChatGPT** | An eligible ChatGPT plan. Choose **Continue with ChatGPT** on the computer that runs Breeze. No API key. |
| **OpenRouter** | An API key. Gives you Claude, Gemini and many other models, billed by use. |
| **Claude Code, Codex or Antigravity** | Sign in to the installed CLI on the computer that runs Breeze, then turn it on under **Installed agents**. [How agents work](docs/guide.md#installed-agents) |
| **Local** | An OpenAI-compatible server such as Ollama, llama.cpp or LM Studio. Enter its address without `/v1`, for example `http://127.0.0.1:11434`. |

Choose a model that can use tools. [More about models](docs/guide.md#choose-a-model).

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

Each paired phone has a separate credential. You can sign it out under **Settings → Connect a phone** even if notifications are off. A paired phone can approve work and turn on **Approve for me**, just like the computer, so pair only devices you trust with your chats, files and approvals. Use the desktop for server settings and linking directories.

Using your own HTTPS proxy instead? Enter its address under **Settings → Connect a phone → Use a different address**. If the proxy rewrites the Host header, start `breezed` with `-allow-origin https://<address>`. Breeze ignores `X-Forwarded-Host` for origin checks.

On a computer, Chrome and Edge can also **Install** Breeze as an app. In Safari, choose **File → Add to Dock**.

## Your data

In Breeze Desktop, choose **Library → Add existing folder** to link a directory such as `~/Projects` or `~/git_repos`. Files stay in place. Choose **Work here** beside a subfolder for a project with its own chats and notes. **Open in file manager** opens your saved notes from Library or the original directory from a linked folder.

Your notes and artifacts are ordinary files in `Documents/Breeze`. The host keeps the rest in `~/.breeze`. To back Breeze up, stop it and copy both folders. Back up linked directories separately. Device drafts and navigation preferences live in that browser.

| Path | Contents |
| --- | --- |
| `chats.db` | Conversations and send receipts |
| `projects.json` | Folder names and directory links |
| `devices.json` | Paired devices and credential digests |
| `notes.json`, `folders.json` | Which file in `Documents/Breeze` is which note or folder, and what chats may read |
| `history/` | Earlier versions of notes |
| `artifacts/` | What Breeze knows about each artifact, with every version in `versions/` |
| `settings.json` | Settings, with saved keys encrypted |
| `token` | The key to your Breeze |

Breeze has no server of its own. What you send, and the notes and tool results a chat uses, go to the model you picked. Search terms go to the search service. With a local model, no AI company receives your chats, but searches, opened links and connected services still go out.

Worth knowing:

- **The token opens everything:** your notes, your connected accounts and your approvals. Keep it and the link that contains it private. Keep Breeze on its default local address and use Tailscale or another encrypted connection to reach it from elsewhere.
- **Chats and notes are not encrypted on disk.** Anyone who can read `~/.breeze` and `Documents/Breeze` can read them, and a service that syncs your Documents copies your notes too.
- **Chats respect each note's setting.** They cannot look up archived notes or notes set to **Never** or **Only when I attach it**.
- **Artifacts run in a sandbox** without access to your token or chats, and ask before they see your tasks or About me. One could still keep what you share with it, or lead its own frame to another site, so share only with artifacts you trust.
- **Text from outside is treated with care.** If a reply read a web page, a file or a connected service, Breeze asks before changing About me or a note that every chat reads. See [what needs your OK](docs/guide.md#what-needs-your-ok).
- **Chats that keep going follow the same rules.** They can read from the services you turned on while you are away, and wait for you before acting in one, unless you allowed that for the chat.
- **Local tools have your permissions.** Custom MCP servers and installed agents run as your user account. On Linux, commands from other models run in a sandbox, and Breeze asks before running one outside it. The built-in web reader refuses private network addresses.

[Connections](docs/connectors.md) covers connected accounts and what each one can do.

## Development

`breezed` in `cmd/` and `internal/` is a Go service built on [luft](https://github.com/lukemuz/luft). It owns the data, scheduling, approvals and the HTTP and WebSocket API. `ui/` is the React and TypeScript app.

For development, install Make as well. Run `make dev` to serve the UI with the standalone daemon. Open the private link it prints and press Ctrl+C to stop. Quit Breeze Desktop first so the port is free.

```bash
make check                # gofmt, go vet, Go tests with -race, and the UI build
npm --prefix ui test      # UI tests
npm --prefix ui run test:install  # Linux and Chromium, after node setup.mjs
make all && npm --prefix ui run test:devices  # Chromium on loopback with a temporary test host
npm --prefix ui run dev   # UI on :5173 with live reload, using breezed on :8787
```

`./bin/breezed -h` lists the startup options. Each also has an environment variable, except `-provider`. `BREEZE_PROVIDER`, `BREEZE_LOCAL_URL`, `BREEZE_LOCAL_MODEL` and `BREEZE_OPENROUTER_MODEL` set the first-run defaults, and `OPENROUTER_API_KEY` supplies a key without saving it.

## License

[MIT](LICENSE)
