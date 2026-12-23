# Using Breeze

This guide covers the current build. See the [product vision](vision.md) for the longer-term experience and the [delivery plan](roadmap.md) for what comes next.

## The first five minutes

1. Start in **Chat**. Pick a model in Settings, or choose Demo for simulated replies. Try “I'm considering a move. Help me identify the assumption most likely to change my decision.” Ask Breeze to save the decision and a next task (or use **Save…** under a response), then edit and approve it inline.
2. Open **Library → Tasks** to check off tasks directly without chatting. Add a dated task and edit the text in the daily note. The list and **Week view** both read that same checkbox.
3. For ongoing work, ask in **Chat** to keep watch on something, or attach a note in **Library → Notes** (**Linked goals only → Create linked goal**) for narrower scope. In Demo, a note-linked goal proposes a sample task you can edit and approve in **Today**, writing a real checkbox and saving the previous revision.
4. To try a live check without AI, use **Library → Goals → New goal → URL changes**. Enter a short public page. Inspect the baseline and run again. An unchanged page should stay quiet.
5. For external research, open **Settings → Connections** and [connect Web search](connectors.md). Ask a question using a real model. Ask for a recurring check only if a future change matters.

## How the pieces fit

| Place | Purpose |
| --- | --- |
| Chat | Ask what needs your attention, find and update project decisions, delegate work and arrange follow-up. Interactive checklists, Today cards, goal proposals and live dashboards appear inline. Your other chats are in the list beside it. |
| Today | A short personal briefing with decisions, today’s agenda and the latest meaningful changes. |
| Library | Your notes, tasks, goals and projects. **About me** sits at the top of Notes. |
| Settings gear | Configure models, external tools, local accounts, notifications and workers. |

## Choose a model

