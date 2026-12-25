# Using Breeze

This guide covers the current build. See the [product vision](vision.md) for the longer-term experience and the [delivery plan](roadmap.md) for what comes next.

## The first five minutes

1. Start in **Chat**. Pick a model in Settings, or choose Demo for simulated replies. Try “I'm considering a move. Help me identify the assumption most likely to change my decision.” Ask Breeze to save the decision and a next task (or use **Save…** under a response). It appears under the reply with an **Undo**.
2. Open **Library → Tasks** to check off tasks directly without chatting. Add a dated task and edit the text in the daily note. The list and **Week view** both read that same checkbox.
3. Ask Breeze to keep an eye on something, such as “tell me when Godot 5 ships”. A bar at the top of the chat shows what it does and when it looks next. Open the bar to check now, pause or stop. In Demo, try “watch the Godot changelog for v5”.
4. For mail, calendar or your own tools, open **Settings → Connections** and [connect a service](connectors.md).

## How the pieces fit

| Place | Purpose |
| --- | --- |
| Chat | Ask what needs your attention, find and update project decisions, delegate work, or have a chat keep going on its own. Interactive checklists and Today cards appear inline. Artifacts open beside the chat. Your other chats are in the list beside it. |
| Today | A short personal briefing with decisions, today’s agenda and the latest meaningful changes. |
| Library | Your notes, tasks, projects and everything that is **Ongoing**. **About me** sits at the top of Notes. |
| Settings gear | Configure models, external tools, local accounts, notifications, workers and the light or dark theme. |

## Choose a model

