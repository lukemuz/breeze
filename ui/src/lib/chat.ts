import type { ChatMessage, JobItem, MessageVersions } from './api';

export function nearLatest(view: Pick<HTMLElement, 'scrollHeight' | 'clientHeight' | 'scrollTop'>) {
  return view.scrollHeight - view.clientHeight - view.scrollTop <= 80;
}

export interface JobReport {
  worker: string;
  status: 'finished' | 'failed' | 'canceled';
  jobId: string;
  body: string;
}

// The saved message outlives both the dispatch receipt and the job history.
function parseJobReport(message: ChatMessage): JobReport | undefined {
  if (message.role !== 'assistant') return;
  const header = /^\[Background job report: ([^\]\r\n]+) (finished|failed|canceled), (job_[0-9a-f]+)\]\r?\n\r?\n/.exec(message.body);
  if (!header) return;
  const [prefix, worker, status, jobId] = header;
  return { worker, status: status as JobReport['status'], jobId, body: message.body.slice(prefix.length) };
}

function cardShowsReport(job: JobItem, report: JobReport) {
  const status = job.status === 'done' ? 'finished' : job.status;
  if (status !== report.status) return false;
  const output = job.status === 'done' ? job.summary.trim() || '(completed with empty output)'
    : job.status === 'canceled' ? 'Job was canceled.' : job.error.trim();
  return report.body.trim() === output;
}

// The state snapshot includes jobs from every thread and manual run.
// A successful receipt in the visible transcript is the only join key.
export function conversationJobs(messages: ChatMessage[], jobs: JobItem[]) {
  const available = new Map(jobs.map((job) => [job.id, job]));
  const cards = new Map<string, JobItem>();
  const linked = new Map<string, JobItem>();
  for (const m of messages) {
    if (m.role !== 'activity' || m.tool_error || !m.target || linked.has(m.target)) continue;
    const job = available.get(m.target);
    if (!job || m.tool_name !== 'delegate_' + job.worker) continue;
    cards.set(m.id, job);
    linked.set(job.id, job);
  }
  const reports = new Map<string, JobReport>();
  const visible = messages.filter((m) => {
    const report = parseJobReport(m);
    if (!report) return true;
    const job = linked.get(report.jobId);
    if (job && cardShowsReport(job, report)) return false;
    reports.set(m.id, report);
    return true;
  });
  return { cards, reports, visible };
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
const ARTIFACT_TOOLS = new Set(['artifact_write', 'artifact_edit', 'artifact_data_write', 'artifact_read']);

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