In **Settings → Model**, select **ChatGPT** to use an eligible personal plan, **Local** for an OpenAI-compatible server, or **OpenRouter** for a hosted model with your API key. [Local and OpenRouter examples](../README.md#models) show the startup settings. Demo simulates replies.

**Settings → Model** sets the default. To use a different model in one chat, choose its name below the message box. The list shows models from your ChatGPT plan, your local server and, with a key, OpenRouter, with prices. Star the ones you use most. The conversation continues with the new model, which receives the earlier messages. Goals and the daily briefing keep their own model settings.

Under the latest answer, choose **Retry** to ask again or **Retry with…** to compare another model once. Use **‹ 1/2 ›** under the answer to switch between them. The chat continues from the one you can see, and the others are not sent to the model. If an answer already changed something, such as saving a note or starting a goal, send a follow-up instead. Each new answer shows which model wrote it.

Choose **Edit** under any message you sent to reword it and get a new answer. The chat continues from there. Use **‹ 1/2 ›** under the message to go back to the earlier wording and everything that followed it.

When a chat outgrows what a model can read, Breeze asks that model to condense the oldest messages and sends the notes in their place. This uses a little of your allowance. You still see and can search every original message.

When you change providers, the next request can include earlier conversation text, shared memory and tool results. Review the conversation before switching from local to hosted inference. A failed request or plan limit never switches providers automatically.

### Credential storage

Breeze encrypts saved OpenRouter and local model keys in `settings.json`. OAuth credentials and ChatGPT sign-in use the same key storage mechanism. Server addresses and display names remain readable. Changing the local server clears its old credential unless you supply a new one.

On macOS, Breeze uses Keychain. On Windows, it uses Credential Manager. On Linux, unlock Secret Service and install `secret-tool`. A headless Unix service can instead set `BREEZE_CONNECTION_KEY_FILE` to an absolute path to a private file containing 32 random raw bytes, mode `0600`. Keep it outside the workspace and data directory. Use the same key and environment for the desktop and any background service.

On first launch after upgrading, Breeze replaces legacy plaintext keys with encrypted values in one save. If the keyring is unavailable, migration stops and the original file stays intact. Unlock the keyring or configure the key file and restart. Existing encrypted settings require the original key. Protect earlier backups that may contain plaintext. Using only `OPENROUTER_API_KEY` from the environment does not save it to disk.

### Use your ChatGPT plan

1. On the computer running Breeze, [set up credential storage](#credential-storage).
2. Select **ChatGPT → Continue with ChatGPT**. Use **Open ChatGPT** if needed. Finish [sign-in](https://developers.openai.com/siwc/token-sharing-open-source/sign-in) in the browser on this computer. Breeze uses a local callback on the daemon port. It cannot read your ChatGPT conversations or manage your account.
3. Check the account label and model. Breeze starts with the first model listed for this account. Use **Refresh models** to check availability. **Manage usage** opens [ChatGPT usage settings](https://chatgpt.com/settings/usage). Plan limits and any enabled credits apply.
4. **Allow my ChatGPT plan for goals** starts off. Enable it only if existing and future goals using ChatGPT may spend your allowance and send their instructions, permitted context and results to OpenAI. This covers **Check now** and scheduled checks while the service runs. Each goal still needs its own tool grants. Local-only goals stay local.

Use this connection for your own Breeze installation. Breeze stores encrypted credentials in `~/.breeze/chatgpt.json` by default. **Sign out** clears credentials and goal permission, attempts remote revocation and retains the account label and registration for future sign-ins. If revocation cannot be confirmed, disconnect Breeze in ChatGPT settings.

### Delegate substantial work

Install and sign in to your preferred CLI in a terminal. Make sure the Breeze service can find it on its path, then restart Breeze if needed. In **Settings → Coding CLIs**, check the workspace and permissions, enable the CLI and choose it under **Delegate substantial work**. This encourages Chat to hand off longer research, comparisons and coding early. The model still decides when to ask. The CLI runs under your user account with its own sign-in, usage limits, tools and file access.

To share [connected tools](connectors.md) with **Claude Code** or **Codex**, enable **Allow requests for Breeze tools · read only** for that CLI, then select the needed tools in Chat. Try “Use Claude Code to compare the release notes for these two projects. Cite the sources.” Check the task and requested reads in the approval. Even with **No approval** for ordinary delegation, sharing reads requires a decision for every job.

The approved CLI can repeat those reads with different arguments until the job ends. Results can reach its provider. Breeze supplies a temporary local MCP connection for that job and leaves the CLI’s saved configuration alone. Disconnecting a service prevents further reads through Breeze. This grant never includes writes and does not restrict tools the CLI already has independently. Manual jobs and goals do not inherit Chat’s selections.

The CLI jobs view keeps running jobs and the last 50 completed, failed or canceled jobs. After a restart, `jobs.json` supplies summaries, a shortened brief, folder, status and timestamps. Streaming logs stay in memory. Find completed reports in the originating conversation or in **Library → Goals → CLI jobs**. While work is running, use the activity indicator at the top left to inspect a goal or cancel a job.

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

OpenRouter [charges your account](https://openrouter.ai/docs/guides/features/server-tools/web-search) for each search. Breeze allows up to five searches in one reply. The search service receives the search terms. Goals do not use this setting. To let a goal search, connect **Web search** under **Settings → Connections** and select it on the goal.

## Projects

Try “Save our reasons for moving near family in a Colorado decision note. Add a task to check commute times by April 2.” In Chat or Today, review the destination and Markdown, choose **Edit** to correct the wording, and approve. Follow the saved note link to see its tasks and versions. Later, ask “Why did we rule out the cheaper neighborhood?” or “Change the commute limit to 30 minutes.” Breeze can search note titles, text and project keys, find renamed projects and review visible members. A project needs a visible note or goal to appear in Chat.

Ask for a recurring check to carry that decision forward. Review the separate **goal** request. Linking a note gives the goal’s model the current full note on every check. For a narrower grant, use the goal form to select an excerpt.

Project membership follows the original, case-sensitive project name. Breeze derives a stable ID from that key, so old notes and goals appear without rewriting files. Rename the display title in Projects. Keep using the original key for new notes. Titles and dashboard shortcuts live in `projects.json`. Each item keeps its own grants.

### Trust comes first

- Ordinary notebook files live in `notebook/` under the Breeze data directory. The optional first-line HTML comment holds the title, project and permissions. A plain UTF-8 file with a lower-case slug filename opens as private. Keep a Breeze-created filename stable to preserve goal links. The note body is limited to 1 MiB.
- Each note says when Breeze can use it. **Only when I attach it** is the default. **When it’s relevant** lets any chat look the note up and propose edits. **In every chat** sends the whole note with every message, so keep those short. Goals can read any note you link to them. Notes that an earlier version set to local goals only keep that setting. A new note approved in Chat uses **When it’s relevant**. A change during review invalidates the proposed edit.
- The goal form previews the current note title and text. With **Share only a passage**, select exact original Markdown up to 32 KB. The linked note contributes only those bytes. Breeze saves an offset, length and fingerprint. Moving or editing the excerpt stops the check until you make a new goal. The objective, title, goal history and any other granted context remain separate. A full-note goal reads the current note on each check, up to 32 KB. Revoking access blocks new reads. It cannot retract copies already sent, copied or stored in previous messages, app data or run history. Archiving hides the note and makes it private. Restoring keeps it private.
- Every chat receives **About me**, and goals can opt in via **Profile**. Decisions, project notes, open loops and tasks (`- [ ] ... @YYYY-MM-DD`) live in the Notebook so they surface in Today, Library → Tasks and one-tap inline checklists in Chat.
- Note edits use revision checks and write previous text to `history/notes/`. Open an older revision as a draft and explicitly save to restore it. If an external edit conflicts, review the saved note and keep your draft as a private copy. Back up the whole data directory. History lives on the same disk.
- A source receipt records what the fetch returned. It cannot establish that the page is accurate or that a model’s interpretation is correct. Failed or missing web reads cannot support a successful AI web check. A model can still ask a question or report a blocker. A fixed URL restricts the initial request, which may follow public redirects. Never enter URLs containing secrets.
- URL monitors compare normalized text, up to 200,000 bytes. They reject truncated responses. GitHub latest-release checks use tag, title, published date, link and release notes so download counts do not trigger alerts. Dynamic pages, logins and JavaScript rendering are outside this monitor.

### Actions need a clear review

A goal can ask you to approve a note addition, a checkbox, a replacement for an app’s saved data, a CLI job or a connector call. The proposal stays in the goal file across restarts. Use **Edit → Save for review** to compare a revised draft with the previous one. Saving invalidates the earlier approval ID. A decision claims one proposal ID, then Breeze checks current permissions and applicable revisions. If a run or process fails during an action, check its effects before resuming. Interrupted work is never automatically replayed. A successful action or denial triggers a follow-up within the budget. New instructions and answers become part of that goal’s working notes.

A successful local note or dashboard write has a confirmed result. A worker exit or tool response can leave the actual outcome uncertain. Review those receipts and interrupted writes before retrying.

A CLI working directory sets the starting folder. CLI workers and custom stdio servers run locally with the permissions of your user account. Built-in connected services receive requests over HTTPS. Review the command, credentials, destination, mode and proposed input. Keep unused tools disabled. Chat approvals last for the active turn. Use **Edit** to revise note text, a worker brief or external tool arguments, including a Gmail draft. **Approve edits** applies the change once. Editing the brief leaves the worker, folder and read grants fixed. External edits use JSON and keep the same tool and account. A Gmail draft receipt confirms a saved draft. No email is sent.

### Integrations and dashboards

- Use **Settings → Connections** for Gmail, Google Calendar, GitHub and Web search. Review the [permissions and setup steps](connectors.md) before connecting. External tools are optional.
- **Library → Tasks → Week view → Calendar files** imports one-off event summaries as draft checkboxes, using the start date in the source file. Review all dates before saving. Recurring and cancelled events are skipped. Export includes visible tasks for the week as all-day events. Files are snapshots and repeat imports into another calendar may create duplicates.
- Ask in Chat for a custom dashboard when you need a reusable interactive view. Find it in **Library → Dashboards**. Pinning places it near the top of the selector. Sandboxed apps can call `await breeze.getData()` and `await breeze.setData(object)` for app-specific JSON. Use the HTML editor to swap the current HTML or data with its previous version. Only one previous version of each is retained. Existing installs keep their original dashboards and data.
- `await breeze.getTasks()` returns an empty array until the user chooses a checklist. Each task has a zero-based `line`, `text`, `done` and optional `due`. Call `await breeze.setTaskDone(line, boolean)` to request a host-confirmed change. The host checks the exact shared note revision. Changing views clears access. Apps should render task strings with `textContent` and avoid copying them into app data.
- A goal linked to an app can read its JSON up to 12 KB and propose a full object replacement. Both HTML and data revisions must still match. This permission excludes the notebook task bridge.
- Local-only goals cannot use external tools, web, HTML app data or phone pushes. Goals with linked notes, app data or connectors keep updates in Breeze. Other goals may use the configured phone notification rules.

### Phone notifications

Turn them on per device under **Settings → Notifications**. On an iPhone, add Breeze to the Home Screen first. [Set up a phone](../README.md#on-your-phone) covers both.

Breeze notifies you when it needs your approval, when a goal has news and when an answer that took a while is ready. Approvals and answers in Chat stay quiet while Breeze is open on any screen. Quiet hours hold back everything that isn't urgent. The update is still in Breeze.

Messages go through your browser maker's push service, such as Apple's or Google's. They are encrypted so that only your device can read them. The service still sees when a message was sent and its size. Turn off **Show what Breeze found** to send titles only. Device addresses and the signing key are in `push.json` in the data directory, readable only by you.

A sign-in code works once, for ten minutes. A signed-in phone holds the same token as your computer. To sign every device out, stop Breeze, delete `~/.breeze/token` and start it again.

## Reading the morning briefing

Turn on **Settings → Model → Generate a daily briefing for Today** for a short AI introduction. This uses the selected provider’s allowance. ChatGPT also needs background access for goals. Switching providers pauses generation until you return to that provider or enable it for the new one.

Breeze checks for changes every five minutes from 8 am local time while running, and when you open Today. It sends up to 32 current shared tasks and Chat-visible goal highlights, with no tools or chat history. The summary is cached in memory until the day, relevant facts or model changes, or the service restarts. Use **Refresh** to request a fresh draft. If there’s nothing shareable or generation fails, the local summary remains available.

Private notes, local calendar and mail details, restricted goal results and approval payloads stay out of the request. Breeze adds the next meeting to the text locally. Review the underlying records before acting.

For a separate scheduled goal that checks specific accounts, [connect Gmail and Google Calendar](connectors.md) and ask in **Chat**.

> Every morning at 8, check Gmail and Google Calendar. Tell me what needs a reply before noon, what to prepare for each meeting and what you couldn’t check. Link to the messages and meetings.

Review the proposed time, account and operations. Only approve the reads this goal needs. The first check is at the next scheduled time in the time zone of the computer running Breeze. For a preview, use **Library → Goals → Check now**. Edit the schedule with **Daily at**. After a late run the next check returns to the chosen hour. Keep Breeze running or use the [background service](../README.md#run-checks-while-the-desktop-app-is-closed).

A daily result requires a successful read from every connected service granted for reading. Missing reads, errors and blockers call out gaps. Check the run record for the evidence. Deadlines on private tasks appear separately in Today. Breeze does not give that task list to the model.

The lists under the summary come directly from local records. Empty sections disappear.

- **Needs you** brings together approvals, questions, blocked goals and stopped checks. Expand a request to inspect the details before deciding. A repeated blocker appears once and clears when the goal recovers.
- **Your day** lists today’s upcoming and ongoing meetings, followed by overdue and due tasks and follow-ups. Checking a task updates its original note. Later meetings, future follow-ups and possible commitments are under **More from calendar and mail**.
- **Worth knowing** shows the latest reported change per goal for the current local day. Expand a row to see the full report, its source or the run record. See **Library → Goals** for earlier reports and gaps in coverage.
- **Check issues** groups delays, temporary failures and storage warnings. Open the affected goal for details. A later successful check cannot establish what happened during a gap.
- Expand a row to snooze it for an hour or until tomorrow at 8 am, or mark it reviewed. Restore items under **Snoozed and reviewed**. Reviewing a task leaves its checkbox unchanged. A due task returns when it becomes overdue. Approvals, questions and storage warnings require direct attention.
- The briefing reads local records while Today is open. Phone alerts follow separate settings. Keep the data directory private, including `briefing.json` and `commitments.json`.

## From a conversation to a decision

Choose **Save → Save as a decision** below a Chat answer to open the decision editor in **Library → Projects**. Keep your own reasoning, alternatives, counterargument, assumptions and open questions above the quoted answer. Add a concrete next task with an optional due date. **Save as a note** keeps the answer as it is.

Choose when Breeze can use the note before saving, or change it later on the note’s page. To have Breeze follow up, open the note’s **⋯** menu and choose **Start a goal from this**. Review the objective, model and note scope before starting. A proposal based on an older revision requires a new review.

## Research and follow up

Use the same conversation for a one-off question and a standing request. Give the agent constraints, a decision to inform and any sources you already trust. The built-in web tool reads public URLs. For live inventory or account data, connect an appropriate [service or custom tool](connectors.md). A skill cannot supply missing access.

> Compare these three bikes in my size. Include shipping to Boston, stock and return terms. Show the sources and flag any missing charges.

> Watch the best two offers daily. Tell me if a confirmed delivered price drops below $500 or the item sells out.

> Compare these flights with one checked bag. I need to arrive by 4 pm local time. Check connection risk and cancellation deadlines.

Review the proposed goal and its ongoing access. Check results in Today, ask Chat for a status check, or inspect the run history in Library. A tool can prepare an external action only if you have connected it. Verify the destination and exact arguments before approving.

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