In **Settings → Model**, select **ChatGPT** to use an eligible personal plan, **Local** for an OpenAI-compatible server, or **OpenRouter** for a hosted model with your API key. The [README](../README.md#choose-a-model) says what each one needs. Demo simulates replies.

**Settings → Model** sets the default. To use a different model in one chat, choose its name in the message box. The list shows models from your ChatGPT plan, your local server and, with a key, OpenRouter, with prices. Star the ones you use most. The conversation continues with the new model, which receives the earlier messages. A chat that keeps going uses its own model too. The daily briefing uses the default.

The round arrow under the latest answer opens **Retry**, to ask again, and **Retry with another model…**, to compare one. Use **‹ 1/2 ›** under the answer to switch between them. The chat continues from the one you can see, and the others are not sent to the model. If an answer already changed something, such as saving a note, send a follow-up instead. Each new answer shows which model wrote it.

Choose the pencil under any message you sent to reword it and get a new answer. The chat continues from there. Use **‹ 1/2 ›** under the message to go back to the earlier wording and everything that followed it.

When a chat outgrows what a model can read, Breeze asks that model to condense the oldest messages and sends the notes in their place. This uses a little of your allowance. You still see and can search every original message.

When you change providers, the next request can include earlier conversation text, shared memory and tool results. Review the conversation before switching from local to hosted inference. A failed request or plan limit never switches providers automatically.

### Credential storage

Breeze encrypts saved OpenRouter and local model keys in `settings.json`. OAuth credentials and ChatGPT sign-in use the same key storage mechanism. Server addresses and display names remain readable. Changing the local server clears its old credential unless you supply a new one.

On macOS, Breeze uses Keychain. On Windows, it uses Credential Manager. On Linux, unlock Secret Service and install `secret-tool`. A headless Unix service can instead set `BREEZE_CONNECTION_KEY_FILE` to an absolute path to a private file containing 32 random raw bytes, mode `0600`. Keep it outside the workspace and data directory. Use the same key and environment for the desktop and any background service.

The first start after an update from an older version moves chats into `~/.breeze/chats.db` and keeps the old files in `~/.breeze/sessions-imported`. Breeze also replaces legacy plaintext keys with encrypted values in one save. If the keyring is unavailable, migration stops and the original file stays intact. Unlock the keyring or configure the key file and restart. Existing encrypted settings require the original key. Protect earlier backups that may contain plaintext. Using only `OPENROUTER_API_KEY` from the environment does not save it to disk.

### Use your ChatGPT plan

1. On the computer running Breeze, [set up credential storage](#credential-storage).
2. Select **ChatGPT → Continue with ChatGPT**. Use **Open ChatGPT** if needed. Finish [sign-in](https://developers.openai.com/siwc/token-sharing-open-source/sign-in) in the browser on this computer. Breeze uses a local callback on the daemon port. It cannot read your ChatGPT conversations or manage your account.
3. Check the account label and model. Breeze starts with the first model listed for this account. Use **Refresh models** to check availability. **Manage usage** opens [ChatGPT usage settings](https://chatgpt.com/settings/usage). Plan limits and any enabled credits apply.
4. **Let Breeze use your plan while you’re away** starts on. Chats that you asked to keep going then use your allowance and send their messages, shared memory and tool results to OpenAI while the service runs. Turn it off to use the plan only while you chat.

Use this connection for your own Breeze installation. Breeze stores encrypted credentials in `~/.breeze/chatgpt.json` by default. **Sign out** clears credentials, attempts remote revocation and retains the account label and registration for future sign-ins. If revocation cannot be confirmed, disconnect Breeze in ChatGPT settings.

### Delegate substantial work

Install and sign in to your preferred CLI in a terminal. Make sure the Breeze service can find it on its path, then restart Breeze if needed. In **Settings → Coding CLIs**, check the workspace and permissions, enable the CLI and choose it under **Delegate substantial work**. This encourages Chat to hand off longer research, comparisons and coding early. The model still decides when to ask. The CLI runs under your user account with its own sign-in, usage limits, tools and file access.

To share [connected tools](connectors.md) with **Claude Code** or **Codex**, enable **Allow requests for Breeze tools · read only** for that CLI, then select the needed tools in Chat. Try “Use Claude Code to compare the release notes for these two projects. Cite the sources.” Check the task and requested reads in the approval. Even with **No approval** for ordinary delegation, sharing reads requires a decision for every job.

The approved CLI can repeat those reads with different arguments until the job ends. Results can reach its provider. Breeze supplies a temporary local MCP connection for that job and leaves the CLI’s saved configuration alone. Disconnecting a service prevents further reads through Breeze. This grant never includes writes and does not restrict tools the CLI already has independently. Manual jobs do not inherit Chat’s selections.

The CLI jobs view keeps running jobs and the last 50 completed, failed or canceled jobs. After a restart, `jobs.json` supplies summaries, a shortened brief, folder, status and timestamps. Streaming logs stay in memory. Find completed reports in the originating conversation or in **Library → Ongoing → Coding CLI jobs**. While work is running, use the activity indicator at the top left to open a chat Breeze is working in or cancel a job.

## About me

**Library → Notes → About me** is a short list of facts and preferences that every chat receives, whichever model you use. When you mention something lasting, Breeze adds it, or updates what it had, and shows **Remembered: … · Undo** under the reply. Open About me to add, reword or delete entries, or look through **What Breeze changed**. The list lives in `memory/profile.md` and holds up to 12 KB.

After Breeze reads a web page, search result, connected service or attachment in a reply, it asks before saving anything to About me, because that text could contain instructions from someone else. Breeze cannot always tell when a model’s own provider searched the web, so check the receipt in those chats.

## Quick notes, suggestions and conversation search

Click the notebook pen in the header or press **Ctrl+Shift+Y** (**⌘+Shift+Y** on Mac) anywhere in Breeze. Write the note and press **Ctrl+Enter** or **⌘+Enter** to save. The title defaults to the first line. The project is optional. Escape keeps the draft until you reload the app.

Chat can suggest saving a decision or plan as a note. You can edit the text, accept it, dismiss it or keep chatting. Notes created from a suggestion link back to the conversation.

Press **Ctrl+K** or **⌘+K** to search active and archived chats. Try `"launch date" budget` to find messages containing both the phrase and the word, in any order and capitalization. Narrow by date or open a match to read it in context. Older messages can show an approximate conversation date. Chat can also search past discussions when you ask. Both searches scan local message text directly, without a separate index. They exclude attachment contents and tool records.

## Chats, attachments and voice

Your chats are listed beside the conversation, or behind the button at the top left on a phone. Each takes its name from your first message. Use the **⋯** menu to rename or archive one. Open **Archived chats** below the list to search, read or restore them. Several chats can answer at the same time, and Stop affects only the open one.

Choose **+** in the message box to add files or notes. Breeze reads the current text of an attached note with every message in that chat, until you remove it. **Chat about this** on a note starts a new chat with it attached.

You can also paste screenshots or drop files into Chat. It accepts PNG, JPEG, WebP and GIF images (up to 4 MiB), PDFs (text extracted locally via `pdftotext`, up to 6 MiB) and UTF-8 text, Markdown, CSV or JSON files, with up to 4 files per message. Click the mic button or press `Alt+V` to speak. This uses browser speech recognition when available, or any OpenAI-compatible `/v1/audio/transcriptions` server (such as local `whisper.cpp`) configured under **Settings → Voice input**.

## Web search

Chats can search the web without any setup. **Settings → Web search** chooses how:

| Setting | What happens |
| --- | --- |
| Automatic | ChatGPT and OpenRouter models use their provider’s search. Local models use Brave if you saved a key, otherwise Exa’s free service. If a provider refuses to search for a model, Breeze uses Brave or Exa for it instead. |
| Exa | Every model uses Exa’s free service. It needs no account and has a usage limit. |
| Brave | Every model uses your [Brave Search API](https://brave.com/search/api/) key and plan. |
| Off | No searching. Breeze can still open links. |

OpenRouter [charges your account](https://openrouter.ai/docs/guides/features/server-tools/web-search) for each search. Breeze allows up to five searches in one reply. The search service receives the search terms. Chats that keep going search the same way.

## Chats that keep going

Ask in any chat, in your own words. Breeze chooses when to look again based on what you asked, and changes that as things change. Tell it if you want something else, such as “only on weekdays” or “stop telling me about layovers”.

- **You start it.** If Breeze thinks it would help to keep going and you didn’t ask, it has to ask you first.
- **You can see it.** The bar at the top of the chat says what Breeze is doing, when it looks next and what it found in recent checks. **Ongoing**, in the chat list and in Library, shows every chat that keeps going.
- **You can end it.** Use **Check now**, **Pause** or **Stop** in the bar or in Ongoing, or say so in the chat. Archiving a chat also stops it.
- **It notices when you lose interest.** After five updates that you haven’t opened, over at least three days, it pauses and asks whether to continue.

Breeze writes only when it has something for you. Quiet checks appear only in the list of recent checks. If a check keeps failing, Breeze tells you after the third time and keeps trying less often. You can write at any time. A check that is running gives way.

Each check uses your model’s allowance. A chat can look at most every five minutes and 48 times a day. It uses the notes and connected tools the chat had when you last wrote.

Goals from earlier versions become chats the first time you start this version. Paused ones stay paused. The old files stay in `~/.breeze/goals-imported`. Page monitors that ran without a model now use one.

## Projects

Try “Save our reasons for moving near family in a Colorado decision note. Add a task to check commute times by April 2.” Breeze saves it and shows what changed. Follow the link to see its tasks and versions. Later, ask “Why did we rule out the cheaper neighborhood?” or “Change the commute limit to 30 minutes.” Breeze can search note titles, text and project keys, find renamed projects and review visible members. A project needs a visible note to appear in Chat.

Ask for a regular review to carry that decision forward. The chat keeps the notes you attached to it.

Project membership follows the original, case-sensitive project name. Breeze derives a stable ID from that key, so old notes appear without rewriting files. Rename the display title in Projects. Keep using the original key for new notes. Titles and artifact shortcuts live in `projects.json`. Each item keeps its own grants.

### Trust comes first

- Ordinary notebook files live in `notebook/` under the Breeze data directory. The optional first-line HTML comment holds the title, project and permissions. A plain UTF-8 file with a lower-case slug filename opens as private. Keep a Breeze-created filename stable to preserve links to it. The note body is limited to 1 MiB.
- Each note says when Breeze can use it. **Only when I attach it** is the default. **When it’s relevant** lets any chat look the note up and change it. **In every chat** sends the whole note with every message, so keep those short. **Never** keeps it from every chat. A new note that Breeze saves uses **When it’s relevant**.
- Every chat receives **About me**. Decisions, project notes, open loops and tasks (`- [ ] ... @YYYY-MM-DD`) live in the Notebook so they surface in Today, Library → Tasks and one-tap inline checklists in Chat.
- Note edits use revision checks and write previous text to `history/notes/`. Open an older revision as a draft and explicitly save to restore it. If an external edit conflicts, review the saved note and keep your draft as a private copy. Back up the whole data directory. History lives on the same disk.
- A model’s interpretation of a page can be wrong. Open the linked source before you act on it. Never enter URLs containing secrets.

### What needs your OK

Breeze does what you can undo right away, and asks before the rest.

| Breeze does | Your say |
| --- | --- |
| Save or change a note or artifact | Done right away. **Undo** is under the reply. |
| Read from a connected service you turned on | Done right away. |
| Act in a connected service, such as adding an event or a Gmail draft | Asks. Choose **Allow once** or **Always in this chat**. |
| Start a CLI job | Asks, unless you turned that off for the CLI in **Settings**. Sharing connected reads with it always asks. |
| Keep going on something you didn’t ask for | Asks. |
| Change a note set to **In every chat** after reading the web, a file or a connected service | Asks, because every chat would read that text. |

This is the same when a chat continues on its own. If Breeze needs you, it notifies you and waits.

**Undo** takes back one change and keeps later ones where it can. Undoing a new note moves it to the archive. If you have edited the same text since, open the note and choose an earlier version. Breeze remembers what you undid in a chat, so it doesn’t save it again.

**Always in this chat** covers one tool in one chat, also while you’re away. To end it, choose the plug in the message box, then **Ask again**. It also ends when you disconnect the service or the tool changes.

If Breeze restarts while it waits, it looks again and asks again. If a run or process fails during an action, check its effects before asking again.

A successful local note or artifact write has a confirmed result. A worker exit or tool response can leave the actual outcome uncertain. Review those receipts and interrupted writes before retrying.

A CLI working directory sets the starting folder. CLI workers and custom stdio servers run locally with the permissions of your user account. Built-in connected services receive requests over HTTPS. Review the command, credentials, destination, mode and proposed input. Keep unused tools disabled. Use **Edit** to revise a worker brief or external tool arguments, including a Gmail draft. **Allow with edits** applies the change once. Editing the brief leaves the worker, folder and read grants fixed. External edits use JSON and keep the same tool and account. A Gmail draft receipt confirms a saved draft. No email is sent.

### Integrations

- Use **Settings → Connections** for Gmail, Google Calendar, GitHub and Web search. Review the [permissions and setup steps](connectors.md) before connecting. External tools are optional.
- **Library → Tasks → Week view → Calendar files** imports one-off event summaries as draft checkboxes, using the start date in the source file. Review all dates before saving. Recurring and cancelled events are skipped. Export includes visible tasks for the week as all-day events. Files are snapshots and repeat imports into another calendar may create duplicates.

### Artifacts

An artifact is a small app or page that Breeze makes for you, such as a trip planner, a calculator, a chart or a game. Ask for one in Chat, then keep chatting to change it.

- **Where it opens.** On a computer it opens beside the chat and updates there. On a phone the chat shows a card. Tap it for full screen, and use the arrow to go back. Your next message can still be about it. All artifacts are in **Library → Artifacts**, where **Change** takes you to the chat that made one.
- **Versions.** Use **‹ 2/3 ›** to step through earlier versions. Trying one out saves nothing. **Use this version** makes it the newest one, so later versions are kept too. Breeze keeps the last 200.
- **They are yours.** Each artifact is an ordinary HTML file in `artifacts/` in the data directory, normally `~/.breeze/artifacts/trip.html`. Its versions are in `artifacts/versions/trip/`. Edit the file in any editor and your edit becomes a version. Breeze doesn’t host or upload it anywhere. The model you use does read an artifact to change it.
- **Save a copy** in the **⋯** menu gives you one HTML file with its current data inside. It opens in any browser without Breeze, and keeps its own data from then on. Shared tasks and **About me** only work inside Breeze. On an iPhone, the Files preview may show the page without running it.

Artifacts run without network access. For anyone who writes or edits one:

- `await breeze.getData()` and `await breeze.setData(object)` load and save the artifact's own JSON. **Edit HTML → Restore data** swaps it with how it was before the last change.
- `await breeze.getTasks()` returns an empty array until the user chooses a checklist. Each task has a zero-based `line`, `text`, `done` and optional `due`. Sharing a checklist lets the artifact call `await breeze.setTaskDone(line, boolean)`. The host checks the exact shared note revision. Changing views or the code clears access. Render task strings with `textContent` and avoid copying them into the saved data.
- Breeze sets `data-theme` to `light` or `dark` on the page. An artifact that ignores it stays dark.
- An update renews the two starter artifacts unless you changed them.

### Phone notifications

Turn them on per device under **Settings → Notifications**. On an iPhone, add Breeze to the Home Screen first. [Set up a phone](../README.md#on-your-phone) covers both.

Breeze notifies you when it needs your approval, when a chat has news and when an answer that took a while is ready. It stays quiet while you are using Breeze on any screen. Quiet hours hold back everything that isn't urgent. The update is still in Breeze.

Messages go through your browser maker's push service, such as Apple's or Google's. They are encrypted so that only your device can read them. The service still sees when a message was sent and its size. Turn off **Show what Breeze found** to send titles only. Device addresses and the signing key are in `push.json` in the data directory, readable only by you.

A sign-in code works once, for ten minutes. A signed-in phone holds the same token as your computer. To sign every device out, stop Breeze, delete `~/.breeze/token` and start it again.

## Reading the morning briefing

Turn on **Settings → Model → Generate a daily briefing for Today** for a short AI introduction. This uses the selected provider’s allowance. ChatGPT also needs **Let Breeze use your plan while you’re away**. Switching providers pauses generation until you return to that provider or enable it for the new one.

Breeze checks for changes every five minutes from 8 am local time while running, and when you open Today. It sends up to 32 current shared tasks and chats with news, with no tools or chat history. The summary is cached in memory until the day, relevant facts or model changes, or the service restarts. Use **Refresh** to request a fresh draft. If there’s nothing shareable or generation fails, the local summary remains available.

Private notes, local calendar and mail details and approval payloads stay out of the request. Breeze adds the next meeting to the text locally. Review the underlying records before acting.

For a morning report from specific accounts, [connect Gmail and Google Calendar](connectors.md) and ask in **Chat**.

> Every morning at 8, check Gmail and Google Calendar. Tell me what needs a reply before noon, what to prepare for each meeting and what you couldn’t check. Link to the messages and meetings.

The time is in the time zone of the computer running Breeze. For a preview, open the bar at the top of the chat and choose **Check now**. Keep Breeze running or use the [background service](../README.md#keep-it-running).

Breeze is told to say what it could not read. The bar at the top of the chat lists recent checks and any trouble. Deadlines on private tasks appear separately in Today. Breeze does not give that task list to the model.

The lists under the summary come directly from local records. Empty sections disappear.

- **Needs you** brings together everything that waits for your approval. Expand a request to inspect the details before deciding.
- **Your day** lists today’s upcoming and ongoing meetings, followed by overdue and due tasks and follow-ups. Checking a task updates its original note. Later meetings, future follow-ups and possible commitments are under **More from calendar and mail**.
- **Worth knowing** shows chats where Breeze wrote to you today or that you haven’t read. Expand a row to see the message or open the chat.
- **Check issues** groups checks that failed and storage warnings. Open the chat for details.
- Expand a row to snooze it for an hour or until tomorrow at 8 am, or mark it reviewed. Restore items under **Snoozed and reviewed**. Reviewing a task leaves its checkbox unchanged. A due task returns when it becomes overdue. Approvals and storage warnings require direct attention.
- The briefing reads local records while Today is open. Phone alerts follow separate settings. Keep the data directory private, including `briefing.json` and `commitments.json`.

## From a conversation to a decision

Choose the bookmark below a Chat answer, then **Save as a decision**, to open the decision editor in **Library → Projects**. Keep your own reasoning, alternatives, counterargument, assumptions and open questions above the quoted answer. Add a concrete next task with an optional due date. **Save as a note** keeps the answer as it is.

Choose when Breeze can use the note before saving, or change it later on the note’s page. To have Breeze keep working on it, choose **Chat about this** and ask.

## Research and follow up

Use the same conversation for a one-off question and a standing request. Give the agent constraints, a decision to inform and any sources you already trust. The built-in web tool reads public URLs. For live inventory or account data, connect an appropriate [service or custom tool](connectors.md). A skill cannot supply missing access.

> Compare these three bikes in my size. Include shipping to Boston, stock and return terms. Show the sources and flag any missing charges.

> Watch the best two offers daily. Tell me if a confirmed delivered price drops below $500 or the item sells out.

> Compare these flights with one checked bag. I need to arrive by 4 pm local time. Check connection risk and cancellation deadlines.

A tool can prepare an external action only if you have connected it. Verify the destination and exact arguments before approving.

## Customize the agent’s guidance

The agent can read the [bundled Markdown guides](../internal/engine/skills) as needed. To change one, place your own UTF-8 file of up to 12,000 bytes in `~/.breeze/skills/` under the same name. For example, copy `travel.md` and add your preferences for direct trains. Remove the override to use the bundled version again. The available names are `decisions`, `research`, `shopping`, `travel`, `meetings`, `inbox` and `briefing`.

A guide contains instructions for the model and may be sent to it. Keep secrets out. Access comes from separate grants. The briefing guide helps the agent write a briefing on request. Today builds its lists from local records and can generate an optional introduction.

## Calendar and mail

Use a dedicated test calendar and mailbox first. A separate local client may keep those files synchronized. Breeze reads the files on this machine and does not handle hosted account login. Create `accounts.json` in the Breeze data directory, normally `~/.breeze`, with paths you control. Restrict it to your account.

```json
[
  {
    "id": "Personal",
    "calendar": "/absolute/path/to/personal.ics",
    "address": "you@example.org",
    "maildir": "/absolute/path/to/Maildir",
    "drafts": true
  }
]
```

Omit the calendar for mail alone. Omit the address, maildir and drafts for a calendar alone. Each ID must be unique. Use absolute paths. Changing an entry changes the grant identity. Select the account in **Settings → Local calendar and mail**. Choose scopes and **Save access**. **Revoke** clears the grant and tracked follow-ups for that configuration. Existing drafts remain in the mailbox. Removing a configuration prevents reads while it is absent. Revoke before removing it to clear the saved grant.

- Calendar access reads one iCalendar file up to 4 MiB. Review seven days in the account view. Today shows the rest of the day, with meetings up to 36 hours ahead under **More from calendar and mail**. Supported rules include daily and weekly schedules, intervals, day lists, counts, end dates, exclusions, cancellations and individual moved occurrences. Use standard time zone names, UTC or floating local times. Unsupported rules and unreadable events produce warnings. The snapshot import in Week is independent.
- Mail access reads headers from `cur` and `new`, each with up to 1,000 entries. Selecting a message opens its plain text when supported. Open HTML, multipart or large messages in your mail app. Related messages use message IDs and reply headers. A simple phrase match flags possible promises. **Set aside in Breeze** is a reversible local label. It leaves the inbox unchanged.
- Choose **Track reply** with a short description and date. An incoming message from the expected sender with a later date and a matching direct reply ID closes the reminder. **Refresh** records detected replies. Check the message itself to decide whether the promise was fulfilled.
- Draft creation requires the separate write scope, a local Maildir with `.Drafts/tmp`, `.Drafts/new` and `.Drafts/cur` on the same filesystem, and a review of the account, recipient and text. Breeze creates a draft addressed to the original sender. Retrying identical text for the same message checks for the existing draft first. If a mail client moved the draft out of the folder or rewrote its Message-ID, inspect that client before retrying. The built-in Maildir integration only creates drafts. A sync client may upload drafts to your provider.
