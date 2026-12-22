# Breeze delivery plan

**Implementation and pilot plan · December 17, 2026** · [Product vision](vision.md) · [Current guide](guide.md) · [Original goals design](archive/goals.md)

Prioritize **trust, action, integrations, usefulness and intelligence**, in that order. The product is one agent. The examples below test whether that agent can take responsibility across different kinds of work.

## Interface rule

**Drive Breeze by chat or voice; let Breeze reply with the richest useful view.** People should be able to express intent, ask what needs attention, answer a goal, capture a decision, or schedule follow-up from Chat without clicking through forms or tabs. Breeze responds inline with prose, structured Markdown, a live checklist, an editable approval card, or an embedded dashboard—whatever fits best. Reserve direct clicking for fast micro-actions (checking off a task, approving/editing/snoozing a card, editing a note) and for glance/audit views (**Today** for fast triage, **Library** as the filing cabinet, **Settings** behind the gear).

Give each operation one authoritative implementation and durable record, surfaced inline in Chat as well as in Today or Library. Before adding a new form or button, ask whether the person should just say it in Chat and receive an interactive result. A standalone dashboard earns its place when someone benefits from returning to that view.

## Available for evaluation

- **Context and continuity.** Markdown notes with explicit access, one pinned Profile & Preferences file (`memory/profile.md`), project decisions, linked excerpts, task checkboxes, scheduled goals, working notes, check history, multi-thread Chat with image/PDF/text attachments and push-to-talk voice input, desktop system tray (minimize-to-tray to keep background goals running), notification deep links, and searchable/resumable chat archives. Main Chat can search and read shared notes and projects, inspect permitted Today items and goal details/runs, answer open goal questions, trigger checks, propose editable note/task updates, and render live inline checklists, Today/goal cards and embedded dashboards.
- **Review and recovery.** Today highlights decisions, current blockers, the day’s agenda and the latest change per goal. Library keeps the check history and gaps in coverage. Durable goal proposals and interactive chat approvals both support edit-before-approve, single-use decisions, and receipts. [Scheduler tests](../internal/goals/goals_test.go) and the [briefing scenario](../internal/server/briefing_test.go) exercise late checks, lost coverage and restart.
- **Agent tools.** Settings → [Connections](connectors.md) offers Gmail, Google Calendar, GitHub and Web search over remote MCP, plus custom stdio servers. Chat can select connected tools. Recurring access requires a separate decision. [Fixture tests](../internal/engine/mcp_test.go) cover discovery, read scope, revocation, changed schemas, revised actions and follow-up. Local calendar files and Maildir have separate opt-in support. Saved API keys and OAuth tokens are encrypted via the OS keyring (Keychain, Credential Manager, Secret Service) or a key file.
- **Connected morning briefing.** Daily local times, source checks per service, opt-in Gmail drafts and provider receipts are implemented. The [simulated provider scenario](../internal/server/connections_test.go) starts with a Chat request, checks the recurring grant, refreshes credentials across restart, detects a missed source, verifies the Today result and exercises lost replies, approval replay and disconnect. [Connection tests](../internal/connectors/manager_test.go) cover cancellation during a read.
- **Models and delegation.** [ChatGPT plan sign-in, Local and OpenRouter](guide.md#choose-a-model) share the existing Chat and goal flows. Goals need separate ChatGPT consent. A preferred CLI can handle larger requests with bounded, restart-surviving job history. Claude Code and Codex can ask for temporary access to selected reads. [Simulated sign-in](../internal/server/chatgpt_test.go) and [worker access tests](../internal/workers/mcp_test.go) cover the local flows.
- **Methods.** Seven [Markdown skills](../internal/engine/skills) guide the model. Shopping and travel requests go through Chat.

## Next work in order

1. **Prove trust in daily use.** Run the installed desktop through a real offline weekend. On Friday leave a Sunday task, one pending approval and two watches. On Monday change one source and fail the other. The user should spot the overdue task, decision, change, coverage gap and failed check without reading a log. Reopening should keep reviewed items quiet. Test disconnecting a tool during a run and after restart.
2. **Verify action outcomes.** Repeat the simulated draft scenario with a dedicated Gmail test account. Check account, destination, provider receipt, duplicate prevention and recovery after a lost response. Generalize this to a second provider before considering purchases or bookings.
3. **Verify live connections.** Exercise Exa, GitHub, Gmail and Calendar with scoped test accounts and an installed desktop. Test ChatGPT sign-in, model choice, usage limits and revocation on a real eligible account. Run one approved research job each in Claude Code and Codex, then verify the temporary connection closes. Verify provider policies, real schemas, token expiry, keyring recovery, cancellation, revocation and evidence quality. Compare a week of 8 AM briefings to the original sources. Evaluate shared OAuth app registration so personal client setup can become optional.
4. **Test an approved purchase.** Add Stripe Link to **Settings → Connections** and build a shared checkout flow for merchant APIs and browser automation. Start with [a simulated grocery order](#purchasing-pilot) and explicit approval for every purchase.
5. **Measure usefulness.** Run the scenarios below with participants. Improve guidance and tool quality first. Add interface elements only for repeated friction that survives those improvements.
6. **Evaluate intelligence.** Replay consented examples across supported models. Score accurate citations, helpful disagreement, restraint, appropriate tool selection and honest handling of missing data.

## Purchasing pilot

> Order my usual groceries for pickup tomorrow. Keep the total under $100.

Start with a test storefront and [Stripe Link test credentials](https://docs.link.com/guides/add-payments-to-your-agent). Use the existing conversation, approval card and goal history. The same flow should work for other merchants and purchases.

1. **Prepare the cart.** Use a supported merchant API or a supervised browser session. Verify the merchant, account and pickup location. Stop for a handoff if Breeze cannot inspect the final order.
2. **Review the exact order.** Show items, quantities, substitutions, pickup window and total including fees and taxes. Open Link’s approval flow from the proposal. If the cart, price or fulfillment details change, stop and request fresh approval.
3. **Submit once.** Evaluate [Link’s MCP server](https://docs.link.com/quickstart/agents) for requesting approval and its Go SDK for checkout. Pass payment credentials directly to checkout code. Keep them out of model context, chat, screenshots, logs and receipts.
4. **Verify the result.** Save the request ID before submission. Mark the order placed only after the merchant confirms it. Save the order number and receipt, then schedule the pickup reminder. If the reply is lost, check the merchant’s order history before any retry. Keep an unresolved order visible in Today.

**Before a live pilot**, demonstrate that a declined or expired approval causes no purchase, a changed cart requires review, and a restart after submission recovers the same order without a duplicate charge.

## Scenarios for the same agent

| Request | What a participant should be able to verify |
| --- | --- |
| What needs me this morning? | The briefing accounts for deadlines, decisions, changes and gaps in coverage. |
| Should I make this move? | The saved decision preserves the user's rationale, the strongest counterargument and an assumption to revisit. A later change leads to a revised proposal. |
| Find a bike under $500 delivered and keep watch. | The agent checks exact variants, costs, stock and returns. Unknown shipping stays unknown. Only a relevant change draws attention. |
| Order groceries for pickup under $100. | In the test storefront, the user can review substitutions, approve the final total and recover one confirmed order and pickup reminder after a lost response. |
| Prepare me for this meeting and follow up. | Authorized records identify the decision and outstanding promise. An approved draft goes to the correct account. A reply is checked against the right thread. |
| Plan a trip and tell me if the plan breaks. | The agent checks local times, bags, fares and cancellation dates. A change identifies the affected commitments. An uncertain submission stays unresolved until confirmed. |

These are pilot criteria. Fixture tests do not establish live provider coverage, booking or payment support.

## How to judge progress

Start with a one-week pilot. Ask a busy professional and a household organizer to bring real commitments. On day one, record what they currently check by hand. Each day compare the briefing with their sources and ask what they had to verify themselves. Repeat with each new workflow.

| Question | What to record |
| --- | --- |
| Can I rely on it? | Missed material changes, stale facts shown as current, silent gaps and unsupported completion claims. |
| Does it protect my attention? | Alerts that prompted a useful decision, duplicates, dismissals and unnecessary reminders. |
| Did it save work? | Manual checks, repeated explanations, corrections and time from first request to verified outcome. |
| Did I stay in control? | Declined or edited proposals, wrong targets, duplicate effects and reads after revocation. |

Use a short local diary and examples people agree to share. At the end of the week, ask each participant which manual check they felt comfortable dropping and why. If neither can name one, improve the workflow before expanding it. Review every missed commitment. Any unauthorized disclosure, duplicate external action or false confirmation blocks expanding that capability.

## Longer-term work

- **More sources.** Extend the research workflow to real estate, insurance comparisons, stock and weather alerts, and rules by jurisdiction. Choose specialized feeds where freshness or completeness matters.
- **Standing permissions.** Start with a reversible recurring action. Define the account, allowed operation, limits, expiry, stop conditions, audit history and immediate revocation. Require fresh review for exceptions such as a grocery substitution or a changed price.
- **Optional automatic reorders.** After the approved purchase pilot, test a single repeat purchase such as dog food. [Link Balance](https://docs.link.com/guides/link-balance) sets an approval threshold per purchase. Breeze must also enforce the authorized merchant and product, frequency, cumulative budget, expiry and immediate revocation. Ask again for any exception.
- **Model improvements.** Compare models on consented cases involving helpful disagreement, conflicting evidence, changed preferences and decisions to stay quiet. Add a global cost ceiling and explicit permission before escalating to a different provider. Preserve local-only choices.

Prefer a shared tool or skill that removes a repeated manual step across requests.
