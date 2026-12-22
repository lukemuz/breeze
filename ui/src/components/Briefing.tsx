import { useCallback, useEffect, useState } from 'react';
import type { BriefItem, BriefingReport, GoalRun } from '../lib/api';
import { AlertCircle, ChevronDown, RefreshCw } from 'lucide-react';
import { briefingSections, clockTime, daySummary, greeting, nextMeeting, preview } from '../lib/today';
import { useWorkspace } from '../lib/workspace';
import { errorMessage } from '../lib/format';
import { secondaryButton } from './Cards';
import { Accounts } from './Accounts';
import { Markdown } from './Markdown';
const stamp = (v: string) => new Date(v).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
function Entry({ it, day, reload, account }: { account: (item: BriefItem) => void; it: BriefItem; day: string; reload: () => void }) {
  const w = useWorkspace();
  const [busy, setBusy] = useState(false);
  const [expanded, setExpanded] = useState(false);
  const [receipt, setReceipt] = useState<GoalRun>();
  const act = async (action: string) => {
    setBusy(true);
    try {
      if (action === 'done') {
        await w.client.toggleTask({ id: it.note!, revision: it.revision! }, it.line, true);
        await w.reload();
      } else if (action === 'receipt') {
        setReceipt(await w.client.receipt(it.goal!, it.run!));
        return;
      } else await w.client.reviewItem(it.id, action);
    } catch (err) {
      w.notify(errorMessage(err, 'Could not update briefing'));
    } finally {
      setBusy(false);
      reload();
    }
  };
  const meeting = it.kind === 'meeting';
  const task = it.kind === 'task';
  const news = it.section === 'news';
  const needs = it.section === 'needs';
  const overdue = it.due && it.due < day;
  const label = meeting ? (it.all_day ? 'All day' : clockTime(it.at))
    : overdue ? 'Overdue' : it.kind === 'follow' ? 'Follow-up' : it.kind === 'possible' ? 'Possible promise'
    : it.kind === 'failure' ? (needs ? 'Stopped' : 'Check failed') : needs ? 'Blocked' : '';
  const richText = news || needs;
  return (
    <article className="flex items-start gap-3 py-1">
      {task && (
        <input
          className="mt-3.5 size-4 shrink-0 cursor-pointer accent-amber-400"
          type="checkbox"
          disabled={busy}
          aria-label={'Complete ' + it.title}
          checked={false}
          onChange={() => void act('done')}
        />
      )}
      <details className="group/entry min-w-0 flex-1" onToggle={(e) => setExpanded(e.currentTarget.open)}>
        <summary className="flex cursor-pointer list-none items-start gap-2 py-3 hover:text-amber-100">
          {meeting && <span className="w-20 shrink-0 pt-0.5 text-xs font-medium text-zinc-300 tabular-nums">{label}</span>}
          {news && <span className="mt-2 mr-1 size-1.5 shrink-0 rounded-full bg-sky-300" />}
          <span className="min-w-0 flex-1 break-words">
            <span className="block text-sm font-medium leading-5">
              {news && it.detail ? <span className="line-clamp-2 group-open/entry:hidden">{preview(it.detail)}</span> : it.title}
            </span>
            {news && it.detail && <span className="mt-1 block text-xs text-zinc-400 group-open/entry:text-sm group-open/entry:text-zinc-100">{it.title}</span>}
            {needs && it.detail && <span className="mt-1 line-clamp-2 text-sm leading-relaxed text-zinc-300 group-open/entry:hidden">{preview(it.detail)}</span>}
            {it.section === 'later' && it.detail && <span className="mt-1 block text-xs text-zinc-400">{it.detail}</span>}
            {it.until && <span className="block text-xs text-zinc-400">Snoozed until {stamp(it.until)}</span>}
          </span>
          {!meeting && label && <span className={'shrink-0 pt-0.5 text-xs ' + (overdue || needs ? 'text-amber-300' : 'text-zinc-400')}>{label}</span>}
          <ChevronDown className="mt-0.5 size-4 shrink-0 text-zinc-500 group-open/entry:rotate-180" />
        </summary>
        <div className="space-y-3 pb-4 text-sm break-words text-zinc-300">
          {it.detail && it.section !== 'later' && (
            richText ? expanded && <Markdown content={it.detail} /> : <p className="whitespace-pre-wrap">{it.detail}</p>
          )}
          <p className="text-xs leading-relaxed text-zinc-400">
            {[
              it.due ? 'Due ' + it.due : !meeting && stamp(it.at),
              it.scheduled && 'Scheduled ' + stamp(it.scheduled),
              it.verified && 'Verified ' + stamp(it.verified),
              it.next && 'Next check ' + stamp(it.next),
            ].filter(Boolean).join(' · ')}
          </p>
          <div className="flex flex-wrap items-center gap-3 text-xs text-amber-300">
            {it.account && <button onClick={() => account(it)}>Open account</button>}
            {meeting && w.notes
              .filter((n) => n.project && it.title.toLocaleLowerCase().includes(n.project.toLocaleLowerCase()))
              .slice(0, 3)
              .map((n) => (
                <button key={n.id} onClick={() => w.openNote(n.id)}>Related · {n.title}</button>
              ))}
            {it.note && <button onClick={() => w.openNote(it.note!)}>Open note</button>}
            {it.goal && w.state?.goals.some((g) => g.id === it.goal) && <button onClick={() => w.openGoal(it.goal!)}>Open goal</button>}
            {it.run && it.goal && (
              <button disabled={busy} onClick={() => (receipt ? setReceipt(undefined) : void act('receipt'))}>
                {receipt ? 'Hide record' : 'View record'}
              </button>
            )}
            {it.source && /^https?:\/\//.test(it.source) && (
              <a target="_blank" rel="noreferrer" className="max-w-56 truncate" href={it.source}>Source ↗</a>
            )}
            {it.kind !== 'warning' && (it.review ? (
              <button className={secondaryButton} disabled={busy} onClick={() => void act('restore')}>Restore</button>
            ) : (
              <select
                aria-label={'Review ' + it.title}
                className="ml-auto rounded-lg bg-zinc-800 p-2 text-xs text-zinc-300"
                value=""
                disabled={busy}
                onChange={(e) => void act(e.target.value)}
              >
                <option value="" disabled>Review…</option>
                <option value="hour">In an hour</option>
                <option value="tomorrow">Tomorrow 8am</option>
                <option value="review">Mark reviewed</option>
              </select>
            ))}
          </div>
          {receipt && (
            <div className="space-y-1 rounded-xl bg-black/25 p-3 text-xs break-words">
              <div>{receipt.trigger} · {stamp(receipt.started_at)} · {receipt.outcome}</div>
              <p>{receipt.summary || receipt.error}</p>
              {receipt.evidence?.map((e, i) => <div key={i}><p className="text-zinc-400">{e.url}</p>{e.error || e.preview}</div>)}
            </div>
          )}
        </div>
      </details>
    </article>
  );
}

