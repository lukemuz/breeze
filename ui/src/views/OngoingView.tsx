import { Repeat } from 'lucide-react';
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
  const rank = (t: (typeof threads)[number]) => (t.asking ? 0 : working(t) ? 1 : 2);
  const tasks = threads
    .filter((t) => t.parent)
    .sort((a, b) => rank(a) - rank(b))
    .slice(0, 20);
  return (
    <div className="min-h-0 flex-1 overflow-y-auto px-4 pb-safe">
      <div className="mx-auto max-w-3xl space-y-3 py-6">
        {!list.length && !tasks.length && (
          <div className="py-12 text-center text-sm text-dim">
            <Repeat className="mx-auto mb-3 size-6 text-faint" />
            <p className="text-ink">Breeze isn’t doing anything on its own.</p>
            <p className="mt-1">Ask in any chat, such as “tell me when fares to Lisbon drop” or “plan my dinners every Sunday”.</p>
          </div>
        )}
        {list.map((t) => (
          <section key={t.id} aria-label={chatTitle(t)} className={cardClass + ' space-y-3 p-4'}>
            <button type="button" className="block w-full text-left hover:text-ink" onClick={() => w.openChat(t.id)}>
              <span className="flex items-baseline justify-between gap-3">
                <span className="min-w-0 truncate text-sm font-semibold">{chatTitle(t)}</span>
                <span className={'shrink-0 text-xs ' + (t.asking || t.follow!.failing ? 'text-accent' : 'text-dim')}>
                  {followStatus(t.follow!, t.asking)}
                </span>
              </span>
              <span className="mt-1 line-clamp-3 text-sm break-words text-soft">{t.follow!.what}</span>
            </button>
            <FollowControls chat={t.id} follow={t.follow!} />
          </section>
        ))}
        {tasks.length > 0 && (
          <section aria-label="Background tasks" className="space-y-2 pt-4">
            <SectionTitle>Background tasks</SectionTitle>
            {tasks.map((t) => (
              <TaskRow key={t.id} task={t} />
            ))}
          </section>
        )}
      </div>
    </div>
  );
}
