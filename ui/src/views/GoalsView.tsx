import { useEffect, useState } from 'react';
import { Check, Loader2, Pause, Pencil, Play, Plus, RotateCcw, Send, Sparkles, Target, Trash2 } from 'lucide-react';
import type { BreezeClient, Goal, GoalCreate, GoalDetail, GoalPatch, JobItem, WorkerInfo } from '../lib/api';
import { errorMessage, formatInterval, relativeTime } from '../lib/format';
import { JobCard, SectionTitle, cardClass, inputClass, primaryButton, secondaryButton } from '../components/Cards';
import { GoalStatusBadge, OutcomeLabel } from '../components/GoalBits';
import { Markdown } from '../components/Markdown';

const INTERVALS = ['30m', '1h', '3h', '6h', '12h', '1d', '1w'];
const TOOLS: { id: string; label: string; hint: string }[] = [
  { id: 'web', label: 'Web', hint: 'search and fetch public pages' },
  { id: 'memory', label: 'Memory', hint: 'read your profile, loops and today notes' },
];

function ToolPicker({ value, onChange }: { value: string[]; onChange: (v: string[]) => void }) {
  return (
    <div className="flex flex-wrap gap-2">
      {TOOLS.map((t) => {
        const on = value.includes(t.id);
        return (
          <button
            key={t.id}
            type="button"
            title={t.hint}
            onClick={() => onChange(on ? value.filter((x) => x !== t.id) : [...value, t.id])}
            className={`rounded-lg border px-2.5 py-1 text-xs transition ${
              on ? 'border-amber-500/50 bg-amber-500/15 text-amber-200' : 'border-zinc-800 bg-zinc-900 text-zinc-400'
            }`}
          >
            {on ? '✓ ' : ''}
            {t.label}
          </button>
        );
      })}
    </div>
  );
}

