import { Proposal } from '../components/Proposal';
import { Briefing } from '../components/Briefing';
import { useState } from 'react';
import { Loader2, Send } from 'lucide-react';
import type { BreezeState, Goal } from '../lib/api';
import { relativeTime } from '../lib/format';
import { ApprovalCard, JobCard, SectionTitle, cardClass, inputClass, primaryButton } from '../components/Cards';
import { GoalStatusBadge } from '../components/GoalBits';

function plural(n: number, word: string): string {
  return `${n} ${word}${n === 1 ? '' : 's'}`;
}

export interface TodayActions {
  resolveApproval: (id: string, approved: boolean, edit?: string) => void;
  answerGoal: (id: string, answer: string) => Promise<boolean>;
  cancelJob: (id: string) => void;
  openGoal: (id: string) => void;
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
        <div className="mt-0.5 truncate text-xs text-zinc-500">{last?.summary || last?.error || goal.objective}</div>
      </button>
      <div className="shrink-0 text-right text-[11px] text-zinc-500">{trailing}</div>
    </div>
  );
}

export function TodayView({ state, actions, approvalBusy }: { state: BreezeState | null; actions: TodayActions; approvalBusy: boolean }) {
  const goals = state?.goals ?? [];
  const approvals = (state?.approvals ?? []).filter((a) => a.status === 'pending');
  const needsUser = goals.filter((g) => g.status === 'needs_user');
  const proposals = goals.filter((g) => g.status === 'waiting_approval');
  const attention = proposals.length + approvals.length + needsUser.length;
  const running = goals.filter((g) => g.running || g.status === 'working');
  const runningJobs = (state?.jobs ?? []).filter((j) => j.status === 'running');
  return (
    <div className="flex-1 overflow-y-auto px-4 py-6">
      <div className="mx-auto max-w-3xl space-y-7">
        <div>
          <div className="mb-2 flex flex-wrap items-center justify-between gap-3">
            <div>
              <p className="mb-1 text-xs font-medium tracking-wider text-amber-300 uppercase">
                {new Date().toLocaleDateString(undefined, { weekday: 'long', month: 'long', day: 'numeric' })}
              </p>
              <h1 className="text-3xl font-semibold tracking-tight text-zinc-50">Today</h1>
            </div>
          </div>
          <p className="text-xs text-zinc-500">
            {plural(goals.filter((g) => g.status === 'active').length, 'goal')} active · {plural(attention, 'decision')} pending · checks
            require breezed to stay online
          </p>
        </div>
        {attention > 0 && (
          <section className="space-y-3">
            <SectionTitle tone="amber">Needs you</SectionTitle>
            {proposals.map((g) => (
              <Proposal key={g.action?.id} goal={g} />
            ))}
            {approvals.map((a) => (
              <ApprovalCard key={a.id} item={a} busy={approvalBusy} onResolve={actions.resolveApproval} />
            ))}
            {needsUser.map((g) => (
              <NeedsUserCard key={g.id} goal={g} onAnswer={actions.answerGoal} onOpen={() => actions.openGoal(g.id)} />
            ))}
          </section>
        )}
        <Briefing />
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
      </div>
    </div>
  );
}
