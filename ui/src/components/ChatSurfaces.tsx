import { inChat } from '../lib/notes';
import { useState } from 'react';
import { ChevronDown, ChevronRight, ExternalLink, Loader2, Play } from 'lucide-react';
import type { ArtifactMeta, Goal, Note, Task } from '../lib/api';
import type { TurnSurfaces } from '../lib/chat';
import { errorMessage, relativeTime } from '../lib/format';
import { dayKey, useWorkspace } from '../lib/workspace';
import { ArtifactFrame } from './ArtifactFrame';
import { Briefing } from './Briefing';
import { cardClass, secondaryButton } from './Cards';
import { GoalStatusBadge } from './GoalBits';
import { NeedsUserCard, Proposal } from './Proposal';

function InlineChecklistCard({ note }: { note: Note }) {
  const w = useWorkspace();
  const [busyLine, setBusyLine] = useState<number | null>(null);
  if (!inChat(note) || !note.tasks.length) return null;
  const today = dayKey();
  const doneCount = note.tasks.filter((t) => t.done).length;
  const toggle = async (t: Task) => {
    if (busyLine !== null) return;
    setBusyLine(t.line);
    try {
      await w.toggle(note, t);
    } finally {
      setBusyLine(null);
    }
  };
  return (
    <section className={`${cardClass} space-y-2.5`} aria-label={`Checklist: ${note.title}`}>
      <div className="flex items-center justify-between gap-2">
        <div className="min-w-0">
          <h3 className="truncate text-sm font-semibold text-zinc-100">{note.title}</h3>
          <p className="text-xs text-zinc-500">
            {doneCount} of {note.tasks.length} done{note.project ? ` · ${note.project}` : ''}
          </p>
        </div>
        <button type="button" onClick={() => w.openNote(note.id)} className="shrink-0 text-xs text-amber-300 hover:text-amber-200">
          Open note →
        </button>
      </div>
      <ul className="divide-y divide-white/5">
        {note.tasks.map((t) => {
          const overdue = !t.done && !!t.due && t.due < today;
          const dueToday = !t.done && t.due === today;
          return (
            <li key={`${note.revision}:${t.line}`} className="flex items-start gap-2.5 py-1.5">
              <input
                type="checkbox"
                checked={t.done}
                disabled={busyLine !== null}
                aria-label={`${t.done ? 'Reopen' : 'Complete'} ${t.text}`}
                onChange={() => void toggle(t)}
                className="mt-0.5 size-4 shrink-0 cursor-pointer accent-amber-400"
              />
              <span className={'min-w-0 flex-1 text-sm break-words ' + (t.done ? 'text-zinc-500 line-through' : 'text-zinc-100')}>
                {t.text}
              </span>
              {t.due && (
                <span
                  className={
                    'shrink-0 rounded-md px-1.5 py-0.5 text-[11px] ' +
                    (overdue
                      ? 'bg-rose-500/15 text-rose-300'
                      : dueToday
                        ? 'bg-amber-500/15 text-amber-200'
                        : 'bg-zinc-800/80 text-zinc-400')
                  }
                >
                  {overdue ? 'Overdue · ' + t.due : dueToday ? 'Today' : t.due}
                </span>
              )}
            </li>
          );
        })}
      </ul>
    </section>
  );
}

function InlineGoalCard({ goal, onAnswer }: { goal: Goal; onAnswer: (id: string, answer: string) => Promise<boolean> }) {
  const w = useWorkspace();
  const [runningNow, setRunningNow] = useState(false);
  if (goal.status === 'waiting_approval' && goal.action) {
    return <Proposal goal={goal} />;
  }
  if (goal.status === 'needs_user') {
    return <NeedsUserCard goal={goal} onAnswer={onAnswer} onOpen={() => w.openGoal(goal.id)} />;
  }
  const canRun = !goal.running && goal.status !== 'done' && goal.status !== 'working';
  const checkNow = async () => {
    if (runningNow || !canRun) return;
    setRunningNow(true);
    try {
      await w.client.runGoal(goal.id);
      w.notify(`Checking ${goal.title}`);
      w.refresh();
    } catch (err) {
      w.notify(errorMessage(err, 'Could not run goal'));
    } finally {
      setRunningNow(false);
    }
  };
  const summary = goal.last_run?.summary || goal.last_run?.error || goal.objective;
  return (
    <section className={`${cardClass} space-y-2`} aria-label={`Goal: ${goal.title}`}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2">
          <button
            type="button"
            onClick={() => w.openGoal(goal.id)}
            className="truncate text-left text-sm font-semibold text-zinc-100 hover:text-amber-200"
          >
            {goal.title}
          </button>
          <GoalStatusBadge goal={goal} />
        </div>
        <div className="flex items-center gap-2">
          {canRun && (
            <button type="button" disabled={runningNow} onClick={() => void checkNow()} className={secondaryButton}>
              {runningNow ? <Loader2 className="h-3 w-3 animate-spin" /> : <Play className="h-3 w-3" />}
              Check now
            </button>
          )}
          <button type="button" onClick={() => w.openGoal(goal.id)} className="text-xs text-amber-300 hover:text-amber-200">
            Open goal →
          </button>
        </div>
      </div>
      {summary && <p className="text-xs leading-relaxed text-zinc-300">{summary}</p>}
      <p className="text-[11px] text-zinc-500">
        {[
          goal.daily_at ? `Daily at ${goal.daily_at}` : goal.status === 'active' && goal.next_run_at ? `Next ${relativeTime(goal.next_run_at)}` : '',
          goal.last_run?.finished_at ? `Last checked ${relativeTime(goal.last_run.finished_at)}` : '',
          goal.last_gap ? 'Coverage gap recorded' : '',
        ]
          .filter(Boolean)
          .join(' · ')}
      </p>
    </section>
  );
}

