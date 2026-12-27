import { useCallback, useEffect, useState } from 'react';
import type { BriefItem, BriefingReport, Note, Task } from '../lib/api';
import { AlertCircle, ChevronDown, Clock, Plus, RefreshCw, Repeat, Square, Trash2, X } from 'lucide-react';
import { briefingSections, clockTime, daySummary, greeting, preview } from '../lib/today';
import { followStatus, ongoing } from '../lib/follow';
import { dayKey, useWorkspace } from '../lib/workspace';
import { dayLabel, errorMessage, noteTitle } from '../lib/format';
import { chatTitle } from '../lib/notes';
import { plain } from '../lib/start';
import { inputClass, primaryButton, secondaryButton } from './Cards';
import { Changes } from './Changes';
import { DateField } from './Fields';
import { Markdown } from './Markdown';
import { Menu } from './Menu';

const stamp = (v: string) => new Date(v).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });

function QuickTask({ onAdded }: { onAdded: () => void }) {
  const w = useWorkspace();
  const [value, setValue] = useState('');
  const [due, setDue] = useState(() => dayKey());
  const [busy, setBusy] = useState(false);

  const capture = async () => {
    if (busy || !value.trim()) return;
    setBusy(true);
    const today = dayKey();
    const n = w.daily?.title === today ? w.daily : undefined;
    const entry = '- [ ] ' + value.trim() + (due ? ' @' + due : '');
    const result = await w.save({
      ...n,
      title: today,
      project: 'Daily',
      access: n?.access || 'general',
      body: (n?.body ? n.body.trimEnd() + '\n' : '') + entry + '\n',
    });
    if (result) {
      setValue('');
      onAdded();
    }
    setBusy(false);
  };

  return (
    <form
      className="space-y-2"
      onSubmit={(e) => {
        e.preventDefault();
        void capture();
      }}
    >
      <div className="flex items-center gap-2">
        <input
          disabled={busy}
          aria-label="New task"
          className={inputClass + ' min-w-0 flex-1'}
          placeholder="Add a task for today…"
          value={value}
          onChange={(e) => setValue(e.target.value)}
        />
        <DateField aria-label="Due date" placeholder="" disabled={busy} className="shrink-0" value={due} onChange={setDue} />
        <button aria-label="Add task" disabled={!value.trim() || busy} className={primaryButton + ' min-h-9 shrink-0'}>
          <Plus size={15} />
          <span className="hidden sm:inline">Add</span>
        </button>
      </div>
      {w.daily && (
        <div className="flex items-center justify-end text-xs text-faint">
          <button type="button" className="link" onClick={() => w.openNote(w.daily!.id)}>
            Open today’s note
          </button>
        </div>
      )}
    </form>
  );
}

function CopyCard({ it, reload }: { it: BriefItem; reload: () => void }) {
  const w = useWorkspace();
  const [busy, setBusy] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const thread = it.chat ? w.state?.threads?.find((t) => t.id === it.chat) : undefined;

  const discard = async () => {
    if (!it.chat) return;
    if (!confirming) return setConfirming(true);
    setBusy(true);
    try {
      await w.client.endCopy(it.chat, 'discard');
      w.notify('Copy discarded');
      w.refresh();
      reload();
    } catch (err) {
      w.notify(errorMessage(err, 'Could not discard copy'));
    } finally {
      setBusy(false);
      setConfirming(false);
    }
  };

  return (
    <article className="space-y-3 rounded-2xl border border-line bg-surface p-4">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <h3 className="truncate text-sm font-medium text-strong">{it.title}</h3>
          {it.detail && <p className="mt-0.5 text-xs text-dim">{it.detail}</p>}
        </div>
        <span className="shrink-0 rounded-md bg-primary/15 px-2 py-0.5 text-[11px] font-medium text-accent">
          Review changes
        </span>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {it.chat && <Changes folder={thread?.folder || ''} session={it.chat} />}
        <button
          type="button"
          disabled={busy}
          className={secondaryButton + (confirming ? ' border-danger/40 text-danger' : '')}
          onClick={() => void discard()}
        >
          <Trash2 size={13} />
          {confirming ? 'Discard for good' : 'Discard'}
        </button>
        {confirming && (
          <button type="button" className="text-xs text-dim hover:text-ink" onClick={() => setConfirming(false)}>
            Cancel
          </button>
        )}
        {it.chat && (
          <button type="button" className="ml-auto text-xs link" onClick={() => w.openChat(it.chat!)}>
            Open chat
          </button>
        )}
      </div>
    </article>
  );
}

