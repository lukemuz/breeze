import { useState } from 'react';
import { Plus, Target } from 'lucide-react';
import type { BreezeClient, Goal, GoalCreate, JobItem, WorkerInfo } from '../lib/api';
import { relativeTime } from '../lib/format';
import { primaryButton, secondaryButton } from '../components/Cards';
import { GoalStatusBadge } from '../components/GoalBits';
import { CreateGoalForm } from '../components/goals/GoalForms';
import { GoalDetailPane } from '../components/goals/GoalDetailPane';
import { WorkerDispatch } from '../components/goals/WorkerDispatch';

export function GoalsView({
  seed,
  clearSeed,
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
  seed: GoalCreate | null;
  clearSeed: () => void;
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
  const [creating, setCreating] = useState(!!seed);
  const [pane, setPane] = useState<'goals' | 'jobs'>('goals');
  const order: Record<string, number> = { waiting_approval: 0, working: 1, needs_user: 0, active: 1, paused: 2, failed: 3, done: 4 };
  const sorted = [...goals].sort((a, b) => (order[a.status] ?? 9) - (order[b.status] ?? 9) || a.title.localeCompare(b.title));
  const selected = selectedId && goals.some((g) => g.id === selectedId) ? selectedId : null;

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex items-center gap-1 border-b border-zinc-800/80 bg-[#111318] px-4 py-2">
        {jobs.length > 0 || workers.some((v) => v.enabled && v.installed) ? (
          <button className={secondaryButton} type="button" onClick={() => setPane(pane === 'goals' ? 'jobs' : 'goals')}>
            {pane === 'goals' ? 'CLI jobs (' + jobs.length + ')' : '← Goals'}
          </button>
        ) : (
          <h1 className="text-sm font-medium">Goals · {goals.length}</h1>
        )}
        {pane === 'goals' && !creating && (
          <button
            type="button"
            onClick={() => {
              clearSeed();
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
          <div
            className={`w-full shrink-0 overflow-y-auto border-r border-zinc-800/80 p-2 md:w-72 ${selected || creating ? 'hidden md:block' : ''}`}
          >
            {sorted.length === 0 && !creating && <p className="p-4 text-xs text-zinc-500">Ongoing work will appear here.</p>}
            {sorted.map((g) => (
              <button
                key={g.id}
                type="button"
                onClick={() => {
                  clearSeed();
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
                    clearSeed();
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
                  seed={seed}
                  onCreate={async (g) => {
                    const id = await onCreate(g);
                    if (id) onSelect(id);
                    return Boolean(id);
                  }}
                  onCancel={() => {
                    clearSeed();
                    setCreating(false);
                  }}
                />
              ) : selected ? (
                <GoalDetailPane
                  key={selected}
                  client={client}
                  goalId={selected}
                  version={goalsVersion}
                  notify={notify}
                  onDeleted={() => onSelect(null)}
                />
              ) : (
                <div className="flex flex-col items-center py-16 text-center text-sm text-zinc-500">
                  <Target className="mb-3 h-6 w-6 text-zinc-600" />
                  {goals.length
                    ? 'Pick a goal to see its notes and history.'
                    : 'Ask in Chat when you want Breeze to keep checking something.'}
                </div>
              )}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
