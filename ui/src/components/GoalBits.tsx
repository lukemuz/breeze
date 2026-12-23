import type { Goal, GoalOutcome, GoalStatus } from '../lib/api';

const statusStyle: Record<GoalStatus, string> = {
  waiting_approval: 'border-amber-400/30 bg-amber-500/10 text-amber-300',
  working: 'border-sky-400/30 bg-sky-500/10 text-sky-300',
  active: 'border-emerald-500/30 bg-emerald-500/10 text-emerald-300',
  paused: 'border-zinc-700 bg-zinc-800/60 text-zinc-400',
  needs_user: 'border-amber-500/40 bg-amber-500/15 text-amber-300',
  done: 'border-sky-500/30 bg-sky-500/10 text-sky-300',
  failed: 'border-rose-500/30 bg-rose-500/10 text-rose-300',
};

const statusLabel: Record<GoalStatus, string> = {
  waiting_approval: 'needs approval',
  working: 'working',
  active: 'active',
  paused: 'paused',
  needs_user: 'needs you',
  done: 'done',
  failed: 'stopped',
};

export function GoalStatusBadge({ goal }: { goal: Pick<Goal, 'status' | 'running'> }) {
  if (goal.running) {
    return (
      <span className="inline-flex items-center gap-1.5 rounded-full border border-sky-500/30 bg-sky-500/10 px-2 py-0.5 text-[11px] font-medium text-sky-300">
        <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-sky-400" />
        checking
      </span>
    );
  }
  return (
    <span className={`rounded-full border px-2 py-0.5 text-[11px] font-medium ${statusStyle[goal.status]}`}>
      {statusLabel[goal.status]}
    </span>
  );
}

const outcomeStyle: Record<GoalOutcome, string> = {
  approval: 'text-amber-300',
  progress: 'text-emerald-300',
  nothing_new: 'text-zinc-500',
  needs_user: 'text-amber-300',
  done: 'text-sky-300',
  blocked: 'text-orange-300',
  error: 'text-rose-300',
};

export function OutcomeLabel({ outcome }: { outcome: GoalOutcome }) {
  return <span className={`font-mono text-[11px] ${outcomeStyle[outcome] ?? 'text-zinc-400'}`}>{outcome.replace('_', ' ')}</span>;
}

export const EXAMPLE_GOALS = [
  'Watch the Godot changelog and tell me when a new version ships',
  'Check https://go.dev/blog/ for new Go releases and summarize changes',
  'Watch the Breeze project notes for new follow-ups',
  'Track new posts on simonwillison.net and send me the ones about local models',
];
