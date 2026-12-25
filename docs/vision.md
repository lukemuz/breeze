# The Breeze product vision

> I can tell Breeze what’s on my mind, what I’m interested in, and what I need taken care of. Then I can get on with my life.

Breeze is a personal assistant for people carrying more commitments than they can comfortably keep in their heads. It should help you think through a decision, do the legwork, take an agreed action and remember what happens next.

The most valuable moment may come weeks after a conversation. You mentioned that you’d move if you found a home within budget near family. A listing appears. Breeze remembers why the commute matters, shows you what changed, prepares a tour request and keeps track of the reply.

**The more responsibility you give Breeze, the less work it should take to manage Breeze itself.** If you still have to check every source, reconstruct past decisions or chase the assistant for updates, we have more work to do.

This is the experience we’re building toward. The [guide](guide.md) describes what works today. The [delivery plan](roadmap.md) sets out how we’ll get there.

## One assistant, many responsibilities

Any chat can keep going. “Find a home near Mum” or “Prepare me for Mondays” is a conversation that Breeze returns to by itself, with its own timing, notes, access and stopping point. There is no second place to manage. The person still talks to Breeze. Keep the same voice, conversation entry point and review process whether Breeze answers now, checks later or delegates part of the work.

Start in Chat, bring changes and decisions back to Today, and keep the instructions and history in Library. People should be able to say “pause the house search” without learning how the scheduler works or choosing which assistant to ask.

## Who would use it?

| Person | Something they would hand to Breeze |
| --- | --- |
| A busy professional | “Prepare me for tomorrow’s meetings and remind me what I promised last week.” |
| The person who organizes a household | “Keep track of renewals, appointments and what we need for the week.” |
| An entrepreneur | “Challenge this idea, check what’s already out there and help me design a small experiment.” |
| A curious learner | “Keep a record of what I’ve read, where the evidence conflicts and what I’m still trying to understand.” |
| Someone making a big change | “Help us decide whether to move and stay with us through the move.” |
| Someone overwhelmed by life admin | “Help me find the one thing I need to deal with today. Remember the rest for me.” |

One person might do all six kinds of work in a week. We’ll start with people juggling work and household commitments. They can tell us quickly whether Breeze saves them time or creates another inbox to maintain.

## Four responsibilities

### Think with me

A good thought partner asks a question that changes how you see the problem. It can disagree, name an assumption, explore an alternative and leave a question open. A conversation can be useful even when it produces no task.

With permission, keep the reasoning in a note the person can inspect and correct. Distinguish what they said, what Breeze inferred and what they decided. Months later, explain why a choice made sense then and which assumptions have since changed.

### Find out for me

People ask for three different kinds of research.

| Request | Useful result |
| --- | --- |
| “What rules apply to this project?” | A dated answer with the relevant jurisdiction, primary sources and unresolved questions. |
| “Which option suits me?” | A comparison against my priorities, including costs, trade-offs, conflicting reviews and missing facts. |
| “Tell me when something changes.” | An alert when my criteria are met, with the previous observation, current evidence and any gaps in monitoring. |

A search for flights or homes can start as a question, become a shortlist and turn into a standing watch. Stock prices and weather updates need a clear observation time and a definition of what matters. Keep the findings and their sources together so the user can revisit the decision without repeating the research.

### Take care of it for me

A grocery order, a cheaper insurance quote, a cleaner inbox and a booked appointment each require a different degree of trust. Let the user choose how far Breeze can go for each responsibility.

| Authority | What the user can expect |
| --- | --- |
| Recommend | Explain the best option and what might change the recommendation. |
| Prepare | Assemble the cart, draft the message or fill out a form for inspection. |
| Ask for approval | Show the actual destination, contents, price, side effects and any uncertainty. Let me edit or decline. |
| Execute once | Carry out the reviewed action, check the result and save the confirmation. Report uncertainty if confirmation is missing. |
| Automate within limits | Follow a revocable rule with a defined scope, expiry, spending limit where relevant and a record of each action. Stop at exceptions. |

A household might allow a weekly reorder of familiar staples up to a limit, require review of every substitution and always approve flights individually. Permission for one activity stays with that activity.

### Stay on top of things for me

Remember promises, follow up on unanswered messages, flag a renewal before the cancellation window closes and notice when a plan needs to change. A briefing should help the user decide where to spend attention. Routine checks can stay in history.

An example of a future Monday briefing might read like this.

> **Sam needs the revised estimate before your 10 am meeting.** I drafted a reply for you to review.
>
> **Your trip** now has two refundable options within budget. One expires this afternoon.
>
> **One gap** remains. I couldn’t check the third hotel over the weekend. Its last confirmed price is from Friday.

Each item should open the evidence and the next useful action. A quiet day is a good outcome when Breeze can explain what it checked.

## One project over nine months

Imagine saying, “I’m thinking about moving to Colorado next year.”

1. **Explore.** Breeze asks what the move would improve. You decide that being close to family matters more than extra space. You save that reasoning in your own words.
2. **Investigate.** Together you compare towns, housing costs and commute times. A project dashboard shows the shortlist and which facts still need checking.
3. **Watch.** You give Breeze a price ceiling and a commute limit. It keeps track of matching listings. A change in your work arrangements prompts a review of the commute constraint.
4. **Act.** You choose two properties. Breeze prepares tour requests, asks you to approve the details and tracks the replies. A request remains open until the agent confirms a time.
5. **Follow through.** Once you pick a home, Breeze helps coordinate movers, utilities and deadlines. You can still see why you ruled out a cheaper neighborhood months earlier.

The same project carries the reasoning, evidence, permissions and outstanding work through every stage. If you decide to stay put, you can stop the watches and keep what you learned.

## How the app should fit together

**Input is conversation-first (text or voice). Output is whatever communicates and lets you act fastest.** Tell or ask Breeze what you need in **Chat** without filling out forms or hunting through tabs. Breeze responds with the best fit for the moment: concise prose, a structured Markdown comparison, an interactive checklist, an editable approval card, or a live dashboard—right inside the conversation. Direct manipulation stays one tap away where clicking beats talking: checking off a task, tapping Approve/Edit/Decline, snoozing a reminder, or editing a note directly.

**Today** is a short personal briefing for “What needs me, what’s on my agenda, and what changed today?” **Library** is the filing cabinet for browsing, deep editing, and auditing saved work and its permissions. Settings stays behind the gear.

Give each operation one authoritative implementation and one durable record, surfaced inline wherever the conversation is happening. A checklist rendered in Chat toggles the same Markdown checkbox as Library → Tasks; an approval card resolved in Chat updates the same proposal as Today. Avoid rows of modes or setup forms before the person has even explained the problem.

The agent chooses a method and uses granted tools. Give it reusable instructions through Markdown skills and real capabilities through MCP. Breeze owns the things people need to rely on across tasks, including permissions, scheduling, evidence, approvals, recovery and memory. A new kind of request should usually work without changing navigation. Shopping and travel are useful tests of that principle.

A **project** should bring related conversations, notes, documents, research, tasks and views together. The user chooses what Breeze can read or change. Grouping items never grants blanket access.

Keep the original note, calendar, mailbox or service authoritative for the information it owns. A dashboard can disappear without taking the underlying work with it. Build a new view when it helps someone scan, compare, or get something done faster than prose.

We prioritize **trust, action, integrations, usefulness and intelligence**, in that order. Start by making the work inspectable. Expand what Breeze can do as it earns permission. Judge improvements by what people can confidently leave in its care.
