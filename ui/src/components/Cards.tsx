import { useState } from 'react';
import { Check, ChevronDown, ChevronRight, ShieldAlert, Square, X } from 'lucide-react';
import type { ApprovalItem, JobItem } from '../lib/api';
import type { JobReport } from '../lib/chat';
import { argumentRows, formatApprovalDetail, relativeTime } from '../lib/format';
import { Markdown } from './Markdown';

export function ApprovalCard({
  item,
  busy,
  onResolve,
}: {
  item: ApprovalItem;
  busy: boolean;
  onResolve: (id: string, approved: boolean, edit?: string, always?: boolean) => void;
}) {
  const [edit, setEdit] = useState<string>();
  const note = item.editor === 'note' ? JSON.parse(item.detail) : undefined;
  const native = item.tool === 'agent_permission';
  const follow = item.tool === 'follow_up';
  const rows = item.editor === 'json' ? argumentRows(item.detail) : [];
  const worker = item.editor === 'prompt' ? JSON.parse(item.detail) : undefined;
  return (
    <div className="rounded-2xl border border-primary/35 bg-primary/[0.06] p-4 shadow-lg shadow-shade">
      <div className="flex items-start justify-between gap-3">
        <div className="flex items-center gap-2 text-xs font-medium uppercase tracking-wider text-accent">
          <ShieldAlert className="h-4 w-4" />
<span>{follow ? 'Breeze suggests' : 'Needs your OK'}</span>
        </div>
        <span className="text-xs text-faint">{relativeTime(item.created_at)}</span>
      </div>
      <p className="mt-1.5 break-words text-sm font-medium text-ink">{rows.length ? item.title.replaceAll('_', ' ') : item.title}</p>
      {note && (
        <div className="mt-2 text-xs leading-relaxed text-soft">
          <p>{note.project ? note.project + ' · ' : ''}This reply used outside sources, so check the text first.</p>
          {note.before && (
            <>
              <p className="mt-2 text-dim">Current text</p>
              <pre className="max-h-40 overflow-auto whitespace-pre-wrap">{note.before}</pre>
              <p className="mt-2 text-dim">Replacement</p>
            </>
          )}
        </div>
      )}
      {edit !== undefined ? (
        <label className="mt-3 block text-xs text-soft">
          {note ? 'Note text' : worker ? 'Worker brief' : 'Tool arguments (JSON)'}
          {worker?.work_dir && <span> · Folder {worker.work_dir}</span>}
          <textarea
            autoFocus
            rows={8}
            value={edit}
            disabled={busy}
            className={inputClass + ' mt-1 font-mono text-sm'}
            onChange={(e) => setEdit(e.target.value)}
          />
        </label>
      ) : (
        !follow && (
          <div className="mt-2 max-h-32 overflow-y-auto sm:max-h-56 rounded-xl border border-line bg-page/80 p-3 text-xs leading-relaxed whitespace-pre-wrap text-soft">
            {rows.length ? (
              <dl className="space-y-2">
                {rows.map((r) => (
                  <div key={r.name}>
                    <dt className="text-faint">{r.name}</dt>
                    <dd className="break-words text-ink">{r.value}</dd>
                  </div>
                ))}
              </dl>
            ) : native ? (
              <pre className="whitespace-pre-wrap break-all">{JSON.stringify(JSON.parse(item.detail), null, 2)}</pre>
            ) : item.tool.startsWith('delegate_') ? (
              formatApprovalDetail(item.detail)
            ) : (
              (note?.text ?? item.detail)
            )}
          </div>
        )
      )}
      {follow && <p className="mt-1 text-xs text-dim">It would look again on its own and write here when something matters. You can stop it anytime.</p>}
      {item.can_always && edit === undefined && (
        <p className="mt-2 text-xs text-faint">
          “Always” also covers this chat while you’re away. End it with the plug in the message box.
        </p>
      )}
      <div className="mt-3 flex flex-wrap items-center gap-2">
        <button
          type="button"
          disabled={busy || (edit !== undefined && !edit.trim() && !note?.before)}
          onClick={() => onResolve(item.id, true, edit)}
          className="inline-flex items-center gap-1.5 rounded-xl bg-primary px-3.5 py-1.5 text-xs font-semibold text-on-primary transition hover:bg-primary-hover disabled:opacity-50"
        >
          <Check className="h-3.5 w-3.5" />
          {follow ? 'Keep going' : edit !== undefined ? 'Allow with edits' : item.can_always || native ? 'Allow once' : 'Allow'}
        </button>
        {item.can_always && edit === undefined && (
          <button type="button" className={secondaryButton} disabled={busy} onClick={() => onResolve(item.id, true, undefined, true)}>
            Always in this chat
          </button>
        )}
        <button
          type="button"
          disabled={busy}
          onClick={() => onResolve(item.id, false)}
          className="inline-flex items-center gap-1.5 rounded-xl border border-edge bg-control px-3.5 py-1.5 text-xs font-medium text-soft transition hover:bg-hover hover:text-ink disabled:opacity-50"
        >
          <X className="h-3.5 w-3.5" />
          {follow ? 'No thanks' : 'Don’t allow'}
        </button>
        {item.editor && (
          <button
            type="button"
            className={secondaryButton}
            disabled={busy}
            onClick={() => setEdit(edit === undefined ? (note?.text ?? worker?.prompt ?? item.detail) : undefined)}
          >
            {edit === undefined ? 'Edit' : 'Revert'}
          </button>
        )}
      </div>
    </div>
  );
}

