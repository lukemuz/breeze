# Using Breeze

[Install or update Breeze](install.md) on your computer. For Gmail, Calendar, GitHub and your own tools, see [Connections](connectors.md).

## Start here

1. Pick a model in **Settings → Model**, then ask something in **Chat**.
2. Ask for something to keep: “Make a packing list for Denver.” It appears in the chat with checkboxes, and in **Library**.
3. Ask for something to watch: “Tell me when Godot 5 ships.” A bar at the top of the chat shows when Breeze looks next.
4. Ask for something to use: “Make me a tip calculator.” It opens beside the chat.

## Choose a model

**Settings → Model** sets the default for chats. Choose ChatGPT, OpenRouter, Local or an installed agent. The [README](../README.md#choose-a-model) says what each one needs.

- **Switch in one chat:** choose the model name at the message box. The list covers your ChatGPT plan, local server, enabled agents and OpenRouter models with prices. Star the ones you use most, and choose **Hide** beside a provider you no longer use. The new model receives the earlier messages.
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

### Installed agents

Breeze can use Claude Code, Codex and Antigravity if they are installed on the computer that runs it. Sign in to each one in a terminal first, then turn it on in **Settings → Model → Installed agents**. After that, it appears in the model picker with its own models.

An agent keeps its own tools, instructions, sign-in and usage limits. Breeze adds your notes, chats, artifacts, web search and connected services. In a project, Claude Code also loads your own settings, hooks, skills and MCP servers, as it does in a terminal. Read [Anthropic's terms for running Claude Code](https://code.claude.com/docs/en/legal-and-compliance) before distributing it with a product.

In a folder, type `/` to see the agent's own commands and your skills under Breeze's, such as `/compact` or Claude Code's `/code-review`. Pick one, add to it if you like, and send it. Breeze leaves out commands that only make sense in a terminal, such as `/clear`, and ones that change an agent's own settings. Codex shares only `/review`, `/compact` and its skills with other apps.

`/effort high` sets how hard the model thinks in that chat until you change it. `/effort auto` goes back to the agent's own setting. Most Antigravity models have one level each, so there it switches to the matching model. The levels are also at the top of the model picker, and the message box shows the one in use.

Until a chat [works in a folder](#work-on-files), agents can only look. Claude Code and Codex are limited to your linked folders.

## Folders

Start with **New chat** for a quick question, or press **Ctrl+Shift+O** (**⌘+Shift+O** on a Mac). It starts in the folder on screen, if there is one. Choose the folder's name above the message box to start somewhere else. You never have to pick a folder first, because a chat can [pick one up](#work-on-files) when it needs to. Try **Plan**, **Decide** or **Surprise me** for an editable prompt. Inside a folder, try **Catch me up** or **Find a decision**. You can also use **+** beside **Library**.

**The folder a chat is in** is named above the message box. Choose it to put the chat in another folder, at any point in the conversation. The list also has **No folder**, **Another folder on this computer** and **New folder**. From the next message on, Breeze works there, with that folder's own permissions. Notes and pages the chat made outside any folder come along. What it made in a folder stays there.

| Desktop | Phone |
| --- | --- |
| ![A Lisbon itinerary and a draft asking to reschedule the museum](images/folder-desktop.png) | ![The same itinerary with a separate phone draft](images/folder-phone.png) |

These screenshots show the same trip on two screens with different drafts. Both use a test model.

- **New folder** keeps Markdown notes in Breeze. Choose a color now or change it later in **Folder options → Name and color**. Choose **New note** or have the model create one. Open it, edit directly or use the same message box to request a change. **History** shows earlier text. **Undo** returns to the previous edit.
- **Add existing folder** in the sidebar or Library links a directory on this computer, such as `~/Projects`. Files stay in place, and paired devices can browse them. Open a file to ask about it. It goes with your next message, and the line above the message box says so. For a tracked file in a Git repository, **Git diff** compares it to HEAD. **Unlink directory** leaves the originals alone.
- **Work here** beside a subdirectory opens a project with its own chats and notes. Use **Folder options → Close project** to hide it, and **Work here** again to return.
- **Open in file manager** in Breeze Desktop opens the Markdown notes directory from Library or the selected folder on disk. In a linked folder, **Show notes on disk** opens the separate folder for Breeze notes.
- **Add context** keeps a decision or preference with that folder. Give it a descriptive title. You can edit it like any other note. Use **Context** or **Using** above the composer to see the live material and start a fresh chat here. Uploaded files are snapshots.
- **Continue** on a paired phone takes you to the last desktop chat or note. Your phone keeps its own draft. Return inserts a line break on a touch keyboard. Tap the arrow to send.

### Work on files

Any chat can work on files in the folders you linked, with any model. Just ask, such as “are the tests passing in website?”. The first time, Breeze asks **Work in website?** and then goes on in the same chat. It can move to another folder the same way. A chat you start in a linked folder works there from the beginning.

The folder it works in is above the message box. Choose another one there, or **No folder**, to end that. Breeze then has to ask before it goes back. Reading linked folders needs no question, except for files that may hold passwords.

Choose how much to be asked beside the folder's name, even while it works. This belongs to one folder and does not follow the chat to the next:

| Setting | What happens |
| --- | --- |
| **Ask me first** | Breeze shows each edit as a diff, and each command, before it happens. **Always in this chat** stops asking about that one thing, also after you switch models. Antigravity edits files in the project without asking, so this reads **Ask before commands** for it. Agents also skip questions about what you already allowed in their own settings. |
| **Approve for me** | Edits and sandboxed commands run right away. Installed agents use their own auto mode. You can also choose this when Breeze asks, on your computer or a paired phone. |

New chats and tasks start with what you chose on the folder's page, and so does a chat that picks the folder up. Projects inside a folder follow that folder until you choose something else there. A chat that already started keeps its own setting.

- **Sandbox:** on Linux with `bubblewrap` installed, commands from models without their own tools can change only the project, have no network and can't see the rest of your home folder. Breeze always asks before running one outside the sandbox, such as `git commit`. Without a sandbox, it asks about every command.
- **Steps:** open the steps above an answer to see each diff and command output.
- **Undo** is under the reply for edits made with Breeze's tools, and for shell commands or installed agents in any Git repository (reversing safely with a 3-way check if files changed since).
- **Changed files:** in a Git repository, this button above the message box and on the folder's page shows everything that is not committed yet, whoever changed it. Pick files, write a message and **Commit**. Files that may hold passwords start out unselected. Breeze never pushes from here.

## Finding your way

Breeze opens on a fresh start screen with the message box front and center, showing anything waiting for your approval, tasks due today and your pinned pages. The sidebar lists **Today**, your real folders as a file tree and your chats, grouped by what they are doing (toggle it with **Ctrl+B** on desktop or the menu button on a phone). Choose the pin beside a file to keep it at the top on every device, and **Files** to fold the list away. **Folders are ordinary folders on your computer.** **Open in file manager** opens them there.

Choose Light, Dark or System appearance under **Settings → Appearance**, where you can also switch to the classic layout.

## Chat

- **Add something while Breeze works.** Just send it. Breeze reads it after the current step, and Antigravity after its reply. **Take back** returns it to the message box until then. After **Stop**, unread messages wait for you to send them.
- Type `/` at the start of the composer to see Breeze commands. Use the arrow keys and Enter or click a command. Escape dismisses the list. Try `/model`, `/new`, `/library`, `/search`, `/today`, `/settings`, `/notes` or `/attach`.
- In the chat’s **…** menu, **Archive** keeps the conversation for later. **Delete chat** permanently removes its messages, alternate versions, attachments and scheduled checks from Breeze after confirmation. To delete an archived chat, open it under **Archived chats**. Saved notes, memory and artifacts remain. External services and installed agents may retain their own history.
- **Find a chat:** the list is beside the conversation, or behind the top-left button on a phone. **Ctrl+K** (**⌘K** on a Mac) finds folder and note titles and searches every chat, archived ones included. Use quotes for an exact phrase. You can also just ask Breeze what you discussed.
- **Attach:** choose **+**, paste a screenshot or drop in files. Up to four per message: photos and other images of any usual size (large ones are shrunk before sending), PDFs up to 6 MB (these need `pdftotext`) and text files.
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
- **You can see it.** The bar at the top shows what it is doing, when it looks next and what recent checks found. The **Ongoing** group in the sidebar lists the chats that keep going and when each looks next. **Today → Manage** shows them all with their controls (**Library → Ongoing** in the classic layout).
- **It goes on where it started.** A check on a project works in that folder with the permissions you gave the chat there. If a command it needs is not allowed yet, it asks you each time. **Always in this chat** ends that.
- **You can end it.** Use **Check now**, **Pause** or **Stop**, or say so. Archiving the chat also stops it.
- **It notices when you lose interest.** After five updates you haven't opened, over at least three days, it pauses and asks.

It writes only when it has something for you. If checks keep failing, it tells you after the third and tries less often.

Each check uses your model's allowance. A chat checks at most every five minutes and 48 times a day, with the notes and tools selected for the check. Times are in the time zone of the computer that runs Breeze.

### Background tasks

For longer work, such as research, or several changes at once, a chat can start a task. A task is a chat of its own, with a brief you can read. Open it to watch, reply or stop it. Its report appears in the chat that started it. Up to four run at once, and they follow the same permissions as any other chat. They are under **Working** in the sidebar, then **Completed** (**Library → Ongoing** in the classic layout).

When several tasks may change the same Git project, each works in a separate copy, which starts from your files as they are. Edits there don't ask first, because nothing reaches the project until you open the task, look at the changed files and choose **Bring into the project**. That commits nothing. If the project changed the same lines meanwhile, **Combine both** lets the task sort it out, and you review it again.

### Notifications

Turn them on for each device in **Settings → Notifications**. On an iPhone, [add Breeze to the Home Screen](../README.md#on-your-phone) first.

You hear about approvals, news in a chat and answers that took a while, but not while you're using Breeze somewhere. **Quiet hours** hold back what isn't urgent. Messages pass through your browser maker's push service, encrypted. Chat titles and message details are hidden by default.

## What Breeze remembers

Everything Breeze remembers is a note: decisions, lists, plans, tasks and **About me**. Ask Breeze to save something, or press **Ctrl+Shift+Y** (**⌘+Shift+Y**) anywhere to write a quick note. Find them under **Notes** in the sidebar, or start from **Library**, which lists **About me** and the latest ones first. **Back to chat**, or your browser's Back, returns to the chat you came from. Each note says when chats can use it:

| Setting | What it means |
| --- | --- |
| When it helps | Chats can look it up and change it. New notes start here. |
| In every chat | Included with every message. In a folder, that means every chat in the folder. Keep it short. |
| Only when I attach it | Kept out of chats until you attach it. |

**About me** is a note set to **In every chat**. Breeze adds to it as you talk and shows **Remembered** with an **Undo**. Edit it like any other note.

**Tasks** are checkboxes in notes, such as `- [ ] Call the movers @2027-04-02`. They show up in Today, **Library → Tasks** and the chat, and ticking one anywhere changes the note. To import a calendar file as tasks, or export a week of tasks, use **Library → Tasks → Week view**.

A chat in a folder finds only that folder's notes, chats and artifacts, plus notes in the Library root set to **In every chat**. A chat outside any folder can find all of them.

Notes are Markdown files in `Documents/Breeze`, named after their titles, with a directory for each folder. Edit, rename or move them in any app, or put in new ones, and Breeze follows. A file you add can be found by chats like any other note. While a private note is missing, new files start as private too. Earlier versions are in `~/.breeze/history/notes/` and can be opened from the note.

Notes from before Breeze used `Documents/Breeze` are copied there once. The originals stay in `~/.breeze/notebook/`, and Breeze no longer reads them. To keep your files somewhere else, start Breeze with `-files` or set `BREEZE_FILES_DIR`.

## What needs your OK

Breeze does what you can undo right away, and asks before the rest.

| Breeze does | Your say |
| --- | --- |
| Save or change a note or artifact | Done right away, with **Undo** under the reply. |
| Read from a connected service you turned on | Done right away. |
| Act in a connected service, such as adding an event | Asks. Choose **Allow once** or **Always in this chat**. |
| Edit files or run commands in a linked folder | Asks, unless you chose [**Approve for me**](#work-on-files). |
| Keep going on something you didn't ask for | Asks. |
| Change **About me**, or another note set to **In every chat**, after reading the web, a file or a connected service | Asks, because that text could carry someone else's instructions into later chats. |

The same rules apply while you're away. Breeze notifies you and waits.

- **Undo** takes back one change and keeps later ones where it can. Breeze remembers what you undid and doesn't save it again in that chat.
- **Always in this chat** covers one tool in one chat. End it with the plug in the message box, then **Ask again**.
- **Edit** in an approval lets you change what will be sent before you allow it.
- If something fails halfway through an action, check the service itself before asking again.

## Artifacts

An artifact is a small app or page that Breeze makes for you, such as a trip planner, a calculator, a chart or a game. Ask for one, then keep chatting to change it.

- **Where it opens:** beside the chat on a computer. On a phone, tap its card for full screen, then go back to ask for changes. All of them are in **Library → Artifacts**.
- **Versions:** step through them with **‹ 2/3 ›**. Trying an old one saves nothing. **Use this version** makes it the newest. Breeze keeps the last 200.
- **The files are yours:** an artifact is an HTML file such as `Documents/Breeze/Trip.html`, with what it saved beside it in `Trip.json`. Its versions are in `~/.breeze/artifacts/versions/`. Edit it in any editor and your edit becomes a version.
- **Save a copy**, in the **⋯** menu, gives you one HTML file with its data that opens in any browser without Breeze. Shared tasks and About me don't work in a copy, and the Files preview on an iPhone may not run it.

### If you edit the code

Artifacts have no network access, so everything has to be inside the file.

| Call | What it does |
| --- | --- |
| `await breeze.getData()`, `await breeze.setData(object)` | Loads and saves the artifact's own JSON. **Edit HTML → Restore data** goes back one change. |
| `await breeze.getTasks()` | Tasks from the list the user chose to share, as `{line, text, due?, done}`. Empty until then. |
| `await breeze.setTaskDone(line, boolean)` | Ticks a shared task. |
| `await breeze.readMemory('profile')` | Asks to read the About me note. |

Show task text with `textContent`. Breeze sets `data-theme` to `light` or `dark` on `<html>`, and an artifact that ignores it stays dark.

## Today

Today gathers what waits for your approval, unmerged background task copies, the day's tasks, chats with news and checks that failed. Approvals and unmerged copies open ready to act on; expand other items to snooze or mark them reviewed. All of this works without a model.

**Settings → Model → Generate a daily briefing for Today** lets you choose a provider (Local, OpenRouter or ChatGPT) for a short written summary, even when your default chat model is an installed agent. It sends your shared tasks and chat news to that provider, never private notes.

For a report from your accounts, [connect them](connectors.md) and ask in Chat:

> Every morning at 8, check Gmail and Google Calendar. Tell me what needs a reply before noon, what to prepare for and what you couldn't check.