function IntervalPicker({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  return (
    <select
      value={value}
      onChange={(e) => onChange(e.target.value)}
      className="rounded-xl border border-zinc-800 bg-[#0d0e11] px-3 py-2 text-sm text-zinc-100 focus:border-amber-500/50 focus:outline-none"
    >
      {INTERVALS.map((i) => (
        <option key={i} value={i}>
          every {i}
        </option>
      ))}
    </select>
  );
}

function CreateGoalForm({ onCreate, onCancel }: { onCreate: (g: GoalCreate) => Promise<boolean>; onCancel: () => void }) {
  const [objective, setObjective] = useState('');
  const [title, setTitle] = useState('');
  const [doneWhen, setDoneWhen] = useState('');
  const [every, setEvery] = useState('6h');
  const [tools, setTools] = useState<string[]>(['web']);
  const [busy, setBusy] = useState(false);
  const submit = async () => {
    setBusy(true);
    const ok = await onCreate({ objective, title, done_when: doneWhen, check_every: every, tools });
    setBusy(false);
    if (ok) onCancel();
  };
  return (
    <div className={`${cardClass} space-y-3 p-5`}>
      <div className="text-sm font-semibold text-zinc-100">New goal</div>
      <textarea
        autoFocus
        rows={3}
        value={objective}
        onChange={(e) => setObjective(e.target.value)}
        placeholder="What should Breeze keep working on? e.g. Watch the Tauri changelog and tell me when v3 ships."
        className={inputClass}
      />
      <div className="grid gap-3 sm:grid-cols-2">
        <input value={title} onChange={(e) => setTitle(e.target.value)} placeholder="Short title (optional)" className={inputClass} />
        <input
          value={doneWhen}
          onChange={(e) => setDoneWhen(e.target.value)}
          placeholder="Done when… (optional)"
          className={inputClass}
        />
      </div>
      <div className="flex flex-wrap items-center gap-3">
        <span className="text-xs text-zinc-400">Check at most</span>
        <IntervalPicker value={every} onChange={setEvery} />
        <span className="text-xs text-zinc-400">Can use</span>
        <ToolPicker value={tools} onChange={setTools} />
      </div>
      <div className="flex justify-end gap-2">
        <button type="button" onClick={onCancel} className={secondaryButton}>
          Cancel
        </button>
        <button type="button" disabled={!objective.trim() || busy} onClick={submit} className={primaryButton}>
          {busy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Target className="h-3.5 w-3.5" />}
          Start goal
        </button>
      </div>
    </div>
  );
}

function GoalEditor({ goal, onSave, onCancel }: { goal: Goal; onSave: (p: GoalPatch) => Promise<boolean>; onCancel: () => void }) {
  const [title, setTitle] = useState(goal.title);
  const [objective, setObjective] = useState(goal.objective);
  const [doneWhen, setDoneWhen] = useState(goal.done_when ?? '');
  const [minI, setMinI] = useState(formatInterval(goal.min_interval));
  const [maxI, setMaxI] = useState(formatInterval(goal.max_interval));
  const [tools, setTools] = useState<string[]>(goal.tools ?? []);
  return (
    <div className="space-y-3">
      <input value={title} onChange={(e) => setTitle(e.target.value)} className={inputClass} />
      <textarea rows={3} value={objective} onChange={(e) => setObjective(e.target.value)} className={inputClass} />
      <input value={doneWhen} onChange={(e) => setDoneWhen(e.target.value)} placeholder="Done when…" className={inputClass} />
      <div className="flex flex-wrap items-center gap-2 text-xs text-zinc-400">
        <span>Check between</span>
        <input value={minI} onChange={(e) => setMinI(e.target.value)} className="w-20 rounded-lg border border-zinc-800 bg-[#0d0e11] px-2 py-1 text-zinc-100" />
        <span>and</span>
        <input value={maxI} onChange={(e) => setMaxI(e.target.value)} className="w-20 rounded-lg border border-zinc-800 bg-[#0d0e11] px-2 py-1 text-zinc-100" />
        <ToolPicker value={tools} onChange={setTools} />
      </div>
      <div className="flex justify-end gap-2">
        <button type="button" onClick={onCancel} className={secondaryButton}>
          Cancel
        </button>
        <button
          type="button"
          disabled={!objective.trim()}
          onClick={async () => {
            if (await onSave({ title, objective, done_when: doneWhen, min_interval: minI, max_interval: maxI, tools })) onCancel();
          }}
          className={primaryButton}
        >
          Save
        </button>
      </div>
    </div>
  );
}

function GoalDetailPane({
  client,
  goalId,
  version,
  notify,
  onDeleted,
}: {
  client: BreezeClient;
  goalId: string;
  version: number;
  notify: (msg: string) => void;
  onDeleted: () => void;
}) {
  const [detail, setDetail] = useState<GoalDetail | null>(null);
  const [editing, setEditing] = useState(false);
  const [notesDraft, setNotesDraft] = useState<string | null>(null);
  const [answer, setAnswer] = useState('');
  const [loadError, setLoadError] = useState('');

  useEffect(() => {
    let cancelled = false;
    client
      .getGoal(goalId)
      .then((d) => {
        if (cancelled) return;
        setDetail(d);
        setLoadError('');
      })
      .catch((err) => !cancelled && setLoadError(errorMessage(err, 'Could not load goal')));
    return () => {
      cancelled = true;
    };
  }, [client, goalId, version]);

  useEffect(() => {
    setEditing(false);
    setNotesDraft(null);
    setAnswer('');
  }, [goalId]);

  if (loadError) return <div className="p-6 text-sm text-rose-300">{loadError}</div>;
  if (!detail) {
    return (
      <div className="flex justify-center p-10 text-zinc-500">
        <Loader2 className="h-5 w-5 animate-spin" />
      </div>
    );
  }
  const g = detail.goal;

  const act = async (fn: () => Promise<unknown>, msg: string) => {
    try {
      await fn();
      notify(msg);
      const d = await client.getGoal(goalId);
      setDetail(d);
      return true;
    } catch (err) {
      notify(errorMessage(err, 'Something went wrong'));
      return false;
    }
  };

  return (
    <div className="space-y-5">
      <div className={`${cardClass} space-y-3 p-5`}>
        {editing ? (
          <GoalEditor goal={g} onSave={(p) => act(() => client.updateGoal(g.id, p), 'Goal updated')} onCancel={() => setEditing(false)} />
        ) : (
          <>
            <div className="flex flex-wrap items-start justify-between gap-3">
              <div className="min-w-0">
                <div className="flex items-center gap-2">
                  <h2 className="text-lg font-semibold text-zinc-50">{g.title}</h2>
                  <GoalStatusBadge goal={g} />
                </div>
                <p className="mt-1 text-sm text-zinc-300">{g.objective}</p>
                {g.done_when && <p className="mt-1 text-xs text-zinc-500">Done when: {g.done_when}</p>}
              </div>
              <button type="button" onClick={() => setEditing(true)} className="rounded-lg p-1.5 text-zinc-500 hover:bg-zinc-800 hover:text-zinc-200" aria-label="Edit goal">
                <Pencil className="h-3.5 w-3.5" />
              </button>
            </div>
            <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-zinc-500">
              <span>
                Checks every {formatInterval(g.min_interval)}–{formatInterval(g.max_interval)}
              </span>
              <span>Tools: {g.tools?.length ? g.tools.join(', ') : 'none'}</span>
              {g.status === 'active' && !g.running && <span>Next check {relativeTime(g.next_run_at) || 'soon'}</span>}
              <span>
                {g.runs_today}/{g.budget.max_runs_per_day} runs today
              </span>
              <span>Created by {g.created_by}</span>
            </div>
          </>
        )}

        {g.status === 'needs_user' && g.question && (
          <div className="rounded-xl border border-amber-500/35 bg-amber-500/[0.06] p-3">
            <p className="text-sm text-amber-100">{g.question}</p>
            <div className="mt-2 flex gap-2">
              <input
                value={answer}
                onChange={(e) => setAnswer(e.target.value)}
                onKeyDown={async (e) => {
                  if (e.key === 'Enter' && answer.trim() && (await act(() => client.answerGoal(g.id, answer.trim()), 'Answer sent'))) setAnswer('');
                }}
                placeholder="Your answer"
                className={inputClass}
              />
              <button
                type="button"
                disabled={!answer.trim()}
                onClick={async () => {
                  if (await act(() => client.answerGoal(g.id, answer.trim()), 'Answer sent')) setAnswer('');
                }}
                className={primaryButton}
              >
                <Send className="h-3.5 w-3.5" />
              </button>
            </div>
          </div>
        )}

        <div className="flex flex-wrap gap-2 border-t border-zinc-800/80 pt-3">
          {g.status !== 'done' && (
            <button type="button" disabled={g.running} onClick={() => act(() => client.runGoal(g.id), 'Checking now')} className={secondaryButton}>
              {g.running ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : g.status === 'failed' ? <RotateCcw className="h-3.5 w-3.5" /> : <Play className="h-3.5 w-3.5" />}
              {g.status === 'failed' ? 'Retry' : 'Check now'}
            </button>
          )}
          {g.status === 'active' && (
            <button type="button" onClick={() => act(() => client.updateGoal(g.id, { status: 'paused' }), 'Paused')} className={secondaryButton}>
              <Pause className="h-3.5 w-3.5" />
              Pause
            </button>
          )}
          {(g.status === 'paused' || g.status === 'done' || g.status === 'failed') && (
            <button type="button" onClick={() => act(() => client.updateGoal(g.id, { status: 'active' }), 'Resumed')} className={secondaryButton}>
              <Play className="h-3.5 w-3.5" />
              Resume
            </button>
          )}
          {g.status !== 'done' && (
            <button type="button" onClick={() => act(() => client.updateGoal(g.id, { status: 'done' }), 'Marked done')} className={secondaryButton}>
              <Check className="h-3.5 w-3.5" />
              Mark done
            </button>
          )}
          <button
            type="button"
            disabled={g.running}
            onClick={async () => {
              if (!window.confirm(`Delete "${g.title}" and its notes and history?`)) return;
              if (await act(() => client.deleteGoal(g.id), 'Goal deleted')) onDeleted();
            }}
            className={`${secondaryButton} ml-auto hover:text-rose-300`}
          >
            <Trash2 className="h-3.5 w-3.5" />
            Delete
          </button>
        </div>
      </div>

      <section className="space-y-2">
        <div className="flex items-center justify-between">
          <SectionTitle>Notes</SectionTitle>
          {notesDraft === null ? (
            <button type="button" onClick={() => setNotesDraft(detail.notes)} className="text-xs text-zinc-500 hover:text-zinc-200">
              Edit
            </button>
          ) : (
            <div className="flex gap-2">
              <button type="button" onClick={() => setNotesDraft(null)} className="text-xs text-zinc-500 hover:text-zinc-200">
                Cancel
              </button>
              <button
                type="button"
                onClick={async () => {
                  if (await act(() => client.updateGoal(g.id, { notes: notesDraft }), 'Notes saved')) setNotesDraft(null);
                }}
                className="text-xs font-medium text-amber-400 hover:text-amber-300"
              >
                Save
              </button>
            </div>
          )}
        </div>
        <div className={cardClass}>
          {notesDraft !== null ? (
            <textarea
              rows={10}
              value={notesDraft}
              onChange={(e) => setNotesDraft(e.target.value)}
              className={`${inputClass} font-mono text-xs`}
            />
          ) : detail.notes.trim() ? (
            <div className="max-h-80 overflow-y-auto">
              <Markdown content={detail.notes} />
            </div>
          ) : (
            <p className="text-xs text-zinc-500">No notes yet. Breeze writes down what it learns after each check.</p>
          )}
        </div>
      </section>

      <section className="space-y-2">
        <SectionTitle>History</SectionTitle>
        {detail.runs.length === 0 && <p className="text-xs text-zinc-500">No checks yet.</p>}
        <div className="space-y-2">
          {detail.runs.map((r) => (
            <div key={r.id} className={`${cardClass} py-3`}>
              <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-zinc-500">
                <OutcomeLabel outcome={r.outcome} />
                <span>{relativeTime(r.started_at)}</span>
                <span>{r.trigger}</span>
                {r.surfaced && <span className="text-amber-400/80">told you</span>}
                {r.model && <span className="font-mono">{r.model}</span>}
                {(r.input_tokens || r.output_tokens) && (
                  <span className="font-mono">
                    {r.input_tokens ?? 0}→{r.output_tokens ?? 0} tok
                  </span>
                )}
              </div>
              {r.summary && <p className="mt-1.5 text-sm text-zinc-200">{r.summary}</p>}
              {r.question && <p className="mt-1 text-sm text-amber-200">{r.question}</p>}
              {r.error && <p className="mt-1.5 text-xs text-rose-300">{r.error}</p>}
              {r.tool_calls && r.tool_calls.length > 0 && (
                <p className="mt-1 font-mono text-[11px] text-zinc-500">{r.tool_calls.join(' · ')}</p>
              )}
            </div>
          ))}
        </div>
      </section>
    </div>
  );
}

function WorkerDispatch({
  workers,
  jobs,
  workspaceRoot,
  onRun,
  onCancel,
}: {
  workers: WorkerInfo[];
  jobs: JobItem[];
  workspaceRoot: string;
  onRun: (worker: string, prompt: string, workDir: string) => Promise<boolean>;
  onCancel: (id: string) => void;
}) {
  const usable = workers.filter((w) => w.installed && w.enabled);
  const [worker, setWorker] = useState(usable[0]?.id ?? '');
  const [prompt, setPrompt] = useState('');
  const [workDir, setWorkDir] = useState('');
  useEffect(() => {
    if (!usable.some((w) => w.id === worker) && usable[0]) setWorker(usable[0].id);
  }, [usable, worker]);
  return (
    <div className="space-y-4">
      <div className={`${cardClass} p-5`}>
        <h2 className="text-base font-semibold text-zinc-100">Hand off to a coding CLI</h2>
        <p className="mt-0.5 text-xs text-zinc-400">
          Runs a one-off job with a CLI you already pay for. Folders must be inside{' '}
          <code className="font-mono text-zinc-300">{workspaceRoot || '(set a workspace in Settings)'}</code>.
        </p>
        {usable.length === 0 ? (
          <p className="mt-3 text-xs text-zinc-500">No CLI workers are installed and enabled. Turn one on in Settings.</p>
        ) : (
          <>
            <div className="mt-4 flex flex-wrap gap-2">
              {usable.map((w) => (
                <button
                  key={w.id}
                  type="button"
                  onClick={() => setWorker(w.id)}
                  className={`rounded-xl border px-3 py-1.5 text-xs font-medium transition ${
                    worker === w.id ? 'border-amber-500/60 bg-amber-500/15 text-amber-200' : 'border-zinc-800 bg-zinc-900/70 text-zinc-300'
                  }`}
                >
                  {w.name} <span className="font-mono text-[10px] text-zinc-500">{w.mode}</span>
                </button>
              ))}
            </div>
            <textarea rows={2} value={prompt} onChange={(e) => setPrompt(e.target.value)} placeholder="What should it do?" className={`${inputClass} mt-3`} />
            <div className="mt-3 flex gap-2">
              <input
                value={workDir}
                onChange={(e) => setWorkDir(e.target.value)}
                placeholder="Folder inside the workspace (optional)"
                className={`${inputClass} font-mono text-xs`}
              />
              <button
                type="button"
                disabled={!prompt.trim() || !worker}
                onClick={async () => {
                  if (await onRun(worker, prompt.trim(), workDir.trim())) setPrompt('');
                }}
                className={primaryButton}
              >
                <Sparkles className="h-3.5 w-3.5" />
                Start
              </button>
            </div>
          </>
        )}
      </div>
      <SectionTitle>Recent jobs ({jobs.length})</SectionTitle>
      {jobs.length === 0 && <p className="text-xs text-zinc-500">No jobs yet.</p>}
      {jobs.map((j) => (
        <JobCard key={j.id} job={j} onCancel={onCancel} />
      ))}
    </div>
  );
}

export function GoalsView({
  client,
  goals,
  workers,
  jobs,
  workspaceRoot,
  selectedId,
  onSelect,
  goalsVersion,
  notify,
  onCreate,
  onRunWorker,
  onCancelJob,
}: {
  client: BreezeClient;
  goals: Goal[];
  workers: WorkerInfo[];
  jobs: JobItem[];
  workspaceRoot: string;
  selectedId: string | null;
  onSelect: (id: string | null) => void;
  goalsVersion: number;
  notify: (msg: string) => void;
  onCreate: (g: GoalCreate) => Promise<string | null>;
  onRunWorker: (worker: string, prompt: string, workDir: string) => Promise<boolean>;
  onCancelJob: (id: string) => void;
}) {
  const [creating, setCreating] = useState(false);
  const [pane, setPane] = useState<'goals' | 'jobs'>('goals');
  const order: Record<string, number> = { needs_user: 0, active: 1, paused: 2, failed: 3, done: 4 };
  const sorted = [...goals].sort((a, b) => (order[a.status] ?? 9) - (order[b.status] ?? 9) || a.title.localeCompare(b.title));
  const selected = selectedId && goals.some((g) => g.id === selectedId) ? selectedId : null;

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex items-center gap-1 border-b border-zinc-800/80 bg-[#111318] px-4 py-2">
        {(['goals', 'jobs'] as const).map((p) => (
          <button
            key={p}
            type="button"
            onClick={() => setPane(p)}
            className={`rounded-lg px-3 py-1 text-xs font-medium ${pane === p ? 'bg-zinc-800 text-zinc-100' : 'text-zinc-500 hover:text-zinc-200'}`}
          >
            {p === 'goals' ? `Goals (${goals.length})` : `CLI jobs (${jobs.length})`}
          </button>
        ))}
        {pane === 'goals' && (
          <button
            type="button"
            onClick={() => {
              setCreating(true);
              onSelect(null);
            }}
            className={`${primaryButton} ml-auto`}
          >
            <Plus className="h-3.5 w-3.5" />
            New goal
          </button>
        )}
      </div>

      {pane === 'jobs' ? (
        <div className="flex-1 overflow-y-auto px-4 py-6">
          <div className="mx-auto max-w-3xl">
            <WorkerDispatch workers={workers} jobs={jobs} workspaceRoot={workspaceRoot} onRun={onRunWorker} onCancel={onCancelJob} />
          </div>
        </div>
      ) : (
        <div className="flex min-h-0 flex-1">
          <div className={`w-full shrink-0 overflow-y-auto border-r border-zinc-800/80 p-2 md:w-72 ${selected || creating ? 'hidden md:block' : ''}`}>
            {sorted.length === 0 && (
              <p className="p-4 text-xs text-zinc-500">
                No goals yet. Create one here, or just tell Breeze in chat: “keep an eye on…”.
              </p>
            )}
            {sorted.map((g) => (
              <button
                key={g.id}
                type="button"
                onClick={() => {
                  setCreating(false);
                  onSelect(g.id);
                }}
                className={`mb-0.5 w-full rounded-xl px-3 py-2.5 text-left transition ${
                  selected === g.id ? 'bg-zinc-800/90' : 'hover:bg-zinc-800/40'
                }`}
              >
                <div className="flex items-center justify-between gap-2">
                  <span className="truncate text-sm font-medium text-zinc-100">{g.title}</span>
                  <GoalStatusBadge goal={g} />
                </div>
                <div className="mt-0.5 truncate text-[11px] text-zinc-500">
                  {g.last_run ? `checked ${relativeTime(g.last_run.finished_at)}` : 'not checked yet'}
                  {g.status === 'active' && !g.running ? ` · next ${relativeTime(g.next_run_at) || 'soon'}` : ''}
                </div>
              </button>
            ))}
          </div>
          <div className={`min-w-0 flex-1 overflow-y-auto px-4 py-6 ${selected || creating ? '' : 'hidden md:block'}`}>
            <div className="mx-auto max-w-3xl">
              {(selected || creating) && (
                <button
                  type="button"
                  onClick={() => {
                    setCreating(false);
                    onSelect(null);
                  }}
                  className="mb-3 text-xs text-zinc-500 hover:text-zinc-200 md:hidden"
                >
                  ← All goals
                </button>
              )}
              {creating ? (
                <CreateGoalForm
                  onCreate={async (g) => {
                    const id = await onCreate(g);
                    if (id) onSelect(id);
                    return Boolean(id);
                  }}
                  onCancel={() => setCreating(false)}
                />
              ) : selected ? (
                <GoalDetailPane client={client} goalId={selected} version={goalsVersion} notify={notify} onDeleted={() => onSelect(null)} />
              ) : (
                <div className="flex flex-col items-center py-16 text-center text-sm text-zinc-500">
                  <Target className="mb-3 h-6 w-6 text-zinc-600" />
                  Pick a goal to see its notes and history.
                </div>
              )}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
