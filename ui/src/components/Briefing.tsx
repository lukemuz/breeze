import { useEffect, useState } from 'react';
import type { BriefItem, BriefingReport, GoalRun } from '../lib/api';
import { useWorkspace } from '../lib/workspace';
import { errorMessage } from '../lib/format';
import { SectionTitle, cardClass, secondaryButton } from './Cards';
import { OfferTable } from './legacy/Comparison';
import { Accounts } from './Accounts';
import { Markdown } from './Markdown';
const stamp = (v: string) => new Date(v).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
const labels: Record<string, string> = {
  meeting: 'Meeting',
  follow: 'Follow-up',
  possible: 'Possible promise',
  gap: 'Gap in coverage',
  failure: 'Check failed',
  delay: 'Waiting for a check',
  update: 'Update',
  warning: 'Check storage',
};
function Entry({ it, day, reload, account }: { account: (item: BriefItem) => void; it: BriefItem; day: string; reload: () => void }) {
  const w = useWorkspace();
  const [busy, setBusy] = useState(false);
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
  const warn = ['gap', 'failure', 'delay', 'warning'].includes(it.kind);
  return (
    <article className={'space-y-2 border-b border-white/5 py-3 last:border-0 ' + (warn ? 'text-amber-100' : 'text-zinc-100')}>
      <div className="flex items-start gap-3">
        {it.kind === 'task' && (
          <input
            className="mt-1 size-4 accent-amber-400"
            type="checkbox"
            disabled={busy}
            aria-label={'Complete ' + it.title}
            checked={false}
            onChange={() => void act('done')}
          />
        )}
        <div className="min-w-0 flex-1 space-y-1 break-words">
          <p className={'text-xs ' + (warn || (it.due && it.due < day) ? 'text-amber-300' : 'text-zinc-400')}>
            {it.due
              ? it.due < day
                ? 'Overdue · ' + it.due
                : it.due > day
                  ? 'Due ' + it.due
                  : 'Today'
              : (labels[it.kind] || it.kind) + ' · ' + stamp(it.at)}
            {it.until ? ' · Snoozed until ' + stamp(it.until) : ''}
          </p>
          <h3 className="text-sm font-semibold">{it.title}</h3>
          {it.kind === 'update' && it.detail && !w.state?.goals.some((g) => g.id === it.goal && g.comparison) ? (
            <Markdown content={it.detail} />
          ) : (
            it.detail && <p className="text-sm whitespace-pre-wrap text-zinc-300">{it.detail}</p>
          )}
          {(it.scheduled || it.verified || it.next || (warn && it.goal)) && (
            <p className="text-xs leading-relaxed text-zinc-400">
              {[
                it.scheduled && 'Due ' + stamp(it.scheduled),
                it.verified
                  ? (it.kind === 'gap' ? 'Verified before gap ' : 'Verified ') + stamp(it.verified)
                  : warn && it.goal
                    ? 'No previous verification'
                    : '',
                it.next && 'Next ' + stamp(it.next),
              ]
                .filter(Boolean)
                .join(' · ')}
            </p>
          )}
          <div className="flex flex-wrap items-center gap-3 pt-1 text-xs text-amber-300">
            {it.account && <button onClick={() => account(it)}>Open account</button>}
            {it.kind === 'meeting' &&
              w.notes
                .filter((n) => n.project && it.title.toLocaleLowerCase().includes(n.project.toLocaleLowerCase()))
                .slice(0, 3)
                .map((n) => (
                  <button key={n.id} onClick={() => w.openNote(n.id)}>
                    Related · {n.title}
                  </button>
                ))}
            {it.note && <button onClick={() => w.openNote(it.note!)}>Open note</button>}
            {it.goal && w.state?.goals.some((g) => g.id === it.goal) && <button onClick={() => w.openGoal(it.goal!)}>Open goal</button>}
            {it.run && it.goal && (
              <button disabled={busy} onClick={() => (receipt ? setReceipt(undefined) : void act('receipt'))}>
                {receipt ? 'Hide record' : 'View record'}
              </button>
            )}
            {it.source && /^https?:\/\//.test(it.source) && (
              <a target="_blank" rel="noreferrer" className="truncate max-w-56" href={it.source}>
                {it.source}
              </a>
            )}
          </div>
        </div>
        {it.kind !== 'warning' &&
          (it.review ? (
            <button className={secondaryButton} disabled={busy} onClick={() => void act('restore')}>
              Restore
            </button>
          ) : (
            <select
              aria-label={'Review ' + it.title}
              className="max-w-28 rounded-lg bg-zinc-800 p-2 text-xs text-zinc-300"
              value=""
              disabled={busy}
              onChange={(e) => void act(e.target.value)}
            >
              <option value="" disabled>
                Review…
              </option>
              <option value="hour">In an hour</option>
              <option value="tomorrow">Tomorrow 8am</option>
              <option value="review">Mark reviewed</option>
            </select>
          ))}
      </div>
      {receipt && (
        <div className="space-y-1 rounded-xl bg-black/25 p-3 text-xs break-words">
          <div>
            {receipt.trigger} · {stamp(receipt.started_at)} · {receipt.outcome}
          </div>
          <p>{receipt.summary || receipt.error}</p>
          {receipt.offers && <OfferTable offers={receipt.offers} trip={receipt.offers.some((o) => !!o.depart)} />}
          {receipt.evidence?.map((e, i) => (
            <div key={i}>
              <p className="break-all text-zinc-400">{e.url}</p>
              {e.error || e.preview}
            </div>
          ))}
        </div>
      )}
    </article>
  );
}
export function Briefing() {
  const { client, state, notes } = useWorkspace();
  const [account, setAccount] = useState<BriefItem>();
  const [report, setReport] = useState<BriefingReport>();
  const [problem, setProblem] = useState('');
  const [tick, setTick] = useState(0);
  const revision = notes.map((n) => n.revision).join();
  useEffect(() => {
    let live = true;
    const refresh = () => setTick((t) => t + 1);
    const timer = setTimeout(refresh, 30000);
    window.addEventListener('focus', refresh);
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
      window.removeEventListener('focus', refresh);
    };
  }, [client, state, tick, revision]);
  const rows = report?.items.filter((it) => it.kind !== 'decision') || [];
  const active = rows.filter((it) => !it.review);
  const hidden = rows.filter((it) => it.review);
  const render = (it: BriefItem) => (
    <Entry account={setAccount} key={it.id} it={it} day={report!.day} reload={() => setTick((t) => t + 1)} />
  );
  return (
    <div className="space-y-5">
      {problem ? (
        <p role="alert" className="text-sm text-rose-300">
          {problem} {report && 'Showing last snapshot from ' + stamp(report.as_of)}
        </p>
      ) : (
        !report && <p className="text-sm text-zinc-400">Checking local records…</p>
      )}
      {active.filter((it) => it.kind === 'warning').map(render)}
      {['Deadlines', 'Meetings & follow-ups', 'Check coverage', 'What changed'].map((name, i) => {
        const group = active.filter((it) =>
          [['task'], ['meeting', 'follow', 'possible'], ['failure', 'gap', 'delay'], ['update']][i].includes(it.kind),
        );
        return (
          group.length > 0 && (
            <section key={name} className={cardClass}>
              <SectionTitle>{name}</SectionTitle>
              {group.map(render)}
            </section>
          )
        );
      })}
      {report && !problem && !active.length && (
        <p className="text-sm text-zinc-400">No new deadlines, updates or check gaps · {stamp(report.as_of)}</p>
      )}
      {account && (
        <div className="fixed inset-0 z-40 overflow-y-auto bg-black/70 p-4" role="dialog" aria-label="Calendar and mail">
          <div className="mx-auto max-w-2xl">
            <button className={secondaryButton + ' mb-2'} onClick={() => setAccount(undefined)}>
              Back to Today
            </button>
            <Accounts initial={account.account} message={account.message} />
          </div>
        </div>
      )}
      {!!hidden.length && (
        <details className={cardClass}>
          <summary className="cursor-pointer text-sm text-zinc-400">Snoozed and reviewed · {hidden.length}</summary>
          {hidden.map(render)}
        </details>
      )}
    </div>
  );
}
