import { ArrowRight, CornerDownRight, Loader2, Square } from 'lucide-react';
import type { ChatThread } from '../lib/api';
import type { TaskReport } from '../lib/chat';
import { errorMessage, relativeTime } from '../lib/format';
import { chatTitle } from '../lib/notes';
import { useWorkspace } from '../lib/workspace';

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
  const stop = async () => {
    try {
      await w.client.cancelChat(task.id);
    } catch (err) {
      w.notify(errorMessage(err, 'Could not stop this'));
    }
    w.refresh();
  };
  return (
    <div className="flex items-center rounded-xl border border-line bg-surface">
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
      {working(task) && (
        <button
          type="button"
          aria-label={'Stop ' + chatTitle(task)}
          title="Stop"
          className="mr-1 shrink-0 rounded-lg p-2.5 text-dim hover:bg-hover hover:text-danger"
          onClick={() => void stop()}
        >
          <Square size={13} className="fill-current" />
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