function Heading({ children }: { children: React.ReactNode }) {
  return <h2 className="mb-1 text-lg font-semibold tracking-tight text-zinc-100">{children}</h2>;
}

function More({ title, items, render, warning }: {
  title: string; items: BriefItem[]; render: (it: BriefItem) => React.ReactNode; warning?: boolean;
}) {
  if (!items.length) return null;
  return (
    <details className="group/more">
      <summary className={'flex cursor-pointer list-none items-center gap-2 py-2 text-xs hover:text-zinc-200 ' +
        (warning ? 'text-amber-300' : 'text-zinc-400')}>
        {warning && <AlertCircle className="size-3.5" />}
        {title} · {items.length}
        <ChevronDown className="size-3.5 group-open/more:rotate-180" />
      </summary>
      <div className="divide-y divide-white/[.07]">{items.map(render)}</div>
    </details>
  );
}

function DailySummary({ report, fallback, meeting, reload }: {
  report: BriefingReport; fallback: string; meeting: string; reload: () => void;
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
      // Let a burst of task completions settle before requesting a new draft.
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
    <div className="mt-3 space-y-2" aria-live="polite">
      <p className="text-[15px] leading-6 text-zinc-300">
        {summary?.text ? [summary.text, meeting].filter(Boolean).join(' ') : fallback}
      </p>
      {enabled && (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-zinc-400">
          <span title="Based on shared tasks and goals visible in Chat">
            {unavailable ? 'Local summary · Check ChatGPT access in Settings'
              : writing ? 'Writing your briefing…'
              : failed || status === 'error' ? 'Couldn’t update the AI briefing'
              : summary?.generated_at && 'AI briefing · ' + clockTime(summary.generated_at)}
          </span>
          {!unavailable && (
            <button
              type="button"
              disabled={writing}
              className="inline-flex items-center gap-1.5 py-1 text-amber-300 hover:text-amber-200 disabled:text-zinc-500"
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

export function Briefing({ decisions, offline, children }: {
  decisions?: number; offline?: boolean; children?: React.ReactNode;
} = {}) {
  const { client, state, notes } = useWorkspace();
  const [account, setAccount] = useState<BriefItem>();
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
  const groups = briefingSections(report?.items ?? []);
  const { needs, agenda, news, later, health, hidden } = groups;
  const inline = decisions === undefined;
  const render = (it: BriefItem) => (
    <Entry account={setAccount} key={it.id} it={it} day={report!.day} reload={reload} />
  );
  const now = report ? new Date(report.as_of) : new Date();
  const rows = 'divide-y divide-white/[.07]';
  return (
    <div className={inline ? 'space-y-4' : 'space-y-8'}>
      {!inline && (
        <header className="relative isolate border-b border-white/10 pb-6">
          <svg aria-hidden="true" viewBox="0 0 180 72" className="absolute top-0 right-0 -z-10 hidden w-20 text-amber-300 min-[360px]:block sm:w-44" fill="none" stroke="currentColor" strokeLinecap="round">
            <path d="M55 50a35 35 0 0 1 70 0" fill="currentColor" fillOpacity=".12" strokeWidth="1.5" />
            <path d="M90 2v6m-24 1 3 5m42 0 3-5M48 25l6 4m72 0 6-4M42 41l6 1m84 0 6-1" />
            <path opacity=".7" d="M12 50h156M39 56h51m10 0h42M62 62h60M80 68h19" />
          </svg>
          <p className="text-xs font-medium tracking-widest text-amber-300 uppercase">
            {now.toLocaleDateString(undefined, { weekday: 'long', month: 'long', day: 'numeric' })}
          </p>
          <h1 className="mt-2 text-3xl font-semibold tracking-tight sm:text-4xl">{greeting(now)}</h1>
          {!problem && !offline && report && (
            <DailySummary
              report={report}
              fallback={daySummary(groups, decisions, report.day, report.as_of)}
              meeting={nextMeeting(agenda, report.as_of)}
              reload={reload}
            />
          )}
        </header>
      )}
      {problem || offline ? (
        <p role="alert" className="text-sm text-amber-200">
          {offline ? 'Offline.' : problem} {report && 'Showing last snapshot from ' + stamp(report.as_of)}
        </p>
      ) : !report && <p className="text-sm text-zinc-400">Checking local records…</p>}
      {!!(decisions || needs.length) && (
        <section>
          <Heading>Needs you</Heading>
          <div className={rows}>{children}{needs.map(render)}</div>
        </section>
      )}
      {!!agenda.length && (
        <section>
          <Heading>Your day</Heading>
          <div className={rows}>{agenda.map(render)}</div>
        </section>
      )}
      {!!news.length && (
        <section>
          <Heading>Worth knowing</Heading>
          <div className={rows}>{news.map(render)}</div>
        </section>
      )}
      {inline && report && !problem && !needs.length && !agenda.length && !news.length && !health.length && (
        <p className="text-sm text-zinc-400">No other updates today.</p>
      )}
      <div>
        <More title="Check issues" items={health} render={render} warning />
        <More title="More from calendar and mail" items={later} render={render} />
        <More title="Snoozed and reviewed" items={hidden} render={render} />
        {report && !inline && !offline && !problem && (
          <p className="mt-3 text-xs text-zinc-500">Updated {clockTime(report.as_of)}</p>
        )}
      </div>
      {account && (
        <div className="fixed inset-0 z-40 overflow-y-auto bg-black/70 p-4" role="dialog" aria-label="Calendar and mail">
          <div className="mx-auto max-w-2xl">
            <button className={secondaryButton + ' mb-2'} onClick={() => { setAccount(undefined); reload(); }}>
              Back to Today
            </button>
            <Accounts initial={account.account} message={account.message} />
          </div>
        </div>
      )}
    </div>
  );
}