function TaskRowItem({
  it,
  day,
  reload,
}: {
  it: BriefItem;
  day: string;
  reload: () => void;
}) {
  const w = useWorkspace();
  const [busy, setBusy] = useState(false);
  const act = async (action: string) => {
    setBusy(true);
    try {
      if (action === 'done') {
        await w.client.toggleTask({ id: it.note!, revision: it.revision! }, it.line, true);
        await w.reload();
      } else {
        await w.client.reviewItem(it.id, action);
        w.refresh();
      }
    } catch (err) {
      w.notify(errorMessage(err, 'Could not update task'));
    } finally {
      setBusy(false);
      reload();
    }
  };
  const overdue = !!it.due && it.due < day;
  return (
    <div className="flex items-start gap-3 px-4 py-3 hover:bg-hover/40">
      <input
        className="mt-0.5"
        type="checkbox"
        disabled={busy}
        aria-label={'Complete ' + it.title}
        checked={false}
        onChange={() => void act('done')}
      />
      <button
        type="button"
        className="min-w-0 flex-1 text-left"
        onClick={() => it.note && w.openNote(it.note)}
      >
        <span className="block text-sm text-ink break-words">{plain(it.title)}</span>
        <span className="mt-0.5 flex flex-wrap items-center gap-x-2 text-xs text-faint">
          {it.detail && <span className="truncate">{it.detail}</span>}
          {it.due && (
            <span className={overdue ? 'text-accent' : 'text-faint'}>
              {overdue ? 'Overdue · ' + dayLabel(it.due) : 'Today'}
            </span>
          )}
          {it.until && <span>Snoozed until {stamp(it.until)}</span>}
        </span>
      </button>
      {it.review ? (
        <button type="button" className={secondaryButton + ' shrink-0'} disabled={busy} onClick={() => void act('restore')}>
          Restore
        </button>
      ) : (
        <Menu
          label={'Snooze ' + it.title}
          className="grid size-7 shrink-0 place-items-center rounded-lg text-faint hover:bg-hover hover:text-ink"
          items={[
            { label: 'Snooze 1 hour', icon: Clock, onSelect: () => void act('hour') },
            { label: 'Snooze until tomorrow', icon: Clock, onSelect: () => void act('tomorrow') },
          ]}
        >
          <Clock size={14} />
        </Menu>
      )}
    </div>
  );
}

function UpdateRow({ it, reload }: { it: BriefItem; reload: () => void }) {
  const w = useWorkspace();
  const [busy, setBusy] = useState(false);
  const [expanded, setExpanded] = useState(false);
  const failure = it.kind === 'failure';
  const warning = it.kind === 'warning';

  const act = async (action: string) => {
    setBusy(true);
    try {
      await w.client.reviewItem(it.id, action);
      if (action === 'review') w.notify('Dismissed');
      w.refresh();
    } catch (err) {
      w.notify(errorMessage(err, 'Could not update briefing'));
    } finally {
      setBusy(false);
      reload();
    }
  };

  const stopCheck = async () => {
    if (!it.chat) return;
    setBusy(true);
    try {
      await w.client.follow(it.chat, 'stop');
      w.notify('Check stopped');
      w.refresh();
    } catch (err) {
      w.notify(errorMessage(err, 'Could not stop check'));
    } finally {
      setBusy(false);
      reload();
    }
  };

  return (
    <article className="px-4 py-3">
      <div className="flex items-start gap-2.5">
        {failure || warning ? (
          <AlertCircle size={15} className="mt-0.5 shrink-0 text-accent" />
        ) : (
          <span className="mt-2 size-1.5 shrink-0 rounded-full bg-news" />
        )}
        <div className="min-w-0 flex-1">
          <button
            type="button"
            className="block w-full text-left"
            aria-expanded={expanded}
            onClick={() => setExpanded((v) => !v)}
          >
            <span className="flex items-baseline justify-between gap-2">
              <span className="min-w-0 truncate text-sm font-medium text-ink">{it.title}</span>
              <span className="shrink-0 text-[11px] text-faint">{clockTime(it.at)}</span>
            </span>
            {!expanded && it.detail && (
              <span className="mt-0.5 line-clamp-2 block text-xs leading-relaxed text-dim">{preview(it.detail)}</span>
            )}
            {it.until && <span className="mt-0.5 block text-xs text-faint">Snoozed until {stamp(it.until)}</span>}
          </button>
          {expanded && (
            <div className="mt-2.5 space-y-2.5 text-sm text-soft">
              {it.detail && <Markdown content={it.detail} />}
              <div className="flex flex-wrap items-center gap-3 pt-1 text-xs">
                {it.chat && (
                  <button type="button" className="link" onClick={() => w.openChat(it.chat!)}>
                    Open chat
                  </button>
                )}
                {failure && it.chat && (
                  <button type="button" disabled={busy} className={secondaryButton} onClick={() => void stopCheck()}>
                    <Square size={12} /> Stop check
                  </button>
                )}
              </div>
            </div>
          )}
        </div>
        {!warning && (
          <div className="flex shrink-0 items-center gap-0.5">
            {it.review ? (
              <button type="button" className={secondaryButton} disabled={busy} onClick={() => void act('restore')}>
                Restore
              </button>
            ) : (
              <>
                <Menu
                  label={'Snooze ' + it.title}
                  className="grid size-7 place-items-center rounded-lg text-faint hover:bg-hover hover:text-ink"
                  items={[
                    { label: 'Snooze 1 hour', icon: Clock, onSelect: () => void act('hour') },
                    { label: 'Snooze until tomorrow', icon: Clock, onSelect: () => void act('tomorrow') },
                  ]}
                >
                  <Clock size={14} />
                </Menu>
                <button
                  type="button"
                  disabled={busy}
                  aria-label={'Dismiss ' + it.title}
                  title="Dismiss"
                  className="grid size-7 place-items-center rounded-lg text-faint hover:bg-hover hover:text-ink disabled:opacity-40"
                  onClick={() => void act('review')}
                >
                  <X size={14} />
                </button>
              </>
            )}
          </div>
        )}
      </div>
    </article>
  );
}

