# Using Breeze

[Install or update Breeze](install.md) on your computer. For Gmail, Calendar, GitHub and your own tools, see [Connections](connectors.md).

## Start here

1. Pick a model in **Settings → Model**, then ask something in **Chat**.
2. Ask for something to keep: “Make a packing list for Denver.” It appears in the chat with checkboxes, and in **Library**.
3. Ask for something to watch: “Tell me when Godot 5 ships.” A bar at the top of the chat shows when Breeze looks next.
4. Ask for something to use: “Make me a tip calculator.” It opens beside the chat.

## Choose a model

**Settings → Model** sets the default for chats. Choose ChatGPT, OpenRouter, Local or an installed agent. The [README](../README.md#choose-a-model) says what each one needs.

- **Switch in one chat:** choose the model name in the message box. The list covers your ChatGPT plan, local server, enabled agents and OpenRouter models with prices. Star the ones you use most. The new model receives the earlier messages.
- **Compare answers:** the round arrow under the latest answer opens **Retry** and **Retry with another model…**. Step between answers with **‹ 1/2 ›**. The chat continues from the one you can see. An answer that changed something can't be retried, so send a follow-up instead.
- **Reword a message:** choose the pencil under it. **‹ 1/2 ›** brings back the earlier wording and everything after it.
- **Long chats:** when a chat outgrows the model, Breeze has the oldest messages condensed and sends that instead. You still see and can search the originals.

Switching from a local to a hosted model sends it the earlier conversation too. Breeze never switches providers by itself when one fails.

### ChatGPT plan

Choose **Continue with ChatGPT** on the computer that runs Breeze and sign in there. Your plan's limits apply, and **Manage usage** shows them. Breeze can't read your ChatGPT conversations.

**Let Breeze use your plan while you’re away** starts on. Turn it off if chats should use the plan only while you're there. Breeze is meant to use your own plan for you alone.

### Credential storage

Breeze encrypts saved keys and sign-ins using the system keyring. Keep Keychain on macOS, Credential Manager on Windows or Secret Service on Linux unlocked. Existing Linux vaults created with `secret-tool` still use it for lookup.

On a Linux computer without a desktop, set `BREEZE_CONNECTION_KEY_FILE` to the full path of a file with 32 random bytes and mode `0600`, outside `~/.breeze`:

```bash
(umask 077; head -c 32 /dev/urandom > ~/.breeze-key)
```

Set it wherever Breeze starts, including the service. If you lose the key, you have to sign in and enter your API keys again. A key supplied as `OPENROUTER_API_KEY` is never saved.

### Claude Code and other CLIs

**To chat directly**, open `claude` or `agy` on the computer running Breeze, sign in, then pick a model in Breeze. In **Settings → Model → Installed agents**, enable the agent in the picker or choose **Make default**. Use the model button under each enabled agent to set its default. Type `/model` to change just the current chat. Breeze asks each installed CLI for its available models and keeps the CLI default as an option. The app looks for the CLI on PATH. Keep it up to date. If it’s missing, check **Settings → Coding CLIs** and restart Breeze. Detection checks for a command, so it can’t confirm that the CLI is signed in.

Send a message from the desktop or a paired phone. The host runs the [Claude Code CLI](https://code.claude.com/docs/en/headless) or [Antigravity CLI](https://antigravity.google/docs/cli/headless/) for that turn. The agent sees your conversation as text, About me, shared documents, approved file previews and the [linked paths in scope](project-access.md). It can keep its own history. Its model, account, billing and terms apply. Breeze does not handle its login. Review [Anthropic’s terms for running Claude Code](https://code.claude.com/docs/en/legal-and-compliance) before distributing it with a product.

Breeze resumes the specific agent session on the next message, including after restarting the host. A model or permission mode switch, a change to shared context, an edit or a retry starts a new session with the current conversation. Earlier images are marked as unavailable and long history may be shortened. If a CLI session expires, retry to start a new one. Removing a document cannot erase earlier replies or the CLI’s own history.

**For Breeze tools**, choose ChatGPT, OpenRouter or Local. These use the built-in Luft library with Breeze’s approvals, connected services, notes, artifacts, supported images and background checks. OpenRouter needs only its own key. No coding CLI is required. Installed agents use their own tools in project chats. Choose **Ask me** for native permission prompts or **Approve for me** to let the selected agent review actions in auto mode. Either mode can still ask you. Only use CLIs and local configurations you trust.

**For a coding job**, use a model with Breeze tools. Breeze can hand coding and long research to a CLI you have installed and signed in to, such as Claude Code or Codex. Enable it in **Settings → Coding CLIs**, check the folder and permissions, and choose it under **Delegate substantial work** to have Breeze use it more readily. It runs as your user account with its own sign-in and limits.

To let Claude Code or Codex read from your connected services during a job, also turn on **Allow requests for Breeze tools · read only**. Breeze asks you each time, and the access ends with the job. It never includes writing.

Jobs are under **Library → Ongoing → Coding CLI jobs**, and in the activity indicator at the top left while they run.

## Folders

Start with **New chat** for a quick question. Try **Plan**, **Decide** or **Surprise me** for an editable prompt. Inside a folder, try **Catch me up** or **Find a decision**. **Keep together** files that conversation and the documents it created in a new or existing folder. You can also use **+** beside **Library**.

| Desktop | Phone |
| --- | --- |
| ![A Lisbon itinerary and a draft asking to reschedule the museum](images/folder-desktop.png) | ![The same itinerary with a separate phone draft](images/folder-phone.png) |

These screenshots show the same trip on two screens with different drafts. Both use a test model.

- **New folder** keeps Markdown documents in Breeze. Choose a color now or change it later in **Folder options → Name and color**. Choose **New document** or have the model create one. Open it, edit directly or use the same message box to request a change. **History** shows earlier text. **Undo** returns to the previous edit.
- **Add existing folder** in the sidebar or Library lets you browse this computer or enter a path such as `~/Projects`. Choose **Add to Library** to link it in place. Breeze uses the directory name unless you enter another name. This lets paired devices browse its visible files too. Preview an individual UTF-8 file up to 64 KiB. For a tracked file in a Git repository, **Git diff** compares it to HEAD in one block. Sending from a preview asks before sharing the file and any selected comparison. If it changed, refresh it first. **Unlink directory** leaves the originals alone. Breeze keeps its notes and history separately.
- **Work here** beside a subdirectory opens a project with its own chats and documents. Browse as deep as you need. Only the branch you choose appears in the sidebar. Use **Folder options → Close project** to hide it, then choose **Work here** again to return. Claude Code and Antigravity start in that project for its chats. Use **Run installed agents here** to select a directly linked repository or return to browsing. Unlinking the parent removes the branch from the agent’s linked paths and stops affected turns.
- **Open in file manager** in Breeze Desktop opens the Markdown notes directory from Library or the selected folder on disk. In a linked folder, **Show notes on disk** opens the separate folder for Breeze documents.
- **Add context** keeps a decision or preference with that folder. Give it a descriptive title. You can edit it like any other document. Use **Context** or **Using** above the composer to see the live material and start a fresh chat here. Uploaded files are snapshots.
- **Switch models** from the composer. Review the destination before sharing a conversation with a different model. A previous answer or summary can still quote text that you later removed. Scheduled checks keep their original model. You can stop a check and start one with different settings.
- **Continue** on a paired phone takes you to the last desktop chat or document. Your phone keeps its own draft. Return inserts a line break on a touch keyboard. Tap the arrow to send.

Breeze asks for approval before delegating a job in a linked directory. The coding CLI has its own permissions and may access more than the current folder. Review its brief and working directory before approving.

## Chat

- Type `/` at the start of the composer to see Breeze commands. Use the arrow keys and Enter or click a command. Escape dismisses the list. Try `/model`, `/new`, `/library`, `/search`, `/today`, `/settings`, `/notes` or `/attach`.
- In the chat’s **…** menu, **Archive** keeps the conversation for later. **Delete chat** permanently removes its messages, alternate versions, attachments and scheduled checks from Breeze after confirmation. To delete an archived chat, open it under **Archived chats**. Saved notes, memory and artifacts remain. External services and installed agents may retain their own history.
- **Find a chat:** the list is beside the conversation, or behind the top-left button on a phone. **Ctrl+K** (**⌘K** on a Mac) finds folder and document titles and searches every chat, archived ones included. Model searches stay in the current folder. Use quotes for an exact phrase. You can also just ask Breeze what you discussed.
- **Attach:** choose **+**, paste a screenshot or drop in files. Up to four per message: images up to 4 MB, PDFs up to 6 MB (these need `pdftotext`) and text files.
- **Attach a note:** also under **+**. Breeze reads its current text with every message until you remove it.
- **Speak:** choose the microphone or press **Alt+V**. This uses your browser's speech recognition, or a server of your own set in **Settings → Voice input**.
- **Keep an answer:** the bookmark under it saves it as a note or a decision.

### Web search

Chats can search the web without any setup. **Settings → Web search** chooses how:

| Setting | What happens |
| --- | --- |
| Automatic | ChatGPT and OpenRouter models use their provider's search. Local models use Brave if you saved a key, otherwise Exa's free service. |
| Exa | Every model uses Exa's free service, which has a usage limit. |
| Brave | Every model uses your [Brave Search API](https://brave.com/search/api/) key. |
| Off | No searching. Breeze can still open links. |

OpenRouter [charges for each search](https://openrouter.ai/docs/guides/features/server-tools/web-search). One reply makes at most five.

## Chats that keep going

Ask in any chat, in your own words. Breeze decides when to look again from what you asked. Correct it the same way: “only on weekdays” or “stop telling me about layovers”.

- **You start it.** If you didn't ask, Breeze has to ask you first.
- **You can see it.** The bar at the top shows what it is doing, when it looks next and what recent checks found. **Library → Ongoing** lists every chat that keeps going.
- **You can end it.** Use **Check now**, **Pause** or **Stop**, or say so. Archiving the chat also stops it.
- **It notices when you lose interest.** After five updates you haven't opened, over at least three days, it pauses and asks.

It writes only when it has something for you. If checks keep failing, it tells you after the third and tries less often.

Each check uses your model's allowance. A chat checks at most every five minutes and 48 times a day, with the notes and tools selected for the check. Times are in the time zone of the computer that runs Breeze.

### Notifications

Turn them on for each device in **Settings → Notifications**. On an iPhone, [add Breeze to the Home Screen](../README.md#on-your-phone) first.

You hear about approvals, news in a chat and answers that took a while, but not while you're using Breeze somewhere. **Quiet hours** hold back what isn't urgent. Messages pass through your browser maker's push service, encrypted. Chat titles and message details are hidden by default.

## What Breeze remembers

**About me** is a short list of facts and preferences that every model receives. Breeze adds to it as you talk and shows **Remembered** with an **Undo**. Read or edit it in **Library → All notes**.

**Notes** hold the rest: decisions, lists, plans and tasks. Ask Breeze to save something, or press **Ctrl+Shift+Y** (**⌘+Shift+Y**) anywhere to write a quick note. Each note says when Breeze can use it:

| Setting | What it means |
| --- | --- |
| Only when I attach it | The default for notes you write. |
| When it's relevant | Chats in the same folder can look it up and change it. New folder documents and notes Breeze saves start here. |
| Folder context | Included with every message in this folder. Keep it short. |
| Never | Kept from every chat. |

**Tasks** are checkboxes in notes, such as `- [ ] Call the movers @2027-04-02`. They show up in Today, **Library → Tasks** and the chat, and ticking one anywhere changes the note.

Chats outside a named folder share the Library root. Your personal About me profile is shared across folders. The global Today view can also summarize shared tasks from across the Library if you enable that feature.

Notes are Markdown files in `~/.breeze/notebook/`. Earlier versions are in `~/.breeze/history/notes/` and can be opened from the note. Keep the file names, because links use them.

## What needs your OK

Breeze does what you can undo right away, and asks before the rest.

| Breeze does | Your say |
| --- | --- |
| Save or change a note or artifact | Done right away, with **Undo** under the reply. |
| Read from a connected service you turned on | Done right away. |
| Act in a connected service, such as adding an event | Asks. Choose **Allow once** or **Always in this chat**. |
| Start a CLI job | Asks, unless you turned that off for the CLI. Sharing connected reads with it always asks. |
| Keep going on something you didn't ask for | Asks. |
| Change **About me**, or a note set to **Folder context**, after reading the web, a file or a connected service | Asks, because that text could carry someone else's instructions into later chats. |

The same rules apply while you're away. Breeze notifies you and waits.

- **Undo** takes back one change and keeps later ones where it can. Breeze remembers what you undid and doesn't save it again in that chat.
- **Always in this chat** covers one tool in one chat. End it with the plug in the message box, then **Ask again**.
- **Edit** in an approval lets you change what will be sent before you allow it.
- If something fails halfway through an action, check the service itself before asking again.

## Artifacts

An artifact is a small app or page that Breeze makes for you, such as a trip planner, a calculator, a chart or a game. Ask for one, then keep chatting to change it.

- **Where it opens:** beside the chat on a computer. On a phone, tap its card for full screen, then go back to ask for changes. All of them are in **Library → Artifacts**.
- **Versions:** step through them with **‹ 2/3 ›**. Trying an old one saves nothing. **Use this version** makes it the newest. Breeze keeps the last 200.
- **The files are yours:** an artifact is an HTML file such as `~/.breeze/artifacts/trip.html`, with its versions in `artifacts/versions/trip/`. Edit it in any editor and your edit becomes a version.
- **Save a copy**, in the **⋯** menu, gives you one HTML file with its data that opens in any browser without Breeze. Shared tasks and About me don't work in a copy, and the Files preview on an iPhone may not run it.

### If you edit the code

Artifacts have no network access, so everything has to be inside the file.

| Call | What it does |
| --- | --- |
| `await breeze.getData()`, `await breeze.setData(object)` | Loads and saves the artifact's own JSON. **Edit HTML → Restore data** goes back one change. |
| `await breeze.getTasks()` | Tasks from the list the user chose to share, as `{line, text, due?, done}`. Empty until then. |
| `await breeze.setTaskDone(line, boolean)` | Ticks a shared task. |
| `await breeze.readMemory('profile')` | Asks to read About me. |

Show task text with `textContent`. Breeze sets `data-theme` to `light` or `dark` on `<html>`, and an artifact that ignores it stays dark.

## Today

Today gathers what waits for your approval, the day's meetings and tasks, chats with news and checks that failed. Expand an item to act on it, snooze it or mark it reviewed. All of this works without a model.

**Settings → Model → Generate a daily briefing for Today** adds a short written summary. It sends your shared tasks and chat news to the model, but not private notes or local mail and calendar details.

For a report from your accounts, [connect them](connectors.md) and ask in Chat:

> Every morning at 8, check Gmail and Google Calendar. Tell me what needs a reply before noon, what to prepare for and what you couldn't check.

## Your own instructions

Breeze follows short [Markdown guides](../internal/engine/skills) for `briefing`, `decisions`, `inbox`, `meetings`, `research`, `shopping` and `travel`. To change one, put your version in `~/.breeze/skills/` under the same name, for example `travel.md`. Delete it to go back to the original. A guide can't give Breeze access to anything.
