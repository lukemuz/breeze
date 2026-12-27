import { useState } from 'react';
import { Check, ShieldAlert, X } from 'lucide-react';
import type { ApprovalItem, Lasting } from '../lib/api';
import { argumentRows, relativeTime } from '../lib/format';
import { Diff } from './Diff';

export function ApprovalCard({
  item,
  busy,
  onResolve,
}: {
  item: ApprovalItem;
  busy: boolean;
  onResolve: (id: string, approved: boolean, edit?: string, lasting?: Lasting) => void;
}) {
  const [edit, setEdit] = useState<string>();
  const note = item.editor === 'note' ? JSON.parse(item.detail) : undefined;
  // Work in a linked folder: a diff to read, or a command.
  const files = ['agent_permission', 'edit_files', 'run_command'].includes(item.tool);
  const follow = item.tool === 'follow_up';
  const place = item.tool === 'work_in';
  const rows = item.editor === 'json' ? argumentRows(item.detail) : [];
  return (
    <div id={'approval-' + item.id} className="rounded-2xl border border-primary/35 bg-primary/[0.06] p-4 shadow-lg shadow-shade">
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
          {note ? 'Note text' : 'Tool arguments (JSON)'}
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
        files ? (
          <Diff text={item.detail} className="mt-2 max-h-[45dvh] border border-line" />
        ) : place ? (
          <p className="mt-1 text-sm break-words whitespace-pre-line text-soft">{item.detail}</p>
        ) : !follow && (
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
            ) : (
              (note?.text ?? item.detail)
            )}
          </div>
        )
      )}
      {follow && <p className="mt-1 text-xs text-dim">It would look again on its own and write here when something matters. You can stop it anytime.</p>}
      {place && item.can_auto && (
        <p className="mt-2 text-xs text-faint">
          “Approve for me” skips those questions in this folder, also while you’re away. You can end it above the message box.
        </p>
      )}
      {item.can_always && edit === undefined && (
        <p className="mt-2 text-xs text-faint">
          {item.can_auto &&
            `“Approve for me” ${item.tool === 'agent_permission' ? 'lets the agent decide which steps are safe' : 'covers edits and sandboxed commands'}. `}
          {item.can_auto ? 'It also covers this chat while you’re away, like “Always”. ' : '“Always” also covers this chat while you’re away. '}
          {files ? 'You can end it above the message box.' : 'End it with the plug in the message box.'}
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
          {follow ? 'Keep going' : edit !== undefined ? 'Allow with edits' : item.can_always ? 'Allow once' : 'Allow'}
        </button>
        {item.can_auto && (
          <button type="button" className={secondaryButton} disabled={busy} onClick={() => onResolve(item.id, true, undefined, 'auto')}>
            Approve for me
          </button>
        )}
        {item.can_always && edit === undefined && (
          <button type="button" className={secondaryButton} disabled={busy} onClick={() => onResolve(item.id, true, undefined, 'always')}>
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
            onClick={() => setEdit(edit === undefined ? (note?.text ?? item.detail) : undefined)}
          >
            {edit === undefined ? 'Edit' : 'Revert'}
          </button>
        )}
      </div>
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