const jobStatusStyles: Record<string, string> = {
  running: 'bg-news/15 text-news border-news/30',
  done: 'bg-good/15 text-good border-good/30',
  failed: 'bg-danger/15 text-danger border-danger/30',
  canceled: 'bg-active text-dim border-edge',
};

function JobStatus({ status }: { status: JobItem['status'] | JobReport['status'] }) {
  const style = jobStatusStyles[status === 'finished' ? 'done' : status] ?? jobStatusStyles.canceled;
  return (
    <span className={`inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-xs font-medium ${style}`}>
      {status === 'running' && <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-news" />}
      {status}
    </span>
  );
}

export function JobReportCard({ report, children }: { report: JobReport; children: React.ReactNode }) {
  const [expanded, setExpanded] = useState(false);
  return (
    <div className="rounded-2xl border border-line bg-surface break-words">
      <button
        type="button"
        aria-expanded={expanded}
        onClick={() => setExpanded((open) => !open)}
        className="flex w-full flex-wrap items-center gap-2 rounded-2xl p-3 text-left text-xs hover:bg-hover"
      >
        <span className="font-mono font-semibold text-ink">{report.worker}</span>
        <JobStatus status={report.status} />
        <span className="ml-auto text-dim">{expanded ? 'Hide details' : 'View details'}</span>
      </button>
      {expanded && (
        <div className="max-h-[45dvh] overflow-y-auto border-t border-line p-3">
          <div className="mb-2 font-mono text-xs text-dim">{report.jobId}</div>
          {children}
        </div>
      )}
    </div>
  );
}

export function JobCard({ job, onCancel, compact = false }: { job: JobItem; onCancel: (id: string) => void; compact?: boolean }) {
  const [expanded, setExpanded] = useState(!compact && job.status === 'running');
  const logs = compact ? job.logs?.slice().reverse() : job.logs;
  const preview = job.status === 'running' ? job.last_log || job.logs?.at(-1) || job.prompt
    : job.status === 'failed' ? job.error : job.status === 'done' ? job.summary : '';
  const toggle = (
    <button
      type="button"
      onClick={() => setExpanded((v) => !v)}
      className="rounded-lg p-2 text-dim hover:bg-hover hover:text-ink"
      aria-label={`Toggle ${job.worker} job details for ${job.id}`}
      aria-expanded={expanded}
    >
      {expanded ? <ChevronDown className="h-4 w-4" /> : <ChevronRight className="h-4 w-4" />}
    </button>
  );
  return (
    <div className={`rounded-2xl border border-line bg-surface break-words transition hover:border-edge ${compact ? 'p-3' : 'p-4'}`}>
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <span className="font-mono text-xs font-semibold text-ink">{job.worker}</span>
            <JobStatus status={job.status} />
            {compact && <span className="font-mono text-xs text-dim">{job.id}</span>}
            <span className="text-xs text-faint">{relativeTime(job.finished_at || job.started_at)}</span>
          </div>
          {compact ? (
            !expanded && preview && <p className="mt-1.5 truncate text-xs text-soft">{preview}</p>
          ) : (
            <>
              <p className="mt-2 text-sm text-ink">{job.prompt}</p>
              {job.last_log && <p className="mt-1.5 truncate font-mono text-xs text-dim">{job.last_log}</p>}
            </>
          )}
        </div>
        <div className="flex shrink-0 items-center gap-2">
          {job.status === 'running' && (
            <button
              type="button"
              aria-label={`Cancel ${job.worker} job ${job.id}`}
              onClick={() => onCancel(job.id)}
              className="inline-flex items-center gap-1 rounded-lg border border-danger/40 bg-danger/10 px-2.5 py-1 text-xs font-medium text-danger hover:bg-danger/20"
            >
              <Square className="h-3 w-3 fill-current" />
              Cancel
            </button>
          )}
          {toggle}
        </div>
      </div>
      {expanded && (
        <div className={`mt-3 space-y-3 border-t border-line pt-3 ${compact ? 'max-h-[45dvh] overflow-y-auto' : ''}`}>
          {compact && job.prompt && <p className="text-sm whitespace-pre-wrap text-ink">{job.prompt}</p>}
          {job.work_dir && <div className="font-mono text-xs text-faint">{job.work_dir}</div>}
          {job.error && <div className="rounded-xl border border-danger/30 bg-danger/10 p-3 text-xs text-danger">{job.error}</div>}
          {job.summary && (
            <div className="rounded-xl bg-page p-3.5">
              <Markdown content={job.summary} />
            </div>
          )}
          {compact && job.status === 'running' && job.last_log && job.last_log !== logs?.[0] && (
            <p className="font-mono text-xs text-soft">{job.last_log}</p>
          )}
          {compact && job.status === 'done' && !job.summary && <p className="text-sm text-dim">Completed without output.</p>}
          {!!logs?.length && (
            <div className="max-h-40 space-y-1 overflow-y-auto rounded-xl bg-well p-2.5 font-mono text-xs text-dim">
              {logs.map((line, idx) => (
                <div key={idx} className={compact ? 'whitespace-pre-wrap' : 'truncate'}>
                  {line}
                </div>
              ))}
            </div>
          )}
        </div>
      )}
    </div>
  );
}

export function SectionTitle({ children }: { children: React.ReactNode }) {
  return <h2 className="text-sm font-semibold text-ink">{children}</h2>;
}

export const inputClass =
  'w-full rounded-xl border border-line bg-field px-3 py-2 text-sm text-ink placeholder:text-faint focus:border-primary/50 focus:outline-none';
export const primaryButton =
  'inline-flex items-center gap-1.5 rounded-xl bg-primary px-3.5 py-1.5 text-xs font-semibold text-on-primary transition hover:bg-primary-hover disabled:opacity-40';
export const secondaryButton =
  'inline-flex items-center gap-1.5 rounded-xl border border-edge bg-control px-3 py-1.5 text-xs font-medium text-soft transition hover:bg-active hover:text-ink disabled:opacity-40';
export const cardClass = 'rounded-2xl border border-line bg-surface p-4';
