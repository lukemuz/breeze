import { Loader2 } from 'lucide-react';
import type { ChatThread } from '../lib/api';
import { TaskRow, working } from './Tasks';

/** Shows what is running while you are elsewhere. */
export function BackgroundWork({ threads }: { threads: ChatThread[] }) {
  const running = threads.filter((t) => t.follow?.checking || (t.parent && working(t)));
  if (!running.length) return null;
  const close = () => document.getElementById('background-work')?.hidePopover();
  return (
    <>
      <button
        type="button"
        title="Background work"
        aria-label={`Background work, ${running.length} running`}
        popoverTarget="background-work"
        className="flex shrink-0 items-center gap-1.5 rounded-lg p-1 text-xs text-accent hover:bg-hover"
      >
        <Loader2 className="size-4 motion-safe:animate-spin" /> {running.length}
      </button>
      <div
        id="background-work"
        popover="auto"
        className="fixed inset-auto top-16 right-3 m-0 max-h-[75dvh] w-[min(28rem,92vw)] space-y-2 overflow-y-auto rounded-2xl border border-line bg-surface p-4 text-ink shadow-xl"
      >
        <h2 className="mb-3 text-sm font-semibold">Background work</h2>
        {running.map((t) => (
          <TaskRow key={t.id} task={t} onOpen={close} />
        ))}
      </div>
    </>
  );
}
