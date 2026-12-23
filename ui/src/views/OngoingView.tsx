import { Repeat } from 'lucide-react';
import { FollowControls } from '../components/Follow';
import { WorkerDispatch } from '../components/WorkerDispatch';
import { cardClass } from '../components/Cards';
import { followStatus, ongoing } from '../lib/follow';
import { chatTitle } from '../lib/notes';
import { useWorkspace } from '../lib/workspace';

/** Everything Breeze keeps doing without being asked again. */
export function OngoingView({
  onRunWorker,
  onCancelJob,
}: {
  onRunWorker: (worker: string, prompt: string, workDir: string) => Promise<boolean>;
  onCancelJob: (id: string) => void;
}) {
  const w = useWorkspace();
  const list = ongoing(w.state?.threads ?? []);
  const workers = w.state?.workers ?? [];
  const jobs = w.state?.jobs ?? [];
  return (
    <div className="min-h-0 flex-1 overflow-y-auto px-4 pb-safe">
      <div className="mx-auto max-w-3xl space-y-3 py-6">
        {!list.length && (
          <div className="py-12 text-center text-sm text-zinc-400">
            <Repeat className="mx-auto mb-3 size-6 text-zinc-600" />
            <p className="text-zinc-200">Breeze isn’t doing anything on its own.</p>
            <p className="mt-1">Ask in any chat, such as “tell me when fares to Lisbon drop” or “plan my dinners every Sunday”.</p>
          </div>
        )}
        {list.map((t) => (
          <section key={t.id} aria-label={chatTitle(t)} className={cardClass + ' space-y-3 p-4'}>
            <button type="button" className="block w-full text-left hover:text-amber-100" onClick={() => w.openChat(t.id)}>
              <span className="flex items-baseline justify-between gap-3">
                <span className="min-w-0 truncate text-sm font-semibold">{chatTitle(t)}</span>
                <span className={'shrink-0 text-xs ' + (t.asking || t.follow!.failing ? 'text-amber-200' : 'text-zinc-400')}>
                  {followStatus(t.follow!, t.asking)}
                </span>
              </span>
              <span className="mt-1 line-clamp-3 text-sm break-words text-zinc-300">{t.follow!.what}</span>
            </button>
            <FollowControls chat={t.id} follow={t.follow!} />
          </section>
        ))}
        {(jobs.length > 0 || workers.some((v) => v.enabled && v.installed)) && (
          <details className="pt-4">
            <summary className="cursor-pointer py-2 text-sm text-zinc-400 hover:text-zinc-200">Coding CLI jobs ({jobs.length})</summary>
            <div className="pt-2">
              <WorkerDispatch
                workers={workers}
                jobs={jobs}
                workspaceRoot={w.state?.settings.workspace_root ?? ''}
                onRun={onRunWorker}
                onCancel={onCancelJob}
              />
            </div>
          </details>
        )}
      </div>
    </div>
  );
}
