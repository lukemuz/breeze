import { useState } from 'react';
import { useWorkspace } from '../../lib/workspace';
import { errorMessage } from '../../lib/format';
import type { Goal, Offer, FarePreview } from '../../lib/api';
import { primaryButton, secondaryButton } from '../Cards';

// Historical watches keep their evidence and the ability to check outstanding receipts.
function money(o: Offer, n: number) {
  return n < 0 ? 'Unknown' : (o.currency || '?') + ' ' + (n / 100).toFixed(2);
}
function total(o: Offer) {
  return money(o, o.price < 0 || o.extras < 0 ? -1 : o.price + o.extras);
}
export function OfferTable({ offers, trip }: { offers: Offer[]; trip: boolean }) {
  return (
    <div className="overflow-auto py-2">
      <table className="w-full min-w-[490px] text-left text-xs leading-relaxed text-zinc-300">
        <thead className="text-zinc-400">
          <tr>
            <th>Seller claim</th>
            <th>Price</th>
            <th>{trip ? 'Fees' : 'Delivery'}</th>
            <th>Total</th>
            <th>Breeze assessment</th>
          </tr>
        </thead>
        {offers.map((o) => (
          <tbody className="border-t border-white/10 align-top" key={o.url}>
            <tr className="[&>td]:py-2 [&>td]:pr-3">
              <td>
                <a href={o.url} target="_blank" rel="noreferrer" className="text-amber-300 underline">
                  {o.seller || 'Source'}
                </a>
                <br />
                {o.variant || 'Unknown variant'}
                <br />
                Stock · {o.stock}
              </td>
              <td>{money(o, o.price)}</td>
              <td>{money(o, o.extras)}</td>
              <td>{total(o)}</td>
              <td className={o.error ? 'text-rose-300' : o.assessment === 'within budget' ? 'text-emerald-300' : ''}>
                {o.error ? (o.checked.startsWith('0001') ? 'Unchecked' : 'Stale') + ' · ' + o.error : o.assessment}
                {!o.checked.startsWith('0001') && <p className="text-zinc-400">{new Date(o.checked).toLocaleString()}</p>}
              </td>
            </tr>
            {trip && (
              <tr>
                <td colSpan={5} className="pb-2">
                  {o.depart || '?'} → {o.arrive || '?'}{' '}
                  {o.arrive && o.depart && Date.parse(o.arrive) > Date.parse(o.depart)
                    ? ' · ' + Math.round((Date.parse(o.arrive) - Date.parse(o.depart)) / 60000) + ' min'
                    : ''}
                  <br />
                  Baggage · {o.baggage || 'Unknown'} · Cancel by {o.cancel_by || 'Unknown'}
                </td>
              </tr>
            )}
          </tbody>
        ))}
      </table>
    </div>
  );
}
export function ComparisonPanel({ goal: g }: { goal: Goal }) {
  const w = useWorkspace();
  const c = g.comparison!;
  const notes = w.notes.filter((n) => n.project === g.project);
  const decision = notes.find((n) => n.id === c.decision);
  const offers = g.last_run?.offers || [];
  const trip = !!c.earliest;
  return (
    <section className="space-y-3 text-xs text-zinc-400">
      <p>
        {c.variant} · ceiling {c.currency} {(c.ceiling / 100).toFixed(2)} ·{' '}
        {c.once ? 'one check' : 'watch through ' + (c.until || 'manual stop')}
        {trip ? ' · ' + c.earliest + ' to ' + c.latest : ''}
        {c.exclude?.length ? ' · excluded ' + c.exclude.join(', ') : ''}
      </p>
      {decision && (
        <button onClick={() => w.openNote(decision.id)} className="text-amber-300">
          Constraints · {decision.title}
        </button>
      )}
      {offers.length > 0 && <OfferTable offers={offers} trip={trip} />}
      {g.inquiry && <Receipt goal={g} />}
    </section>
  );
}
function Receipt({ goal: g }: { goal: Goal }) {
  const w = useWorkspace();
  const record = g.inquiry!;
  const [review, setReview] = useState<FarePreview>();
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  const call = async (token = '') => {
    setBusy(true);
    setProblem('');
    try {
      const p = await w.client.inquiry(g.id, record.connector, token);
      if (!token) setReview(p);
      else {
        setReview(undefined);
        w.refresh();
      }
    } catch (e) {
      setProblem(errorMessage(e, 'Check the provider for a receipt'));
      setReview(undefined);
      w.refresh();
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="space-y-2 rounded-xl border border-zinc-700 p-3">
      <h4 className="font-medium text-zinc-200">Availability inquiry · no booking</h4>
      {record && (
        <>
          <p className="text-amber-300">
            {record.connector} · {record.status} {record.reference} · {new Date(record.at).toLocaleString()}
          </p>
          <p>{record.problem}</p>
          <details>
            <summary className="cursor-pointer">Original request</summary>
            <pre className="whitespace-pre-wrap break-all">{record.input}</pre>
          </details>
        </>
      )}
      {review ? (
        <>
          <p>Send these arguments to {review.target}. The configured process runs with your account permissions.</p>
          <pre className="whitespace-pre-wrap break-all text-zinc-300">{review.input}</pre>
          <div className="flex gap-2">
            <button className={primaryButton} disabled={busy} onClick={() => void call(review.token)}>
              Approve status check
            </button>
            <button className={secondaryButton} disabled={busy} onClick={() => setReview(undefined)}>
              Cancel
            </button>
          </div>
        </>
      ) : (
        ['pending', 'uncertain'].includes(record.status) && (
          <button className={secondaryButton} disabled={busy} onClick={() => void call()}>
            Review status check
          </button>
        )
      )}
      {problem && (
        <p role="alert" className="text-rose-300">
          {problem}
        </p>
      )}
    </div>
  );
}
