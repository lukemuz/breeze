import { ChevronDown, Repeat } from 'lucide-react';
import { FollowControls } from '../components/Follow';
import { TaskRow, working } from '../components/Tasks';
import { cardClass, SectionTitle } from '../components/Cards';
import { followStatus, ongoing } from '../lib/follow';
import { chatTitle } from '../lib/notes';
import { useWorkspace } from '../lib/workspace';

/** Everything Breeze keeps doing without being asked again, and its background tasks. */
export function OngoingView() {
  const w = useWorkspace();
  const threads = w.state?.threads ?? [];
  const list = ongoing(threads);
  const rank = (t: (typeof threads)[number]) => (t.asking ? 0 : working(t) ? 1 : t.copy ? 2 : 3);
  const allTasks = threads
    .filter((t) => t.parent)
    .sort((a, b) => rank(a) - rank(b))
    .slice(0, 20);
  const activeTasks = allTasks.filter((t) => working(t) || t.asking || t.copy);
  const doneTasks = allTasks.filter((t) => !working(t) && !t.asking && !t.copy);

  return (
    <div className="min-h-0 flex-1 overflow-y-auto px-5 pb-safe sm:px-8">
      <div className="mx-auto max-w-2xl space-y-6 pt-6 pb-16 sm:pt-10">
        <header className="border-b border-line pb-5">
          <h1 className="studio-title">Ongoing</h1>
          <p className="mt-1.5 text-sm text-dim">Scheduled checks and background tasks Breeze runs for you.</p>
        </header>

        {!list.length && !activeTasks.length && !doneTasks.length && (
          <div className="py-12 text-center text-sm text-dim">
            <Repeat className="mx-auto mb-3 size-6 text-faint" />
            <p className="text-ink">Breeze isn’t doing anything on its own.</p>
            <p className="mt-1">Ask in any chat, such as “check tests every morning” or “tell me when fares drop”.</p>
          </div>
        )}

        {list.length > 0 && (
          <section aria-label="Scheduled checks" className="space-y-3">
            <SectionTitle>Scheduled checks</SectionTitle>
            {list.map((t) => (
              <section key={t.id} aria-label={chatTitle(t)} className={cardClass + ' space-y-3 p-4'}>
                <button type="button" className="block w-full text-left hover:text-ink" onClick={() => w.openChat(t.id)}>
                  <span className="flex items-baseline justify-between gap-3">
                    <span className="min-w-0 truncate text-sm font-semibold text-strong">{chatTitle(t)}</span>
                    <span className={'shrink-0 text-xs ' + (t.asking || t.follow!.failing ? 'text-accent' : 'text-dim')}>
                      {followStatus(t.follow!, t.asking)}
                    </span>
                  </span>
                  <span className="mt-1 line-clamp-3 text-sm break-words text-soft">{t.follow!.what}</span>
                </button>
                <FollowControls chat={t.id} follow={t.follow!} />
              </section>
            ))}
          </section>
        )}

        {activeTasks.length > 0 && (
          <section aria-label="Background tasks" className="space-y-2.5">
            <SectionTitle>Background tasks</SectionTitle>
            {activeTasks.map((t) => (
              <TaskRow key={t.id} task={t} />
            ))}
          </section>
        )}

        {doneTasks.length > 0 && (
          <details className="group/done">
            <summary className="flex cursor-pointer list-none items-center gap-1.5 py-1 text-xs text-dim hover:text-ink">
              <ChevronDown className="size-3.5 -rotate-90 transition-transform group-open/done:rotate-0" />
              Completed tasks · {doneTasks.length}
            </summary>
            <div className="mt-2.5 space-y-2">
              {doneTasks.map((t) => (
                <TaskRow key={t.id} task={t} />
              ))}
            </div>
          </details>
        )}
      </div>
    </div>
  );
}
