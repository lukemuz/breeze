import { useState } from 'react';
import { Check, ChevronDown, ChevronRight, ShieldAlert, Square, X } from 'lucide-react';
import type { ApprovalItem, JobItem } from '../lib/api';
import { formatApprovalDetail, relativeTime } from '../lib/format';
import { Markdown } from './Markdown';

export function ApprovalCard({
  item,
  busy,
  onResolve,
}: {
  item: ApprovalItem;
  busy: boolean;
  onResolve: (id: string, approved: boolean, edit?: string) => void;
}) {
  const [edit, setEdit] = useState<string>();
  const note = item.editor === 'note' ? JSON.parse(item.detail) : undefined;
  const worker = item.editor === 'prompt' ? JSON.parse(item.detail) : undefined;
  return (
    <div className="rounded-2xl border border-amber-500/35 bg-amber-500/[0.06] p-4 shadow-lg shadow-black/20">
      <div className="flex items-start justify-between gap-3">
        <div className="flex items-center gap-2 text-xs font-medium uppercase tracking-wider text-amber-300">
          <ShieldAlert className="h-4 w-4" />
          <span>
            Approval needed ·{' '}
            {note ? 'Notebook' : item.tool.startsWith('mcp_') ? 'External tool' : item.tool.replace(/^delegate_/, '').replaceAll('_', ' ')}
          </span>
        </div>
        <span className="text-xs text-zinc-500">{relativeTime(item.created_at)}</span>
      </div>
      <p className="mt-1.5 text-sm font-medium text-zinc-100">{item.title}</p>
      {note && (
        <div className="mt-2 text-xs leading-relaxed text-zinc-300">
          <p>{note.project || 'Unfiled'} · Chat and linked goals</p>
          {note.before && (
            <>
              <p className="mt-2 text-zinc-400">Current text</p>
              <pre className="max-h-40 overflow-auto whitespace-pre-wrap">{note.before}</pre>
              <p className="mt-2 text-zinc-400">Replacement</p>
            </>
          )}
        </div>
      )}
      {edit !== undefined ? (
        <label className="mt-3 block text-xs text-zinc-300">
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
        <div className="mt-2 max-h-56 overflow-y-auto rounded-xl border border-zinc-800/80 bg-[#0d0e11]/80 p-3 text-xs leading-relaxed whitespace-pre-wrap text-zinc-300">
          {item.tool.startsWith('delegate_') ? formatApprovalDetail(item.detail) : (note?.text ?? item.detail)}
        </div>
      )}
      <div className="mt-3 flex flex-wrap items-center gap-2">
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
        <button
          type="button"
          disabled={busy || (edit !== undefined && !edit.trim())}
          onClick={() => onResolve(item.id, true, edit)}
          className="inline-flex items-center gap-1.5 rounded-xl bg-amber-500 px-3.5 py-1.5 text-xs font-semibold text-zinc-950 transition hover:bg-amber-400 disabled:opacity-50"
        >
          <Check className="h-3.5 w-3.5" />
          {edit === undefined ? 'Approve' : 'Approve edits'}
        </button>
        <button
          type="button"
          disabled={busy}
          onClick={() => onResolve(item.id, false)}
          className="inline-flex items-center gap-1.5 rounded-xl border border-zinc-700 bg-zinc-900 px-3.5 py-1.5 text-xs font-medium text-zinc-300 transition hover:bg-zinc-800 hover:text-zinc-100 disabled:opacity-50"
        >
          <X className="h-3.5 w-3.5" />
          Deny
        </button>
      </div>
    </div>
  );
}

const jobStatusStyles: Record<string, string> = {
  running: 'bg-sky-500/15 text-sky-300 border-sky-500/30',
  done: 'bg-emerald-500/15 text-emerald-300 border-emerald-500/30',
  failed: 'bg-rose-500/15 text-rose-300 border-rose-500/30',
  canceled: 'bg-zinc-700/40 text-zinc-400 border-zinc-700',
};

export function JobCard({ job, onCancel }: { job: JobItem; onCancel: (id: string) => void }) {
  const [expanded, setExpanded] = useState(job.status === 'running');
  return (
    <div className="rounded-2xl border border-zinc-800/80 bg-[#14161b] p-4 transition hover:border-zinc-700/80">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <span className="font-mono text-xs font-semibold text-zinc-200">{job.worker}</span>
            <span
              className={`inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-[11px] font-medium ${jobStatusStyles[job.status] ?? jobStatusStyles.canceled}`}
            >
              {job.status === 'running' && <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-sky-400" />}
              {job.status}
            </span>
            <span className="text-xs text-zinc-500">{relativeTime(job.started_at)}</span>
          </div>
          <p className="mt-2 text-sm text-zinc-200">{job.prompt}</p>
          {job.last_log && <p className="mt-1.5 truncate font-mono text-xs text-zinc-400">{job.last_log}</p>}
        </div>
        <div className="flex shrink-0 items-center gap-2">
          {job.status === 'running' && (
            <button
              type="button"
              onClick={() => onCancel(job.id)}
              className="inline-flex items-center gap-1 rounded-lg border border-rose-500/40 bg-rose-500/10 px-2.5 py-1 text-xs font-medium text-rose-300 hover:bg-rose-500/20"
            >
              <Square className="h-3 w-3 fill-current" />
              Cancel
            </button>
          )}
          <button
            type="button"
            onClick={() => setExpanded((v) => !v)}
            className="rounded-lg p-1 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-200"
            aria-label="Toggle job details"
          >
            {expanded ? <ChevronDown className="h-4 w-4" /> : <ChevronRight className="h-4 w-4" />}
          </button>
        </div>
      </div>
      {expanded && (
        <div className="mt-3 space-y-3 border-t border-zinc-800/80 pt-3">
          {job.work_dir && <div className="font-mono text-[11px] text-zinc-500">{job.work_dir}</div>}
          {job.error && <div className="rounded-xl border border-rose-500/30 bg-rose-500/10 p-3 text-xs text-rose-200">{job.error}</div>}
          {job.summary && (
            <div className="rounded-xl bg-[#0d0e11] p-3.5">
              <Markdown content={job.summary} />
            </div>
          )}
          {job.logs?.length > 0 && (
            <div className="max-h-40 space-y-1 overflow-y-auto rounded-xl bg-[#0b0c0f] p-2.5 font-mono text-[11px] text-zinc-400">
              {job.logs.map((line, idx) => (
                <div key={idx} className="truncate">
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

export function SectionTitle({ children, tone = 'muted' }: { children: React.ReactNode; tone?: 'muted' | 'amber' }) {
  return (
    <h2 className={`text-xs font-semibold uppercase tracking-wider ${tone === 'amber' ? 'text-amber-400' : 'text-zinc-500'}`}>
      {children}
    </h2>
  );
}

export const inputClass =
  'w-full rounded-xl border border-zinc-800 bg-[#0d0e11] px-3 py-2 text-sm text-zinc-100 placeholder:text-zinc-500 focus:border-amber-500/50 focus:outline-none';
export const primaryButton =
  'inline-flex items-center gap-1.5 rounded-xl bg-amber-500 px-3.5 py-1.5 text-xs font-semibold text-zinc-950 transition hover:bg-amber-400 disabled:opacity-40';
export const secondaryButton =
  'inline-flex items-center gap-1.5 rounded-xl border border-zinc-700 bg-zinc-900 px-3 py-1.5 text-xs font-medium text-zinc-300 transition hover:bg-zinc-800 hover:text-zinc-100 disabled:opacity-40';
export const cardClass = 'rounded-2xl border border-zinc-800/80 bg-[#14161b] p-4';