function NoteTaskRow({ note, task, today }: { note: Note; task: Task; today: string }) {
  const w = useWorkspace();
  const [busy, setBusy] = useState(false);
  const toggle = async () => {
    setBusy(true);
    try {
      await w.toggle(note, task);
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="flex items-start gap-3 px-4 py-2.5 hover:bg-hover/40">
      <input
        className="mt-0.5"
        type="checkbox"
        disabled={busy}
        checked={task.done}
        aria-label={'Complete ' + plain(task.text)}
        onChange={() => void toggle()}
      />
      <button type="button" className="min-w-0 flex-1 text-left" onClick={() => w.openNote(note.id)}>
        <span className="block text-sm text-ink break-words">{plain(task.text)}</span>
        <span className="mt-0.5 flex flex-wrap items-center gap-x-2 text-xs text-faint">
          <span className="truncate">{noteTitle(note)}</span>
          {task.due && (
            <span className={task.due < today ? 'text-accent' : 'text-dim'}>{dayLabel(task.due)}</span>
          )}
        </span>
      </button>
    </div>
  );
}

function Heading({ children, action }: { children: React.ReactNode; action?: React.ReactNode }) {
  return (
    <div className="mb-2 flex items-center justify-between gap-2">
      <h2 className="text-xs font-semibold tracking-wider text-faint uppercase">{children}</h2>
      {action}
    </div>
  );
}

function DailySummary({ report, fallback, reload }: {
  report: BriefingReport; fallback: string; reload: () => void;
}) {
  const { client, state } = useWorkspace();
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  const summary = state?.settings.ai_briefing ? report.summary : undefined;
  const status = summary?.status;
  const generate = useCallback(async (refresh: boolean) => {
    setBusy(true);
    setFailed(false);
    try {
      await client.generateSummary(refresh);
      reload();
    } catch {
      setFailed(true);
    } finally {
      setBusy(false);
    }
  }, [client, reload]);

  useEffect(() => {
    if (status === 'pending') {
      const timer = setTimeout(() => void generate(false), 1200);
      return () => clearTimeout(timer);
    }
    if (status === 'generating') {
      const timer = setTimeout(reload, 2000);
      return () => clearTimeout(timer);
    }
  }, [status, generate, reload, report.as_of]);

  const writing = busy || status === 'generating' || (status === 'pending' && !failed);
  const enabled = status && status !== 'off' && status !== 'empty';
  const unavailable = status === 'unavailable';
  return (
    <div className="mt-2 space-y-1.5" aria-live="polite">
      <p className="text-sm leading-relaxed text-dim">
        {summary?.text || fallback}
      </p>
      {enabled && (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-faint">
          <span title="Based on shared tasks and chats with news">
            {unavailable ? 'Local summary · Check briefing provider in Settings'
              : writing ? 'Writing your briefing…'
              : failed || status === 'error' ? 'Couldn’t update the AI briefing'
              : summary?.generated_at && 'AI briefing · ' + clockTime(summary.generated_at)}
          </span>
          {!unavailable && (
            <button
              type="button"
              disabled={writing}
              className="inline-flex items-center gap-1 py-0.5 text-dim hover:text-ink disabled:text-faint"
              onClick={() => void generate(true)}
              aria-label="Refresh AI briefing"
            >
              <RefreshCw className={'size-3 ' + (writing ? 'motion-safe:animate-spin' : '')} />
              Refresh
            </button>
          )}
        </div>
      )}
    </div>
  );
}

/** What Breeze found for today, kept up to date. */
export function useBriefing() {
  const { client, state, notes } = useWorkspace();
  const [report, setReport] = useState<BriefingReport>();
  const [problem, setProblem] = useState('');
  const [tick, setTick] = useState(0);
  const reload = useCallback(() => setTick((t) => t + 1), []);
  const revision = notes.map((n) => n.revision).join();
  useEffect(() => {
    let live = true;
    const timer = setTimeout(reload, 30000);
    window.addEventListener('focus', reload);
    client
      .briefing()
      .then((r) => {
        if (live) {
          setReport(r);
          setProblem('');
        }
      })
      .catch((e) => {
        if (live) setProblem(errorMessage(e, 'Briefing unavailable'));
      });
    return () => {
      live = false;
      clearTimeout(timer);
      window.removeEventListener('focus', reload);
    };
  }, [client, state, tick, revision, reload]);
  return { report, problem, reload };
}

export function Briefing({
  decisions,
  offline,
  onOpenOngoing,
  children,
}: {
  decisions?: number;
  offline?: boolean;
  onOpenOngoing?: () => void;
  children?: React.ReactNode;
} = {}) {
  const w = useWorkspace();
  const { report, problem, reload } = useBriefing();
  const groups = briefingSections(report?.items ?? []);
  const { needs, agenda, news, health, hidden } = groups;
  const snoozed = hidden.filter((it) => it.review === 'snoozed');
  const inline = decisions === undefined;
  const now = report ? new Date(report.as_of) : new Date();
  const today = report?.day || dayKey(now);

  // Upcoming and unscheduled tasks from notes give Today real daily-planner utility.
  const weekDate = new Date(now);
  weekDate.setDate(weekDate.getDate() + 7);
  const weekAhead = dayKey(weekDate);
  const openTasks = w.notes.flatMap((note) =>
    note.tasks.filter((task) => !task.done).map((task) => ({ note, task })),
  );
  const upcoming = openTasks
    .filter(({ task }) => !!task.due && task.due > today && task.due <= weekAhead)
    .sort((a, b) => (a.task.due ?? '').localeCompare(b.task.due ?? ''));
  const later = openTasks
    .filter(({ task }) => !task.due || task.due > weekAhead)
    .sort((a, b) => (a.task.due ?? '9999').localeCompare(b.task.due ?? '9999'));
  const scheduledChecks = ongoing(w.state?.threads ?? []).filter((t) => !t.follow?.paused);
  const updates = [...news, ...health];

  const renderItem = (it: BriefItem) => {
    if (it.kind === 'copy') return <CopyCard key={it.id} it={it} reload={reload} />;
    if (it.kind === 'task') return <TaskRowItem key={it.id} it={it} day={today} reload={reload} />;
    return <UpdateRow key={it.id} it={it} reload={reload} />;
  };

  return (
    <div className={inline ? 'space-y-4' : 'space-y-7'}>
      {!inline && (
        <header className="border-b border-line pb-5">
          <p className="text-xs font-medium tracking-widest text-faint uppercase">
            {now.toLocaleDateString(undefined, { weekday: 'long', month: 'long', day: 'numeric' })}
          </p>
          <h1 className="studio-title mt-1.5">{greeting(now)}</h1>
          {!problem && !offline && report && (
            <DailySummary
              report={report}
              fallback={daySummary(groups, decisions, report.day)}
              reload={reload}
            />
          )}
        </header>
      )}

      {problem || offline ? (
        <p role="alert" className="text-sm text-accent">
          {offline ? 'Offline.' : problem} {report && 'Showing last snapshot from ' + stamp(report.as_of)}
        </p>
      ) : !report && <p className="text-sm text-dim">Checking local records…</p>}

      {!!(decisions || needs.length) && (
        <section aria-label="Needs your attention">
          <Heading>Needs you</Heading>
          <div className="space-y-2.5">
            {children}
            {needs.map(renderItem)}
          </div>
        </section>
      )}

      {(!inline || agenda.length > 0) && (
        <section aria-label="Tasks">
          <Heading>Tasks</Heading>
          <div className="space-y-3">
            {!inline && <QuickTask onAdded={reload} />}
            {agenda.length > 0 ? (
              <div className="divide-y divide-line overflow-hidden rounded-2xl border border-line bg-surface">
                {agenda.map((it) => (
                  <TaskRowItem key={it.id} it={it} day={today} reload={reload} />
                ))}
              </div>
            ) : (
              !inline && <p className="text-sm text-faint">No tasks due today.</p>
            )}
            {!inline && upcoming.length > 0 && (
              <div className="pt-1">
                <p className="mb-1.5 text-xs font-medium text-dim">Coming up this week</p>
                <div className="divide-y divide-line overflow-hidden rounded-2xl border border-line bg-surface">
                  {upcoming.map(({ note, task }) => (
                    <NoteTaskRow key={`${note.id}:${task.line}`} note={note} task={task} today={today} />
                  ))}
                </div>
              </div>
            )}
            {!inline && later.length > 0 && (
              <details className="group/later">
                <summary className="flex cursor-pointer list-none items-center gap-1.5 py-1 text-xs text-dim hover:text-ink">
                  <ChevronDown className="size-3.5 -rotate-90 transition-transform group-open/later:rotate-0" />
                  Other tasks · {later.length}
                </summary>
                <div className="mt-2 divide-y divide-line overflow-hidden rounded-2xl border border-line bg-surface">
                  {later.slice(0, 30).map(({ note, task }) => (
                    <NoteTaskRow key={`${note.id}:${task.line}`} note={note} task={task} today={today} />
                  ))}
                </div>
              </details>
            )}
          </div>
        </section>
      )}

      {!inline && scheduledChecks.length > 0 && (
        <section aria-label="Scheduled checks">
          <Heading
            action={
              onOpenOngoing && (
                <button type="button" className="text-xs link" onClick={onOpenOngoing}>
                  Manage
                </button>
              )
            }
          >
            Scheduled
          </Heading>
          <div className="divide-y divide-line overflow-hidden rounded-2xl border border-line bg-surface">
            {scheduledChecks.map((t) => (
              <button
                type="button"
                key={t.id}
                className="flex w-full items-center gap-3 px-4 py-3 text-left transition-colors hover:bg-hover"
                onClick={() => w.openChat(t.id)}
              >
                <Repeat size={14} className="shrink-0 text-dim" />
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-sm font-medium text-ink">{chatTitle(t)}</span>
                  <span className="mt-0.5 block truncate text-xs text-dim">{t.follow!.what}</span>
                </span>
                <span className={'shrink-0 text-xs ' + (t.asking || t.follow!.failing ? 'text-accent' : 'text-faint')}>
                  {followStatus(t.follow!, t.asking)}
                </span>
              </button>
            ))}
          </div>
        </section>
      )}

      {updates.length > 0 && (
        <section aria-label="Updates">
          <Heading>Updates</Heading>
          <div className="divide-y divide-line overflow-hidden rounded-2xl border border-line bg-surface">
            {updates.map((it) => (
              <UpdateRow key={it.id} it={it} reload={reload} />
            ))}
          </div>
        </section>
      )}

      {inline && report && !problem && !needs.length && !agenda.length && !updates.length && (
        <p className="text-sm text-dim">Nothing else needs attention today.</p>
      )}

      {snoozed.length > 0 && (
        <details className="group/more">
          <summary className="flex cursor-pointer list-none items-center gap-1.5 py-1 text-xs text-dim hover:text-ink">
            <ChevronDown className="size-3.5 -rotate-90 transition-transform group-open/more:rotate-0" />
            Snoozed · {snoozed.length}
          </summary>
          <div className="mt-2 divide-y divide-line overflow-hidden rounded-2xl border border-line bg-surface">
            {snoozed.map(renderItem)}
          </div>
        </details>
      )}

      {report && !inline && !offline && !problem && (
        <p className="text-xs text-faint">Updated {clockTime(report.as_of)}</p>
      )}
    </div>
  );
}
