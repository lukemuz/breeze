# Working in Breeze

Design direction and acceptance criteria · December 2026

See [project access](project-access.md) for how installed agents use linked directories and request permission.

**Goal.** Make Breeze the most useful way to work with AI and the one people want to open. It should feel compelling, easy, fun and beautiful to use, from a first question on a phone to an afternoon spent working in a folder.

- Give a new visitor something interesting to try immediately. A starter puts editable words into the composer. The person decides when to send.
- Make it easy to recognize a place. Keep folder names and colors consistent across devices. Always show the name, even when color is hard to see.
- Let the work take center stage. Keep reading comfortable, make the next action clear and put occasional controls within reach.
- Make progress satisfying. Finishing a checklist should feel good. Keep feedback brief, support reduced motion and leave the document and Undo within reach.

![New chat with editable conversation starters and the model picker in the composer](images/new-chat.png)

[See the same itinerary on desktop and phone](guide.md#folders).

**Open a folder, work on what's inside and use whichever model helps.** A quick question should be just as easy. The user owns the work. Breeze keeps it usable across conversations, models, devices and time.

**One copy of the work, equally easy to reach from desktop and phone.** The first host is the user's desktop. A phone is a first-class way to chat, capture something, make a decision or change a document. The first release needs to work when the user leaves the house.

The first design solved navigation. It still reopened a conversation by default, put the useful result in a smaller pane and left the next model to reconstruct the work from what people said. That breaks down as soon as someone edits a plan themselves, changes a file in an editor or starts a fresh conversation.

## What makes a directory useful

Someone working on code can close a conversation, change tools and point the next tool at the same files. The current implementation, tests and instructions are right there. Someone planning a trip deserves the same continuity. The itinerary, preferences and bookings are their equivalent of source files.

Keep the familiar word **folder**. Use it for a folder created in Breeze and for one opened from the computer. A workspace is what it feels like to use a folder. There is no workspace object to create, configure or learn.

## The interface

- **Start immediately.** A first visit opens an empty composer. Ask a question, drop something in or open a folder. A quick answer ends there. When there's something worth keeping, Breeze can offer **Keep together in Lisbon**. One click files the conversation and its results. No questionnaire.
- **One sidebar.** New chat, Today, Library and recent work. Library is the root. Choose **Add existing folder** to link a desktop directory or **New folder** for a Breeze folder. No Projects tab or second hierarchy. Pin what matters. Search the rest with Ctrl+K or Cmd+K.
- **Open the thing you care about.** Opening a trip returns to the itinerary if that was your last view. Opening a repo can return to a diff, terminal, conversation or file. Remember this per device. A folder name in the breadcrumb opens its contents. Show ordinary names first. Reveal paths, branches and raw directory listings when useful.
- **One place to ask.** Keep the same composer under a conversation, plan, file or diff. A question gets an answer. A request to change the plan updates it in place with Undo. Open the conversation alongside it when useful. The output can fill the screen. On phones, move between work and conversation without losing a draft.
- **Work directly too.** Check a box, edit a sentence, rearrange a day or run a test. A manual change is just as real as a model's change. Show the current version, who changed it and how to undo it. Never make someone ask AI to do something easier by hand.
- **Let the task grow.** Writing, research, code, running tests and checking back later can all happen from that same composer. Surface a tool when the work needs it. Never ask the user to pick a product mode or start a different conversation to gain a capability.
- **Stay out of the way.** Today brings together decisions, due items and meaningful changes. A small status beside the folder tells you where to return. Clicking it opens the actual question or result. Keep quiet work quiet.

## The test that matters

1. Ask for three relaxed days in Lisbon. A plan appears. Keep it in a folder named Lisbon.
2. Ask Claude to add a museum on Saturday. Edit Friday's dinner yourself. Keep the decision to leave mornings free.
3. Close the conversation. Open the itinerary tomorrow and choose GPT. Ask to move the museum to Sunday.
4. The **same itinerary** changes. Dinner stays where you put it. The museum moves to the afternoon. There is one version history. Undo restores Saturday and preserves dinner.
5. Start a fresh conversation in Lisbon. Ask why the afternoons are busy. Breeze can use the saved preference and current plan and point to their sources. No need to load yesterday's whole chat.
6. Open a different folder. Lisbon preferences do not follow you. A reminder already running for Lisbon keeps its original scope and model.

Repeat with a repo. Plan a change, edit a file in your editor, switch models and ask for a review. The review must use the current diff and distinguish tests run before the edit from tests run after it. If another edit lands while an answer is being generated, reconcile the changes or show a conflict. Never overwrite the user's newer work.

## What the next model gets

A model is a choice for the next reply or action. Breeze holds the durable state. The user can ignore the model picker and use a default. Changing the picker keeps the current work, draft, visible conversation and tool settings in place. It sends nothing until the user makes a request.

| What | How Breeze handles it |
| --- | --- |
| Current work | Read the latest authorized revision of the item named in the composer. Prefer it to stale conversation text. Record the revision used. |
| Folder knowledge | Keep a short, editable account of goals, decisions and open questions with links to sources. Promote only confirmed decisions. Let the user inspect, correct or remove them. Do not make a second to-do list. |
| Conversation | Keep the original turns locally with their authors and model names. Use the active branch, recent turns and a summary when necessary. A new conversation starts with the folder's shared material and its selected item. |
| Evidence | Save what changed, relevant tool outputs, failures, tests and timestamps. Distinguish a model's suggestion from something actually done. |
| Tools | Breeze owns the tools and their grants. Offer those supported by the selected model for this task. If something important is unavailable, say exactly what would be lost and offer a compatible choice. |
| History and versions | Keep them when a provider disappears. A switch never repeats a purchase, message, file write or CLI job. A second opinion is read-only by default. |

Make the current target visible next to the composer. **Using** shows what is included, what can be searched and what stays private. Separate a provider switch from consent to share additional material. When a new provider would receive previously local information, show the destination and material before sending. Include any summarization in that check. Never silently change providers. Past attachments and summaries can still contain material removed from the current selection. Offer a clean conversation when that matters.

Do not promise identical answers, identical tool support or a transfer of another product's private state. Continuity applies to work kept in Breeze. Imports are a separate question. A model can change between turns. Jobs already under way and scheduled checks stay bound to their approved model, scope and permissions until explicitly changed.

## Chat from anywhere

The desktop can show the work and a conversation together. On the phone give the conversation the whole screen. Keep the same names, model choice, attachments, permissions, versions and undo. Let each screen have its own place.

| When I… | Breeze should… |
| --- | --- |
| Tap the Home Screen icon | Open my last phone conversation with the composer ready. Give me **New chat** in one tap. Skip the dashboard. |
| Was just working on my desktop | Offer a small **Continue · Lisbon trip / Itinerary** link when the work differs. Leave my phone draft and desktop view where they are. |
| Start a quick thought | Let me type, dictate or add a photo without picking a folder. Make filing it later easy. |
| Ask to change the plan | Show the exact target above the keyboard. Update the same item on the host. Show a compact result with **Open** and **Undo**. One tap returns from the full-screen plan to chat. |
| Lock the phone mid-reply | Let the host finish. On return, load the saved reply or catch up with the current stream, without duplicating or skipping text. |
| Tap a notification | Open that chat, item or decision directly. If already handled elsewhere, show the result. Never perform an action just because I tapped an alert. |
| Lose contact | Keep my text and show whether the message was received. Retry the connection automatically. Avoid raw addresses, duplicate error banners and a sign-in screen for a temporary outage. |

Use one header on the phone. The folder and chat title open recent work, Library and Today. Put a new-chat button at the other end. Keep the composer above the keyboard, with photo, voice and model controls reachable by thumb. Return inserts a line break on touch keyboards. The send button is deliberate. Keep connection details out of the way while online.

### One host

Run the daemon as a persistent background service on the desktop. It owns the Library, files, history, memory, model credentials, permissions, jobs and schedules. Closing the desktop window leaves work running. Both clients use the same authenticated API. The host sends only the authorized context needed by the selected model. A hosted model still receives that material.

Keep the existing installable web app as the first phone client. Offer **Connect a phone** on the desktop. Guide private HTTPS setup, then show a QR code and manual fallback. Pair once, confirm the device name and test opening a conversation away from home Wi-Fi. Let the user skip notifications and enable them later. Keep Tailscale as the first private route. Explain that both devices need the connection, and verify it before showing setup as complete.

Issue a separate revocable credential for each paired device. List signed-in devices independently of push subscriptions. Keep server administration, provider secrets, linking arbitrary host directories and interactive shell access off the phone initially. Let the phone use the same permitted work and approve specific actions. Hide notification details by default. A device's notification preferences should not determine its access.

### If the computer is asleep

The first host must be awake and reachable to generate a new answer or execute work. Starting at login solves restarts, not sleep. Show the limitation during setup. Do not assume an unreachable machine is asleep, change power settings or silently send the question elsewhere.

- Cache the minimal app shell so it can open during an outage. Keep a small device-local draft per host and conversation. The phone needs only its session, UI state and unsent work. Avoid a second searchable copy of the Library. Clear local material on sign-out. If saving a draft fails, say so.
- When offline before sending, say **Desktop unavailable · Draft saved on this phone**. Allow composing and editing. Reconnect automatically. Leave unsent text for the user to send when ready. Never silently replay a late instruction. Flag any attachments the user needs to add again.
- Once Send is tapped, give the request a stable ID. Keep the pending text separate from the next draft until the host confirms receipt. Persist acceptance on the host before acknowledging and use the same ID to check status after reconnecting. If the phone lost the acknowledgment, show **Checking delivery…** and reconcile with the original. Repeated submissions of the same ID must return the original status without starting another turn. If execution was interrupted, surface that fact and check the result before retrying any external action.
- Catch up from host state after suspension, missed events and network changes. A notification opens the exact destination even if the app was closed. A pending decision resolved on the desktop must disappear on the phone. Recheck document revisions before accepting a phone edit.

### A remote host later

Keep one active host per Library. A future move transfers the Library and daemon to an always-on machine. Keep stable item IDs and the same client API. Reconnect the clients, verify provider access and reauthorize tools on the new host. Transfer or relink host-specific directories explicitly. A remote machine cannot assume access to a desktop path, local model or keyring. Stop scheduling on the old host before enabling the new one. No two-way database synchronization or mandatory cloud account is needed for the first release.

## A clean foundation

Design the data model from scratch. There is no backward compatibility or migration requirement.

- **Folders and items.** Stable IDs and parent relationships independent of display paths. A new folder gets a managed location. An existing directory stays in place. Keep user work in ordinary formats where possible, such as Markdown, CSV and HTML. Store conversations, indexes, permissions and change history separately from user repositories. Do not write hidden metadata into an opened folder.
- **One authoritative copy.** A task is a checkbox in its source. Library, Today and the conversation show that checkbox. A file edited elsewhere updates the same item. Resolve renames and missing files explicitly. Removing a link leaves external files alone.
- **Scope is explicit.** Folder membership helps find relevant work. It grants no automatic right to send a directory to a provider. Managed items created for the conversation can remain in use. Preview external files locally and let the user select what to share or allow scoped search. Keep private items and unrelated folders out of prompts, search results, summaries and tool output. An attached snapshot and a live reference must look different.
- **One execution path.** Build a model-independent request from the selected material, current versions, allowed tools and action history. Translate it for the provider. Validate permissions and versions again before applying changes. Route work to an external coding CLI only when enabled and disclose the separate destination. A shell's working directory alone is not a sandbox.
- **Running work belongs to its origin.** Navigation never mutates a global working directory. A background task keeps its target and permissions. If access is revoked, pause and explain. Closing a pane doesn't kill a process. Restoring a layout never executes a command.

## Scope of this build

The first implementation uses the desktop service and installable web app. It combines the old project and Library navigation into folders, with a shared Markdown editor, chat, folder context and document history. The internal project key determines membership. Renaming a folder changes its display title. The file browser offers read-only previews with optional single-file Git comparison. Installed agents can work directly in a selected project using their own permissions. They are identified by link and relative path. Reopen renamed files explicitly. A coding job is a separate, approved action.

The desktop view hint is transient. Each browser remembers its own chat and document IDs, drafts and pending sends. The static shell is cached independently from private API responses. The host records delivery with the original message in SQLite. If a receipt is missing after a connection loss, reconciliation closes the request ID before returning the text to the user.

Future work includes interactive terminals, multi-file comparisons, richer native document layouts, persistent references across external renames and moving the service to a hosted machine. Keep the client contract independent of where the host runs.

## Trying the first build

Build one complete path before adding terminal layouts or more providers. Start with a folder, a conversation, an editable Markdown document, a small set of saved decisions and a model switch. Start the Lisbon test on desktop, continue on a real phone over cellular and verify the edit on desktop. Include a fresh conversation and a denied share. Repeat with a repository file modified outside Breeze.

**Release check.** Pair from a fresh install. Send a photo. Lock the phone during an answer. Move between Wi-Fi and cellular. Open a notification with the app closed. Interrupt a send after the host accepts it. Restart the desktop service. Try an unreachable host and reload mid-draft. Verify one message, one action, a preserved draft and no need to pair again. Revoke the phone and verify it can no longer read or act. Run the test on the actual device before declaring phone access ready.

**Automated coverage.** The Go tests exercise model handoff with scripted responses, authorization, revision conflicts, Git comparison, device persistence and send receipts. The browser suite uses an isolated test host, a scripted local model endpoint and two Chromium profiles. It checks which conversation and document text reached the model. Run `make all` and `npm --prefix ui run test:devices`. Set `CHROMIUM` to your browser executable if it isn't at `/usr/bin/chromium`. Set `BREEZE_TEST_SCREENSHOTS` to an existing directory to capture both screens. Real iOS and Android installation, cellular routing and push delivery still require hardware testing.

Measure whether people can resume without a recap, tell what will be shared, see exactly what changed and recover from a bad edit. If they need to understand how the model stores context to succeed, simplify the design.
