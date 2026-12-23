import { Loader2, Wind } from 'lucide-react';
import type { BreezeState } from '../lib/api';
import { chatTitle } from '../lib/notes';
import { JobCard } from './Cards';
import { useWorkspace } from '../lib/workspace';

export function BackgroundWork({ state, cancelJob }: { state: BreezeState | null; cancelJob: (id: string) => void }) {
  const { openChat } = useWorkspace();
  const checks = (state?.threads ?? []).filter((t) => t.follow?.checking);
  const jobs = (state?.jobs ?? []).filter((j) => j.status === 'running');
  const count = checks.length + jobs.length;
  if (!count) return <Wind className="size-6 shrink-0 text-amber-400" />;
  return (
    <>
      <button
        type="button"
        title="Background work"
        aria-label={`Background work, ${count} running`}
        popoverTarget="background-work"
        className="flex shrink-0 items-center gap-1.5 rounded-lg p-1 text-xs text-amber-300 hover:bg-white/5"
      >
        <Loader2 className="size-4 motion-safe:animate-spin" /> {count}
      </button>
      <div
        id="background-work"
        popover="auto"
        className="fixed inset-auto top-16 left-3 m-0 max-h-[75dvh] w-[min(28rem,92vw)] space-y-3 overflow-y-auto rounded-2xl border border-white/10 bg-[#14161b] p-4 text-zinc-100 shadow-xl"
      >
        <h2 className="text-sm font-semibold">Background work</h2>
        {checks.map((t) => (
          <button
            key={t.id}
            type="button"
            onClick={(e) => {
              e.currentTarget.closest<HTMLElement>('[popover]')?.hidePopover();
              openChat(t.id);
            }}
            className="block w-full truncate text-left text-sm text-amber-300 hover:underline"
          >
            {chatTitle(t)} →
          </button>
        ))}
        {jobs.map((job) => <JobCard key={job.id} job={job} compact onCancel={cancelJob} />)}
      </div>
    </>
  );
}
