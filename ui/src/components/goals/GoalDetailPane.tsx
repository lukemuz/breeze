import { useWorkspace } from '../../lib/workspace';
import { Proposal } from '../Proposal';
import { useEffect, useState } from 'react';
import { Check, Loader2, Pause, Pencil, Play, RotateCcw, Send, Trash2 } from 'lucide-react';
import type { BreezeClient, GoalDetail } from '../../lib/api';
import { errorMessage, formatInterval, relativeTime } from '../../lib/format';
import { SectionTitle, cardClass, inputClass, primaryButton, secondaryButton } from '../Cards';
import { GoalStatusBadge, OutcomeLabel } from '../GoalBits';
import { Markdown } from '../Markdown';
import { GoalEditor } from './GoalForms';

export function GoalDetailPane({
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
  const w = useWorkspace();
  const [message, setMessage] = useState('');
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
  const locked = g.status === 'waiting_approval' || g.status === 'working';
  const linked = w.notes.find((n) => n.id === g.note_id);

  const act = async (fn: () => Promise<unknown>, msg: string) => {
    try {
      await fn();
      notify(msg);
      w.refresh();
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
              <button
                type="button"
                disabled={locked || g.running}
                onClick={() => setEditing(true)}
                className="rounded-lg p-1.5 text-zinc-500 hover:bg-zinc-800 hover:text-zinc-200"
                aria-label="Edit goal"
              >
                <Pencil className="h-3.5 w-3.5" />
              </button>
            </div>
            <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-zinc-500">
              <span>
                {g.daily_at
                  ? 'Daily at ' + g.daily_at + ' · Breeze local time'
                  : 'Checks every ' + formatInterval(g.min_interval) + '–' + formatInterval(g.max_interval)}
              </span>
              {!!g.tools?.length && <span>{g.tools.join(' · ')}</span>}
              {g.status === 'active' && !g.running && <span>Next check {relativeTime(g.next_run_at) || 'soon'}</span>}
              <span>
                {g.runs_today}/{g.budget.max_runs_per_day} runs today
              </span>
              <span>
                {g.tokens_today || 0}
                {g.budget.max_tokens_per_day ? '/' + g.budget.max_tokens_per_day : ''} tokens today
              </span>
              <span>
                {g.profile || 'default'}
                {g.worker ? ' · ' + g.worker + ' by approval' : ''}
                {g.mcp?.map((id) => {
                  const server = w.state?.mcp?.find((s) => s.tools.some((t) => t.id === id));
                  const tool = server?.tools.find((t) => t.id === id);
                  return (
                    <span key={id}>
                      {tool
                        ? ' · ' +
                          (server?.remote ? server.description + ' / ' + tool.name.replaceAll('_', ' ') : tool.server + ' / ' + tool.name) +
                          (tool.read_only ? ' (read)' : ' (ask first)')
                        : ' · access revoked'}
                    </span>
                  );
                })}
                {g.app ? ' · ' + g.app + ' data' : ''}
              </span>
              {g.project && <span>{g.project}</span>}
              {linked && (
                <button className="text-amber-300" onClick={() => w.openNote(linked.id)}>
                  Open {linked.title}
                  {g.passage_hash ? ' · passage only' : ''}
                </button>
              )}
              {g.source && <span className="break-all">{g.source}</span>}
              {g.last_verified && <span>Last source check {relativeTime(g.last_verified)}</span>}
            </div>
          </>
        )}

        {g.status === 'active' && g.deferred_from && (
          <p className="text-xs text-amber-200">
            Daily budget reached. The check due {new Date(g.deferred_from).toLocaleString()} was deferred.
          </p>
        )}
        {g.last_gap && (
          <details className="text-xs leading-relaxed text-zinc-400">
            <summary className="cursor-pointer">Last gap in coverage · {new Date(g.last_gap.due).toLocaleDateString()}</summary>
            <p className="mt-2">
              {g.last_gap.reason === 'budget' ? 'The daily budget delayed this check.' : 'This check ran late.'}
              {' '}Due {new Date(g.last_gap.due).toLocaleString()}, attempted {new Date(g.last_gap.attempt).toLocaleString()}.
              {' '}{g.last_gap.previous ? 'Last verified before the gap on ' + new Date(g.last_gap.previous).toLocaleString() + '.' : 'No earlier verification.'}
              {' '}Changes during the gap are unknown.
            </p>
          </details>
        )}
        <Proposal key={g.action?.id} goal={g} />
        {g.status === 'working' && <p className="text-sm text-sky-300">Approved action in progress</p>}
        {g.status === 'needs_user' && g.question && (
          <div className="rounded-xl border border-amber-500/35 bg-amber-500/[0.06] p-3">
            <p className="text-sm text-amber-100">{g.question}</p>
            <div className="mt-2 flex gap-2">
              <input
                value={answer}
                onChange={(e) => setAnswer(e.target.value)}
                onKeyDown={async (e) => {
                  if (e.key === 'Enter' && answer.trim() && (await act(() => client.answerGoal(g.id, answer.trim()), 'Answer sent')))
                    setAnswer('');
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

        {!locked && (
          <div className="flex flex-wrap gap-2 border-t border-zinc-800/80 pt-3">
            {g.status !== 'done' && (
              <button
                type="button"
                disabled={g.running}
                onClick={() => act(() => client.runGoal(g.id), 'Checking now')}
                className={secondaryButton}
              >
                {g.running ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : g.status === 'failed' ? (
                  <RotateCcw className="h-3.5 w-3.5" />
                ) : (
                  <Play className="h-3.5 w-3.5" />
                )}
                {g.status === 'failed' ? 'Retry' : 'Check now'}
              </button>
            )}
            {g.status === 'active' && (
              <button
                type="button"
                onClick={() => act(() => client.updateGoal(g.id, { status: 'paused' }), 'Paused')}
                className={secondaryButton}
              >
                <Pause className="h-3.5 w-3.5" />
                Pause
              </button>
            )}
            {(g.status === 'paused' || g.status === 'done' || g.status === 'failed') && (
              <button
                type="button"
                onClick={() => act(() => client.updateGoal(g.id, { status: 'active' }), 'Resumed')}
                className={secondaryButton}
              >
                <Play className="h-3.5 w-3.5" />
                Resume
              </button>
            )}
            {g.status !== 'done' && (
              <button
                type="button"
                onClick={() => act(() => client.updateGoal(g.id, { status: 'done' }), 'Marked done')}
                className={secondaryButton}
              >
                <Check className="h-3.5 w-3.5" />
                Mark done
              </button>
            )}
            <button
              type="button"
              disabled={g.running}
              onClick={async () => {
                if (!window.confirm(`Delete "${g.title}" and its notes and history?`)) return;
                try {
                  await client.deleteGoal(g.id);
                  notify('Goal deleted');
                  onDeleted();
                  w.refresh();
                } catch (err) {
                  notify(errorMessage(err, 'Delete failed'));
                }
              }}
              className={`${secondaryButton} ml-auto hover:text-rose-300`}
            >
              <Trash2 className="h-3.5 w-3.5" />
              Delete
            </button>
          </div>
        )}
      </div>

      {g.status === 'active' && g.profile !== 'watch' && (
        <form
          className="flex gap-2"
          onSubmit={async (e) => {
            e.preventDefault();
            if (g.running || !message.trim()) return;
            try {
              const result = await client.messageGoal(g.id, message);
              setMessage('');
              notify(result.queued ? 'Saved for the next check' : 'Checking with your instructions');
              w.refresh();
            } catch (err) {
              notify(errorMessage(err, 'Unable to send'));
            }
          }}
        >
          <input
            className={inputClass}
            value={message}
            onChange={(e) => setMessage(e.target.value)}
            placeholder="Give this goal new instructions…"
          />
          <button className={secondaryButton} disabled={g.running || !message.trim()}>
            Send
          </button>
        </form>
      )}
      <section className="space-y-2">
        <div className="flex items-center justify-between">
          <SectionTitle>Working notes</SectionTitle>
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
                {r.scheduled_for && (
                  <span>
                    Due {new Date(r.scheduled_for).toLocaleString()} · Ran {new Date(r.started_at).toLocaleString()} {r.delay_reason}
                  </span>
                )}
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
              {r.context_revision && (
                <p className="mt-1 font-mono text-xs text-zinc-500">Note revision {r.context_revision.slice(0, 10)}</p>
              )}
              {r.action && (
                <details className="mt-2 text-xs">
                  <summary>
                    {r.action.kind} · {r.action.state} {r.action.verification}
                  </summary>
                  <pre className="whitespace-pre-wrap">
                    {r.action.input}
                    {'\n'}
                    {r.action.result}
                  </pre>
                </details>
              )}
              {r.evidence?.map((ev, i) => (
                <div key={i} className="mt-3 space-y-1 text-xs break-words">
                  {/^https?:\/\//.test(ev.url) && (
                    <a className="text-amber-300" target="_blank" rel="noreferrer" href={ev.url}>
                      {ev.url}
                    </a>
                  )}
                  <p className={ev.error ? 'text-rose-300' : 'text-zinc-400'}>
                    {ev.url.startsWith('mcp://') && <strong>{ev.url.slice(6)} · </strong>}
                    {ev.error || ev.preview}
                  </p>
                  <code className="text-zinc-500">{ev.digest?.slice(0, 12)}</code>
                </div>
              ))}
              {r.tool_calls && r.tool_calls.length > 0 && (
                <p className="mt-1 font-mono text-[11px] text-zinc-500">
                  {r.tool_calls
                    .map((name) =>
                      name.startsWith('mcp_')
                        ? w.state?.mcp?.flatMap((s) => s.tools).find((t) => t.id === name)?.name || 'External tool'
                        : name,
                    )
                    .join(' · ')}
                </p>
              )}
            </div>
          ))}
        </div>
      </section>
    </div>
  );
}
