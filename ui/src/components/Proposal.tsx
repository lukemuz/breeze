import { useState } from 'react';
import { Loader2, Send } from 'lucide-react';
import type { Goal } from '../lib/api';
import { errorMessage, relativeTime } from '../lib/format';
import { useWorkspace } from '../lib/workspace';
import { primaryButton, secondaryButton, inputClass } from './Cards';

export function NeedsUserCard({
  goal,
  onAnswer,
  onOpen,
}: {
  goal: Goal;
  onAnswer: (id: string, answer: string) => Promise<boolean>;
  onOpen: () => void;
}) {
  const [answer, setAnswer] = useState('');
  const [sending, setSending] = useState(false);
  const submit = async () => {
    if (!answer.trim()) return;
    setSending(true);
    if (await onAnswer(goal.id, answer.trim())) setAnswer('');
    setSending(false);
  };
  return (
    <div className="rounded-2xl border border-amber-500/35 bg-amber-500/[0.06] p-4">
      <div className="flex items-start justify-between gap-3">
        <button type="button" onClick={onOpen} className="text-left text-sm font-semibold text-zinc-100 hover:text-amber-200">
          {goal.title}
        </button>
        <span className="shrink-0 text-xs text-zinc-500">{relativeTime(goal.last_run?.finished_at)}</span>
      </div>
      {goal.last_run?.summary && <p className="mt-1 text-xs text-zinc-400">{goal.last_run.summary}</p>}
      <p className="mt-2 text-sm text-amber-100">{goal.question}</p>
      <div className="mt-3 flex items-end gap-2">
        <textarea
          rows={1}
          value={answer}
          onChange={(e) => setAnswer(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && !e.shiftKey) {
              e.preventDefault();
              submit();
            }
          }}
          placeholder="Answer, and the goal picks up from here…"
          className={`${inputClass} min-h-[38px] resize-none`}
        />
        <button type="button" disabled={!answer.trim() || sending} onClick={submit} className={`${primaryButton} h-[38px]`}>
          {sending ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Send className="h-3.5 w-3.5" />}
          Answer
        </button>
      </div>
    </div>
  );
}

export function Proposal({ goal }: { goal: Goal }) {
  const w = useWorkspace();
  const [reason, setReason] = useState('');
  const [busy, setBusy] = useState(false);
  const [editing, setEditing] = useState(false);
  const [input, setInput] = useState(goal.action?.input || '');
  const a = goal.action;
  if (!a || goal.status !== 'waiting_approval') return null;
  const note = w.notes.find((n) => n.id === goal.note_id);
  const server = w.state?.mcp?.find((s) => s.tools.some((t) => t.id === a.connector_revision));
  const external = server?.tools.find((t) => t.id === a.connector_revision);
  const revoked = a.kind === 'mcp' && !external;
  const target =
    a.kind === 'append_note' || a.kind === 'add_task'
      ? (a.kind === 'add_task' ? 'Add task to ' : 'Append to ') + (note?.title || goal.note_id)
      : a.kind === 'update_app'
        ? 'Replace saved data for ' + a.target
        : a.kind === 'mcp'
          ? [server?.remote ? server.description : a.target, external?.account, a.tool].filter(Boolean).join(' · ')
          : [a.kind, a.mode, a.folder].join(' · ');
  const resolve = async (approved: boolean) => {
    if (busy) return;
    setBusy(true);
    try {
      await w.client.resolveAction(goal, approved, reason);
      w.notify(approved ? 'Action approved' : 'Action declined');
    } catch (err) {
      w.notify(errorMessage(err, 'Could not resolve action'));
    } finally {
      setBusy(false);
      w.refresh();
      void w.reload();
    }
  };
  return (
    <div className="space-y-3 rounded-2xl border border-amber-500/30 bg-amber-500/5 p-4">
      <button className="text-sm font-semibold text-amber-200" onClick={() => w.openGoal(goal.id)}>
        {goal.title}
      </button>
      <p className="text-sm">{goal.last_run?.summary}</p>
      <p className="text-xs break-words text-zinc-300">{target}</p>
      {a.kind === 'mcp' && (
        <p className="text-xs text-amber-200">
          This sends the arguments below to an external tool. Its response is saved and shared with the goal’s model.
        </p>
      )}
      {revoked && <p className="text-sm text-amber-200">Access changed. Decline this request and review the goal’s connections.</p>}
      {a.before && (
        <>
          <p className="text-xs">Current data</p>
          <pre className="max-h-52 overflow-auto rounded-lg p-2 text-xs whitespace-pre-wrap">{a.before}</pre>
          <p className="text-xs">Proposed replacement</p>
        </>
      )}
      {a.previous && (
        <>
          <p className="text-xs">Previous draft</p>
          <pre className="max-h-40 overflow-auto text-xs whitespace-pre-wrap text-zinc-400">{a.previous}</pre>
          <p className="text-xs">Revised draft · new approval required</p>
        </>
      )}
      <pre className="max-h-64 overflow-auto rounded-lg bg-black/30 p-3 text-xs leading-5 break-words whitespace-pre-wrap">{a.input}</pre>
      {editing ? (
        <>
          <textarea
            autoFocus
            aria-label="Revised draft"
            className={inputClass}
            rows={5}
            value={input}
            onChange={(e) => setInput(e.target.value)}
          />
          <div className="flex gap-2">
            <button
              className={primaryButton}
              disabled={busy || !input.trim() || input === a.input}
              onClick={async () => {
                setBusy(true);
                try {
                  await w.client.reviseAction(goal, input);
                  w.notify('Review the revised proposal');
                  setEditing(false);
                } catch (err) {
                  w.notify(errorMessage(err, 'Edit failed'));
                } finally {
                  w.refresh();
                  setBusy(false);
                }
              }}
            >
              Save for review
            </button>
            <button className={secondaryButton} disabled={busy} onClick={() => setEditing(false)}>
              Cancel
            </button>
          </div>
        </>
      ) : (
        <>
          <input
            placeholder="Reason if declining (optional)"
            className={inputClass}
            value={reason}
            onChange={(e) => setReason(e.target.value)}
          />
          <div className="flex gap-2">
            <button className={primaryButton} disabled={busy || revoked} onClick={() => void resolve(true)}>
              Approve once
            </button>
            <button className={secondaryButton} disabled={busy || revoked} onClick={() => setEditing(true)}>
              Edit
            </button>
            <button className={secondaryButton} disabled={busy} onClick={() => void resolve(false)}>
              Decline
            </button>
          </div>
        </>
      )}
    </div>
  );
}
