import { useState } from 'react';
import { Archive, ArrowRight, CornerDownRight, Loader2, Square, Trash2 } from 'lucide-react';
import type { ChatThread } from '../lib/api';
import type { TaskReport } from '../lib/chat';
import { errorMessage, relativeTime } from '../lib/format';
import { chatTitle } from '../lib/notes';
import { useWorkspace } from '../lib/workspace';
import { Changes } from './Changes';

export const working = (t: ChatThread) => !!(t.running || t.busy);

function TaskStatus({ task }: { task: ChatThread }) {
  if (task.asking) return <span className="shrink-0 text-xs text-accent">Needs you</span>;
  if (working(task))
    return (
      <span className="inline-flex shrink-0 items-center gap-1.5 text-xs text-news">
        <Loader2 size={12} className="motion-safe:animate-spin" /> Working
      </span>
    );
  if (task.copy) return <span className="shrink-0 text-xs text-accent">Changes to review</span>;
  return <span className="shrink-0 text-xs text-dim">Done · {relativeTime(task.updated_at)}</span>;
}

/** A background task, which is a chat of its own. */
export function TaskRow({ task, onOpen }: { task: ChatThread; onOpen?: () => void }) {
  const w = useWorkspace();
  const [busy, setBusy] = useState(false);
  const [confirmDiscard, setConfirmDiscard] = useState(false);
  const active = working(task);
  const stop = async () => {
    setBusy(true);
    try {
      await w.client.cancelChat(task.id);
    } catch (err) {
      w.notify(errorMessage(err, 'Could not stop this'));
    } finally {
      setBusy(false);
      w.refresh();
    }
  };
  const discardCopy = async () => {
    if (!confirmDiscard) return setConfirmDiscard(true);
    setBusy(true);
    try {
      await w.client.endCopy(task.id, 'discard');
      w.notify('Copy discarded');
    } catch (err) {
      w.notify(errorMessage(err, 'Could not discard copy'));
    } finally {
      setBusy(false);
      setConfirmDiscard(false);
      w.refresh();
    }
  };
  const archive = async () => {
    setBusy(true);
    try {
      await w.client.archiveThread(task.id);
      w.notify('Task archived');
    } catch (err) {
      w.notify(errorMessage(err, 'Could not archive task'));
    } finally {
      setBusy(false);
      w.refresh();
    }
  };
  return (
    <div className="flex flex-wrap items-center rounded-xl border border-line bg-surface">
      <button
        type="button"
        className="flex min-h-11 min-w-0 flex-1 items-center gap-2.5 rounded-xl px-3 py-2 text-left hover:bg-hover"
        onClick={() => {
          onOpen?.();
          w.openChat(task.id);
        }}
      >
        <CornerDownRight size={15} className="shrink-0 text-faint" />
        <span className="min-w-0 flex-1">
          <span className="block truncate text-sm text-ink">{chatTitle(task)}</span>
          {task.folder && <span className="block truncate text-xs text-faint">{w.folderTitle(task.folder)}</span>}
        </span>
        <TaskStatus task={task} />
      </button>
      {active ? (
        <button
          type="button"
          disabled={busy}
          aria-label={'Stop ' + chatTitle(task)}
          title="Stop"
          className="mr-1 shrink-0 rounded-lg p-2.5 text-dim hover:bg-hover hover:text-danger"
          onClick={() => void stop()}
        >
          <Square size={13} className="fill-current" />
        </button>
      ) : task.copy ? (
        <div className="mr-1.5 flex shrink-0 items-center gap-1 py-1">
          <Changes folder={task.folder || ''} session={task.id} />
          <button
            type="button"
            disabled={busy}
            aria-label={'Discard copy for ' + chatTitle(task)}
            title="Discard separate copy"
            className={
              'inline-flex h-8 items-center gap-1 rounded-lg px-2 text-xs transition hover:bg-hover ' +
              (confirmDiscard ? 'font-medium text-danger' : 'text-dim hover:text-ink')
            }
            onClick={() => void discardCopy()}
          >
            <Trash2 size={13} />
            <span>{confirmDiscard ? 'Discard for good' : 'Discard'}</span>
          </button>
        </div>
      ) : (
        <button
          type="button"
          disabled={busy}
          aria-label={'Archive ' + chatTitle(task)}
          title="Archive task"
          className="mr-1 shrink-0 rounded-lg p-2.5 text-faint hover:bg-hover hover:text-ink"
          onClick={() => void archive()}
        >
          <Archive size={14} />
        </button>
      )}
    </div>
  );
}

/** Where a chat started a task. The row follows the task from there. */
export function StartedTask({ id, text }: { id: string; text: string }) {
  const { state } = useWorkspace();
  const task = state?.threads?.find((t) => t.id === id);
  return task ? <TaskRow task={task} /> : <p className="text-xs text-dim">{text}</p>;
}

/** A task's answer, in the chat that asked for it. */
export function Report({ report, children }: { report: TaskReport; children: React.ReactNode }) {
  const w = useWorkspace();
  const known = !!report.chat && w.state?.threads?.some((t) => t.id === report.chat);
  return (
    <section aria-label={'Report from ' + report.title} className="border-l-2 border-line pl-4">
      <p className="mb-2 flex flex-wrap items-center gap-x-2 text-xs text-dim">
        <span>
          <span className="font-medium text-ink">{report.title}</span> {report.status}
        </span>
        {known && (
          <button type="button" className="inline-flex items-center gap-1 link" onClick={() => w.openChat(report.chat!)}>
            Open <ArrowRight size={12} />
          </button>
        )}
      </p>
      {children}
    </section>
  );
}
