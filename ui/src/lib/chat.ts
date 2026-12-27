import type { ChatMessage, MessageVersions } from './api';

export function nearLatest(view: Pick<HTMLElement, 'scrollHeight' | 'clientHeight' | 'scrollTop'>) {
  return view.scrollHeight - view.clientHeight - view.scrollTop <= 80;
}

export interface TaskReport {
  title: string;
  status: string;
  /** The task's own chat. Reports from older versions have none. */
  chat?: string;
  body: string;
}

const REPORT =
  /^\[Background job report: ([^\]\r\n]+) (finished|stopped|ran into a problem|failed|canceled), (?:(chat-[\w-]+)|job_[0-9a-f]+)\]\r?\n\r?\n/;

/** The answers background tasks reported to this chat, by message. */
export function taskReports(messages: ChatMessage[]) {
  const reports = new Map<string, TaskReport>();
  for (const m of messages) {
    const header = m.role === 'assistant' && REPORT.exec(m.body);
    if (header) reports.set(m.id, { title: header[1], status: header[2], chat: header[3], body: m.body.slice(header[0].length) });
  }
  return reports;
}

/** The chat a step started as a background task. */
export function startedTask(call: ChatMessage) {
  return call.tool_name === 'start_task' && !call.tool_error ? call.target : undefined;
}

/** Colors only text that is a diff throughout. */
export function isDiff(text: string) {
  const lines = text.split('\n');
  return lines.some((l) => /^[+-]/.test(l)) && lines.every((l) => !l || /^[ +\-@\\]/.test(l));
}

/** Words a permission the user gave a chat for its folder. Others belong to connected tools. */
export function permissionLabel(id: string) {
  if (id === 'edit_files') return 'Change files';
  const found = /^(run|run outside|agent run|agent read|agent fetch|agent):([^]*)$/.exec(id);
  if (!found) return;
  const what = found[2].length > 60 ? found[2].slice(0, 59) + '…' : found[2];
  return (
    { run: 'Run ', 'run outside': 'Run without limits ', 'agent run': 'Run ', 'agent read': 'Read ', 'agent fetch': 'Open ', agent: 'Use ' }[
      found[1]
    ] + what
  );
}

// A run of tool calls belongs to one step in the conversation. Never merge
// across a message, and keep each receipt even when several update one item.
export function conversationRows(messages: ChatMessage[]) {
  const rows: (ChatMessage | ChatMessage[])[] = [];
  for (const m of messages) {
    const previous = rows.at(-1);
    if (m.role !== 'activity') rows.push(m);
    else if (Array.isArray(previous)) previous.push(m);
    else rows.push([m]);
  }
  return rows;
}

const NOTE_TOOLS = new Set(['notebook_save', 'notebook_propose', 'notebook_read']);
const ARTIFACT_TOOLS = new Set(['artifact_write', 'artifact_edit', 'artifact_data_write', 'artifact_read', 'show']);

const SAVE_TOOLS = new Set(['notebook_save', 'artifact_write', 'artifact_edit', 'artifact_data_write']);

/** The notes and artifacts whose changes are listed with an Undo. */
export function savedTargets(messages: ChatMessage[]) {
  return new Set(messages.flatMap((m) => m.saved?.map((s) => s.target) ?? []));
}

/** A finished save needs no row of its own next to its receipt. */
export function hasReceipt(call: ChatMessage, receipts: Set<string>) {
  return !call.tool_error && SAVE_TOOLS.has(call.tool_name ?? '') && !!call.target && receipts.has(call.target);
}

export function activityTargets(calls: ChatMessage[]) {
  const notes = new Set<string>(),
    artifacts = new Set<string>();
  let briefing = false;
  for (const call of calls) {
    if (call.tool_error) continue;
    if (call.tool_name === 'briefing_read') briefing = true;
    if (!call.target) continue;
    if (NOTE_TOOLS.has(call.tool_name || '')) notes.add(call.target);
    if (ARTIFACT_TOOLS.has(call.tool_name || '')) artifacts.add(call.target);
  }
  return { notes, artifacts, briefing };
}

export interface TurnSurfaces {
  notes: string[];
  artifacts: string[];
  briefing: boolean;
}

// Attach each interactive surface only to its latest turn in the conversation
// so long threads stay clean instead of stacking duplicate live widgets.
export function inlineSurfaces(rows: (ChatMessage | ChatMessage[])[]): Map<number, TurnSurfaces> {
  const lastNote = new Map<string, number>();
  const lastArtifact = new Map<string, number>();
  let lastBriefing = -1;

  const anchorFor = (i: number) => {
    const next = rows[i + 1];
    return next && !Array.isArray(next) && next.role === 'assistant' ? i + 1 : i;
  };

  for (let i = 0; i < rows.length; i++) {
    const row = rows[i];
    if (!Array.isArray(row)) continue;
    const anchor = anchorFor(i);
    const t = activityTargets(row);
    for (const id of t.notes) lastNote.set(id, anchor);
    for (const slug of t.artifacts) lastArtifact.set(slug, anchor);
    if (t.briefing) lastBriefing = anchor;
  }

  const out = new Map<number, TurnSurfaces>();
  const slot = (idx: number) => {
    let s = out.get(idx);
    if (!s) {
      s = { notes: [], artifacts: [], briefing: false };
      out.set(idx, s);
    }
    return s;
  };
  for (const [id, idx] of lastNote) slot(idx).notes.push(id);
  for (const [slug, idx] of lastArtifact) slot(idx).artifacts.push(slug);
  if (lastBriefing >= 0) slot(lastBriefing).briefing = true;
  return out;
}

/** Finds the reply that shows how many answers its question has. */
export function answerVersions(messages: ChatMessage[], reports: Set<string>): Map<string, MessageVersions> {
  const out = new Map<string, MessageVersions>();
  let question: MessageVersions | undefined;
  let holder = '';
  for (const m of messages) {
    if (m.role === 'user' || m.role === 'wake') {
      question = m.replies;
      holder = '';
    } else if (question && m.role === 'assistant' && !reports.has(m.id)) {
      out.delete(holder);
      out.set(m.id, question);
      holder = m.id;
    }
  }
  return out;
}
