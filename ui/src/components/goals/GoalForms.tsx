import { ToolPicker as ExternalTools } from '../ToolPicker';
import { useWorkspace } from '../../lib/workspace';
import { useState } from 'react';
import { Loader2, Target } from 'lucide-react';
import type { Goal, GoalCreate, GoalPatch } from '../../lib/api';
import { formatInterval } from '../../lib/format';
import { cardClass, inputClass, primaryButton, secondaryButton } from '../Cards';

const INTERVALS = ['30m', '1h', '3h', '6h', '12h', '1d', '1w'];
const TOOLS: { id: string; label: string; hint: string }[] = [
  { id: 'web', label: 'Web', hint: 'fetch public URLs and record evidence' },
  { id: 'memory', label: 'Memory', hint: 'read your profile, loops and today notes' },
];

function BuiltInTools({ value, onChange, local }: { local?: boolean; value: string[]; onChange: (v: string[]) => void }) {
  return (
    <div className="flex flex-wrap gap-2">
      {TOOLS.filter((t) => !local || t.id !== 'web').map((t) => {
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

function Schedule({ daily, setDaily }: { daily: string; setDaily: (d: string) => void }) {
  return (
    <>
      <select
        aria-label="Check schedule"
        value={daily ? 'daily' : 'interval'}
        onChange={(e) => setDaily(e.currentTarget.value === 'daily' ? '08:00' : '')}
        className="rounded-xl bg-zinc-900 p-2 text-xs text-zinc-300"
      >
        <option value="interval">Interval</option>
        <option value="daily">Daily at</option>
      </select>
      {daily && (
        <label className="text-xs text-zinc-400">
          <input
            type="time"
            aria-label="Daily check time"
            value={daily}
            className="rounded-xl bg-zinc-900 p-2 text-sm"
            onChange={(e) => {
              if (e.target.value) setDaily(e.target.value);
            }}
          />{' '}
          Breeze local time
        </label>
      )}
    </>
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

export function CreateGoalForm({
  onCreate,
  onCancel,
  seed,
}: {
  seed: GoalCreate | null;
  onCreate: (g: GoalCreate) => Promise<boolean>;
  onCancel: () => void;
}) {
  const w = useWorkspace();
  const [objective, setObjective] = useState(seed?.objective || '');
  const [title, setTitle] = useState(seed?.title || '');
  const [profile, setProfile] = useState(seed?.profile || '');
  const [source, setSource] = useState(seed?.source || '');
  const [app, setApp] = useState('');
  const [mcp, setMCP] = useState<string[]>(seed?.mcp || []);
  const [worker, setWorker] = useState('');
  const [project, setProject] = useState(seed?.project || '');
  const [narrow, setNarrow] = useState(!!seed?.passage);
  const [passage, setPassage] = useState(seed?.passage || '');
  const [noteID, setNoteID] = useState(seed?.note_id || '');
  const [runs, setRuns] = useState(48);
  const [tokens, setTokens] = useState(0);
  const note = w.notes.find((n) => n.id === noteID);
  const demo = !profile && w.state?.settings.provider === 'mock';
  const watch = profile === 'watch';
  const local = profile === 'local';
  const [doneWhen, setDoneWhen] = useState('');
  const [daily, setDaily] = useState(seed?.daily_at || '');
  const [every, setEvery] = useState('6h');
  const [tools, setTools] = useState<string[]>(seed?.tools || ['web']);
  const [busy, setBusy] = useState(false);
  const submit = async () => {
    setBusy(true);
    const ok = await onCreate({
      objective: watch ? 'Monitor ' + source.trim() + ' for changes' : objective,
      title,
      done_when: watch ? '' : doneWhen,
      check_every: daily ? undefined : every,
      daily_at: daily,
      profile,
      app: demo || watch || local ? '' : app,
      mcp: demo || watch || local ? [] : mcp,
      worker: demo || watch || local ? '' : worker,
      source: local || (!watch && !tools.includes('web')) ? '' : source.trim(),
      passage: !watch && noteID && narrow ? passage : undefined,
      note_id: watch ? '' : noteID,
      project: !watch && note ? note.project : project,
      tools: watch ? ['web'] : local ? tools.filter((t) => t !== 'web') : tools,
      budget: { max_runs_per_day: runs, max_tokens_per_day: tokens },
    });
    setBusy(false);
    if (ok) onCancel();
  };
  return (
    <div className={`${cardClass} space-y-3 p-5`}>
      <div className="text-sm font-semibold text-zinc-100">New goal</div>
      <div className="grid gap-3 sm:grid-cols-2">
        <label className="space-y-1 text-xs text-zinc-400">
          Run with
          <select value={profile} className={inputClass} onChange={(e) => setProfile(e.target.value)} disabled={note?.access === 'local'}>
            <option value="">Default · {w.state?.settings.provider}</option>
            <option value="chatgpt">ChatGPT plan</option>
            <option value="local">Local only · no web or workers</option>
            <option value="openrouter">OpenRouter</option>
            {!seed?.note_id && <option value="watch">URL changes · no AI</option>}
          </select>
        </label>
        {(profile || w.state?.settings.provider) === 'chatgpt' && !w.state?.chatgpt?.background && (
          <button type="button" className="text-left text-xs text-amber-300" onClick={w.settings}>
            This goal needs ChatGPT access for scheduled work. Open Settings → Model
          </button>
        )}
        {!watch && (
          <label className="space-y-1 text-xs text-zinc-400">
            Linked note
            <select
              className={inputClass}
              value={noteID}
              disabled={!!seed?.note_id}
              onChange={(e) => {
                setPassage('');
                setNarrow(false);
                setNoteID(e.target.value);
                if (w.notes.find((n) => n.id === e.target.value)?.access === 'local') setProfile('local');
              }}
            >
              <option value="">No note</option>
              {w.notes
                .filter((n) => n.access !== 'private')
                .map((n) => (
                  <option key={n.id} value={n.id}>
                    {n.title}
                  </option>
                ))}
            </select>
          </label>
        )}
      </div>
      {demo && (
        <p className="text-xs text-amber-200">
          Demo checks are simulated.{' '}
          {note ? 'Try approving a sample task for this note.' : 'Choose URL changes for real monitoring without a model.'}
        </p>
      )}
      {!watch && note && (
        <section className="space-y-2 text-xs text-zinc-300">
          <label className="flex gap-2">
            <input
              type="checkbox"
              checked={narrow}
              onChange={(e) => {
                setNarrow(e.target.checked);
                if (e.target.checked && title === note.title) setTitle('');
              }}
            />
            Share only a passage
          </label>
          {narrow && (
            <>
              <p>Select text from the original Markdown below. Moving or changing that passage stops future reads.</p>
              <textarea
                aria-label="Original Markdown"
                className={inputClass}
                readOnly
                rows={4}
                value={note.body}
                onSelect={(e) => {
                  const el = e.currentTarget;
                  if (el.selectionStart !== el.selectionEnd) setPassage(el.value.slice(el.selectionStart, el.selectionEnd));
                }}
              />
            </>
          )}
          <p className="text-amber-200">
            {narrow ? 'Shared passage' : 'Each check reads the current title and entire note'} · changes require approval
          </p>
          {narrow ? (
            <textarea aria-label="Shared passage" className={inputClass} value={passage} onChange={(e) => setPassage(e.target.value)} />
          ) : (
            <pre className="max-h-40 overflow-auto whitespace-pre-wrap">
              {note.title}
              {'\n'}
              {note.body}
            </pre>
          )}
          {narrow && (!passage.trim() || !note.body.includes(passage)) && (
            <p className="text-rose-300">Choose an exact excerpt including Markdown formatting.</p>
          )}
        </section>
      )}
      {!watch && (
        <textarea
          autoFocus
          rows={3}
          value={objective}
          onChange={(e) => setObjective(e.target.value)}
          placeholder="What should Breeze check, and when should it tell you?"
          className={inputClass}
        />
      )}
      {!local && (watch || tools.includes('web')) && (
        <div className="space-y-1">
          <input
            type="url"
            aria-label="Source URL"
            className={inputClass}
            value={source}
            placeholder={watch ? 'Public URL to monitor' : 'Optional fixed source URL'}
            onChange={(e) => setSource(e.target.value)}
          />
          <p className="text-xs text-zinc-400">
            {watch ? 'Compare public page text on each run.' : 'Pin a source to limit web reads to this URL.'}{' '}
          </p>
        </div>
      )}
      <div className="flex flex-wrap items-center gap-3">
        <Schedule daily={daily} setDaily={setDaily} />
        {!daily && <IntervalPicker value={every} onChange={setEvery} />}
        {!watch && (
          <>
            <span className="text-xs text-zinc-400">Can use</span>
            <BuiltInTools local={local} value={tools} onChange={setTools} />
          </>
        )}
      </div>
      {!demo && !watch && !local && <ExternalTools value={mcp} change={setMCP} goal />}
      <details className="space-y-3 text-xs text-zinc-400">
        <summary className="cursor-pointer">
          More options{project ? ' · ' + project : ''}
          {app ? ' · ' + app : ''}
          {worker ? ' · ' + worker : ''}
        </summary>{' '}
        <div className="grid gap-3 sm:grid-cols-2">
          <input value={title} onChange={(e) => setTitle(e.target.value)} placeholder="Short title (optional)" className={inputClass} />
          <input
            className={inputClass}
            disabled={!watch && !!note}
            placeholder="Project (optional)"
            value={!watch && note ? note.project : project}
            onChange={(e) => setProject(e.target.value)}
          />
          {!watch && (
            <input
              value={doneWhen}
              onChange={(e) => setDoneWhen(e.target.value)}
              placeholder="Done when… (optional)"
              className={inputClass}
            />
          )}
          {!demo && !watch && !local && !!w.state?.workers.some((v) => v.installed && v.enabled) && (
            <select className={inputClass} value={worker} aria-label="Allowed worker" onChange={(e) => setWorker(e.target.value)}>
              <option value="">No worker</option>
              {w.state?.workers
                .filter((v) => v.installed && v.enabled)
                .map((v) => (
                  <option key={v.id} value={v.id}>
                    {v.name} · approval required
                  </option>
                ))}
            </select>
          )}
        </div>
        {!demo && !watch && !local && !!w.state?.artifacts.length && (
          <label className="block space-y-1 text-xs text-zinc-400">
            <span>Dashboard data</span>
            <select className={inputClass} value={app} onChange={(e) => setApp(e.target.value)}>
              <option value="">No dashboard</option>
              {w.state.artifacts.map((a) => (
                <option key={a.slug} value={a.slug}>
                  {a.title}
                </option>
              ))}
            </select>
            {app && (
              <span className="block text-amber-200">
                Each check sends this app’s saved JSON to the model. Replacing it requires approval. Shared note tasks stay separate.
              </span>
            )}
          </label>
        )}
        <p>Daily budget</p>
        <label>
          Runs per day
          <input className={inputClass} type="number" min={1} max={288} value={runs} onChange={(e) => setRuns(Number(e.target.value))} />
        </label>
        {!watch && (
          <label>
            Pause checks after this many tokens (0 for unlimited)
            <input className={inputClass} type="number" min={0} value={tokens} onChange={(e) => setTokens(Number(e.target.value))} />
          </label>
        )}
      </details>
      <div className="flex justify-end gap-2">
        <button type="button" onClick={onCancel} className={secondaryButton}>
          Cancel
        </button>
        <button
          type="button"
          disabled={
            busy ||
            (!watch && !!noteID && (!note || (narrow && (!passage.trim() || !note.body.includes(passage))))) ||
            runs < 1 ||
            runs > 288 ||
            tokens < 0 ||
            (watch ? !source.trim() : !objective.trim())
          }
          onClick={submit}
          className={primaryButton}
        >
          {busy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Target className="h-3.5 w-3.5" />}
          Start goal
        </button>
      </div>
    </div>
  );
}

export function GoalEditor({ goal, onSave, onCancel }: { goal: Goal; onSave: (p: GoalPatch) => Promise<boolean>; onCancel: () => void }) {
  const [title, setTitle] = useState(goal.title);
  const [objective, setObjective] = useState(goal.objective);
  const [doneWhen, setDoneWhen] = useState(goal.done_when ?? '');
  const [daily, setDaily] = useState(goal.daily_at || '');
  const [minI, setMinI] = useState(formatInterval(goal.min_interval));
  const [maxI, setMaxI] = useState(formatInterval(goal.max_interval));
  const [tools, setTools] = useState<string[]>(goal.tools ?? []);
  const [mcp, setMCP] = useState<string[]>(goal.mcp || []);
  return (
    <div className="space-y-3">
      <input value={title} onChange={(e) => setTitle(e.target.value)} className={inputClass} />
      <textarea rows={3} value={objective} onChange={(e) => setObjective(e.target.value)} className={inputClass} />
      <input value={doneWhen} onChange={(e) => setDoneWhen(e.target.value)} placeholder="Done when…" className={inputClass} />
      <div className="flex flex-wrap items-center gap-2 text-xs text-zinc-400">
        <Schedule daily={daily} setDaily={setDaily} />
        {!daily && (
          <>
            <span>Check between</span>
            <input
              value={minI}
              onChange={(e) => setMinI(e.target.value)}
              className="w-20 rounded-lg border border-zinc-800 bg-[#0d0e11] px-2 py-1 text-zinc-100"
            />
            <span>and</span>
            <input
              value={maxI}
              onChange={(e) => setMaxI(e.target.value)}
              className="w-20 rounded-lg border border-zinc-800 bg-[#0d0e11] px-2 py-1 text-zinc-100"
            />
          </>
        )}
        <BuiltInTools value={tools} local={goal.profile === 'local'} onChange={setTools} />
        {!['watch', 'compare', 'local'].includes(goal.profile || '') && <ExternalTools value={mcp} change={setMCP} goal />}
      </div>
      <div className="flex justify-end gap-2">
        <button type="button" onClick={onCancel} className={secondaryButton}>
          Cancel
        </button>
        <button
          type="button"
          disabled={!objective.trim()}
          onClick={async () => {
            if (
              await onSave({ title, objective, done_when: doneWhen, daily_at: daily, min_interval: minI, max_interval: maxI, tools, mcp })
            )
              onCancel();
          }}
          className={primaryButton}
        >
          Save
        </button>
      </div>
    </div>
  );
}
