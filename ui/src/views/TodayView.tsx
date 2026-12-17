import { useState } from 'react';
import { ArrowRight, Clock, LayoutGrid, Loader2, RotateCcw, Send, Sparkles, X } from 'lucide-react';
import type { ArtifactMeta, BreezeState, Goal } from '../lib/api';
import { formatInterval, relativeTime } from '../lib/format';
import { ApprovalCard, JobCard, SectionTitle, cardClass, inputClass, primaryButton, secondaryButton } from '../components/Cards';
import { EXAMPLE_GOALS, GoalStatusBadge } from '../components/GoalBits';
import { Markdown } from '../components/Markdown';

function plural(n: number, word: string): string {
  return `${n} ${word}${n === 1 ? '' : 's'}`;
}

export interface TodayActions {
  resolveApproval: (id: string, approved: boolean) => void;
  answerGoal: (id: string, answer: string) => Promise<boolean>;
  runGoal: (id: string) => void;
  dismissInbox: (id: string) => void;
  cancelJob: (id: string) => void;
  openGoal: (id: string) => void;
  openArtifact: (slug: string) => void;
  startExample: (text: string) => void;
}

function NeedsUserCard({ goal, onAnswer, onOpen }: { goal: Goal; onAnswer: TodayActions['answerGoal']; onOpen: () => void }) {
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

function GoalRow({ goal, onOpen, trailing }: { goal: Goal; onOpen: () => void; trailing?: React.ReactNode }) {
  const last = goal.last_run;
  return (
    <div className="flex items-center gap-3 rounded-xl px-3 py-2.5 transition hover:bg-zinc-800/40">
      <button type="button" onClick={onOpen} className="min-w-0 flex-1 text-left">
        <div className="flex items-center gap-2">
          <span className="truncate text-sm font-medium text-zinc-100">{goal.title}</span>
          <GoalStatusBadge goal={goal} />
        </div>
        <div className="mt-0.5 truncate text-xs text-zinc-500">
          {last?.summary || last?.error || goal.objective}
        </div>
      </button>
      <div className="shrink-0 text-right text-[11px] text-zinc-500">{trailing}</div>
    </div>
  );
}

export function TodayView({
  state,
  pinned,
  actions,
  approvalBusy,
}: {
  state: BreezeState | null;
  pinned: ArtifactMeta[];
  actions: TodayActions;
  approvalBusy: boolean;
}) {
  const goals = state?.goals ?? [];
  const approvals = (state?.approvals ?? []).filter((a) => a.status === 'pending');
  const needsUser = goals.filter((g) => g.status === 'needs_user');
  const running = goals.filter((g) => g.running);
  const runningJobs = (state?.jobs ?? []).filter((j) => j.status === 'running');
  const monitoring = goals
    .filter((g) => g.status === 'active' && !g.running)
    .sort((a, b) => Date.parse(a.next_run_at) - Date.parse(b.next_run_at));
  const finished = goals.filter((g) => (g.status === 'done' || g.status === 'failed') && !g.running);
  const inbox = state?.inbox ?? [];
  const goalTitle = (id?: string) => goals.find((g) => g.id === id)?.title;

  const nothingYet = goals.length === 0 && inbox.filter((i) => i.kind !== 'notice').length === 0;

  return (
    <div className="flex-1 overflow-y-auto px-4 py-6">
      <div className="mx-auto max-w-3xl space-y-7">
        <div>
          <h1 className="text-xl font-semibold tracking-tight text-zinc-50">Today</h1>
          <p className="text-xs text-zinc-500">
            {plural(goals.filter((g) => g.status === 'active').length, 'goal')} running in the background ·{' '}
            {approvals.length + needsUser.length === 0 ? 'nothing needs you' : `${approvals.length + needsUser.length} need you`}
          </p>
        </div>

        {(approvals.length > 0 || needsUser.length > 0) && (
          <section className="space-y-3">
            <SectionTitle tone="amber">Needs you</SectionTitle>
            {approvals.map((a) => (
              <ApprovalCard key={a.id} item={a} busy={approvalBusy} onResolve={actions.resolveApproval} />
            ))}
            {needsUser.map((g) => (
              <NeedsUserCard key={g.id} goal={g} onAnswer={actions.answerGoal} onOpen={() => actions.openGoal(g.id)} />
            ))}
          </section>
        )}

        {(running.length > 0 || runningJobs.length > 0) && (
          <section className="space-y-2">
            <SectionTitle>Working on</SectionTitle>
            <div className={`${cardClass} space-y-1 p-2`}>
              {running.map((g) => (
                <GoalRow
                  key={g.id}
                  goal={g}
                  onOpen={() => actions.openGoal(g.id)}
                  trailing={<Loader2 className="ml-auto h-3.5 w-3.5 animate-spin text-sky-400" />}
                />
              ))}
            </div>
            {runningJobs.map((j) => (
              <JobCard key={j.id} job={j} onCancel={actions.cancelJob} />
            ))}
          </section>
        )}

        {inbox.length > 0 && (
          <section className="space-y-3">
            <SectionTitle>Updates</SectionTitle>
            {inbox.map((item) => (
              <div key={item.id} className={`${cardClass} p-5`}>
                <div className="flex items-start justify-between gap-3">
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-2 text-xs text-zinc-500">
                      <span className="rounded-md bg-zinc-800 px-2 py-0.5 font-mono text-[10px] uppercase tracking-wider text-zinc-400">
                        {item.kind === 'goal' ? (item.outcome ?? 'goal').replace('_', ' ') : item.kind}
                      </span>
                      <span>{relativeTime(item.created_at)}</span>
                      {item.goal_id && goalTitle(item.goal_id) && (
                        <button
                          type="button"
                          onClick={() => actions.openGoal(item.goal_id!)}
                          className="inline-flex items-center gap-1 text-amber-400/90 hover:text-amber-300"
                        >
                          {goalTitle(item.goal_id)}
                          <ArrowRight className="h-3 w-3" />
                        </button>
                      )}
                    </div>
                    <h3 className="mt-1.5 text-base font-semibold text-zinc-100">{item.title}</h3>
                  </div>
                  <button
                    type="button"
                    onClick={() => actions.dismissInbox(item.id)}
                    className="rounded-lg p-1.5 text-zinc-500 transition hover:bg-zinc-800 hover:text-zinc-200"
                    aria-label="Dismiss"
                  >
                    <X className="h-4 w-4" />
                  </button>
                </div>
                {item.body && (
                  <div className="mt-3">
                    <Markdown content={item.body} />
                  </div>
                )}
              </div>
            ))}
          </section>
        )}

        {nothingYet && (
          <section className="rounded-2xl border border-dashed border-zinc-800 p-6">
            <div className="flex items-center gap-2 text-sm font-semibold text-zinc-100">
              <Sparkles className="h-4 w-4 text-amber-400" />
              Give Breeze something to keep an eye on
            </div>
            <p className="mt-1 text-xs text-zinc-400">
              A goal keeps running in the background. Breeze checks on its own schedule, keeps notes, and only
              tells you when something changed or it needs a decision.
            </p>
            <div className="mt-4 flex flex-wrap gap-2">
              {EXAMPLE_GOALS.map((g) => (
                <button
                  key={g}
                  type="button"
                  onClick={() => actions.startExample(g)}
                  className="rounded-xl border border-zinc-800 bg-[#14161b] px-3.5 py-2 text-left text-xs text-zinc-300 transition hover:border-zinc-700 hover:bg-zinc-800/80 hover:text-zinc-100"
                >
                  {g}
                </button>
              ))}
            </div>
          </section>
        )}

        {monitoring.length > 0 && (
          <section className="space-y-2">
            <SectionTitle>Monitoring</SectionTitle>
            <div className={`${cardClass} space-y-1 p-2`}>
              {monitoring.map((g) => (
                <GoalRow
                  key={g.id}
                  goal={g}
                  onOpen={() => actions.openGoal(g.id)}
                  trailing={
                    <span className="inline-flex items-center gap-1">
                      <Clock className="h-3 w-3" />
                      {relativeTime(g.next_run_at) || 'soon'} · every {formatInterval(g.min_interval)}
                    </span>
                  }
                />
              ))}
            </div>
          </section>
        )}

        {finished.length > 0 && (
          <section className="space-y-2">
            <SectionTitle>Finished or stopped</SectionTitle>
            <div className={`${cardClass} space-y-1 p-2`}>
              {finished.map((g) => (
                <GoalRow
                  key={g.id}
                  goal={g}
                  onOpen={() => actions.openGoal(g.id)}
                  trailing={
                    g.status === 'failed' ? (
                      <button type="button" onClick={() => actions.runGoal(g.id)} className={secondaryButton}>
                        <RotateCcw className="h-3 w-3" />
                        Retry
                      </button>
                    ) : (
                      relativeTime(g.updated_at)
                    )
                  }
                />
              ))}
            </div>
          </section>
        )}

        {pinned.length > 0 && (
          <section className="space-y-2.5">
            <SectionTitle>Pinned dashboards</SectionTitle>
            <div className="grid gap-3 sm:grid-cols-2">
              {pinned.map((art) => (
                <button
                  key={art.slug}
                  type="button"
                  onClick={() => actions.openArtifact(art.slug)}
                  className={`${cardClass} text-left transition hover:border-amber-500/40`}
                >
                  <div className="flex items-center justify-between">
                    <span className="inline-flex items-center gap-2 text-sm font-semibold text-zinc-100">
                      <LayoutGrid className="h-4 w-4 text-amber-400" />
                      {art.title}
                    </span>
                    <span className="text-[11px] text-zinc-500">{relativeTime(art.updated_at)}</span>
                  </div>
                  <p className="mt-1 line-clamp-2 text-xs text-zinc-400">{art.description}</p>
                </button>
              ))}
            </div>
          </section>
        )}
      </div>
    </div>
  );
}