function InlineTodayCard({
  onAnswer,
  onOpenToday,
}: {
  onAnswer: (id: string, answer: string) => Promise<boolean>;
  onOpenToday: () => void;
}) {
  const w = useWorkspace();
  const [open, setOpen] = useState(true);
  const goals = w.state?.goals ?? [];
  const proposals = goals.filter((g) => g.status === 'waiting_approval');
  const needsUser = goals.filter((g) => g.status === 'needs_user');
  return (
    <section className="space-y-3 rounded-2xl border border-zinc-800/80 bg-[#12141a] p-4" aria-label="Today briefing">
      <div className="flex items-center justify-between gap-2">
        <button
          type="button"
          onClick={() => setOpen((v) => !v)}
          className="inline-flex items-center gap-1.5 text-sm font-semibold text-zinc-100 hover:text-amber-200"
        >
          {open ? <ChevronDown className="h-4 w-4 text-zinc-400" /> : <ChevronRight className="h-4 w-4 text-zinc-400" />}
          Today
        </button>
        <button type="button" onClick={onOpenToday} className="text-xs text-amber-300 hover:text-amber-200">
          Open Today →
        </button>
      </div>
      {open && (
        <div className="space-y-3">
          {proposals.map((g) => (
            <Proposal key={g.action?.id} goal={g} />
          ))}
          {needsUser.map((g) => (
            <NeedsUserCard key={g.id} goal={g} onAnswer={onAnswer} onOpen={() => w.openGoal(g.id)} />
          ))}
          <Briefing />
        </div>
      )}
    </section>
  );
}

function InlineDashboardCard({ artifact, rev }: { artifact: ArtifactMeta; rev: number }) {
  const w = useWorkspace();
  const [expanded, setExpanded] = useState(true);
  return (
    <section className="overflow-hidden rounded-2xl border border-zinc-800/80 bg-[#14161b]" aria-label={`Dashboard: ${artifact.title}`}>
      <div className="flex items-center justify-between gap-2 border-b border-zinc-800/80 px-4 py-2.5">
        <button
          type="button"
          onClick={() => setExpanded((v) => !v)}
          className="inline-flex min-w-0 items-center gap-1.5 text-sm font-semibold text-zinc-100 hover:text-amber-200"
        >
          {expanded ? <ChevronDown className="h-4 w-4 shrink-0 text-zinc-400" /> : <ChevronRight className="h-4 w-4 shrink-0 text-zinc-400" />}
          <span className="truncate">{artifact.title}</span>
        </button>
        <button
          type="button"
          onClick={() => w.openArtifact(artifact.slug)}
          className="inline-flex shrink-0 items-center gap-1 text-xs text-amber-300 hover:text-amber-200"
        >
          Open full screen
          <ExternalLink className="h-3 w-3" />
        </button>
      </div>
      {expanded && (
        <div className="flex h-[380px] flex-col">
          <ArtifactFrame client={w.client} slug={artifact.slug} title={artifact.title} rev={rev} />
        </div>
      )}
    </section>
  );
}

export function ChatSurfaces({
  surfaces,
  artifactRev,
  onAnswerGoal,
  onOpenToday,
}: {
  surfaces: TurnSurfaces;
  artifactRev: number;
  onAnswerGoal: (id: string, answer: string) => Promise<boolean>;
  onOpenToday: () => void;
}) {
  const w = useWorkspace();
  const notes = surfaces.notes
    .map((id) => w.notes.find((n) => n.id === id && inChat(n) && n.tasks.length > 0))
    .filter((n): n is Note => Boolean(n));
  const goals = surfaces.goals
    .map((id) => w.state?.goals.find((g) => g.id === id))
    .filter((g): g is Goal => Boolean(g));
  const dashboards = surfaces.dashboards
    .map((slug) => w.state?.artifacts.find((a) => a.slug === slug))
    .filter((a): a is ArtifactMeta => Boolean(a));

  if (!surfaces.briefing && !notes.length && !goals.length && !dashboards.length) return null;
  return (
    <div className="space-y-3 pl-9">
      {surfaces.briefing && <InlineTodayCard onAnswer={onAnswerGoal} onOpenToday={onOpenToday} />}
      {notes.map((n) => (
        <InlineChecklistCard key={n.id} note={n} />
      ))}
      {goals.map((g) => (
        <InlineGoalCard key={g.id} goal={g} onAnswer={onAnswerGoal} />
      ))}
      {dashboards.map((a) => (
        <InlineDashboardCard key={a.slug} artifact={a} rev={artifactRev} />
      ))}
    </div>
  );
}
