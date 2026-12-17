import { useEffect, useRef, useState } from 'react';
import type { Account, Mail } from '../lib/api';
import { useWorkspace, dayKey } from '../lib/workspace';
import { errorMessage } from '../lib/format';
import { cardClass, inputClass, primaryButton, secondaryButton } from './Cards';

type Apply = (action: string, data?: Record<string, unknown>) => Promise<boolean>;
function Thread({ account: a, message: m, busy, apply }: { account: Account; message: Mail; busy: boolean; apply: Apply }) {
  const [body, setBody] = useState('');
  const [title, setTitle] = useState('');
  const [due, setDue] = useState('');
  const [review, setReview] = useState(false);
  const [saved, setSaved] = useState(false);
  return (
    <div className="space-y-3 rounded-xl border border-white/10 bg-zinc-900 p-3">
      <h4 className="text-zinc-100">
        {m.subject} · {m.from}
      </h4>
      <div className="max-h-48 overflow-auto whitespace-pre-wrap">{m.text || 'No plain text'}</div>
      {m.promise && <p className="text-amber-300">Possible commitment. Confirm a follow-up if you’re waiting for a reply.</p>}
      <div className="flex flex-wrap gap-2">
        <input
          className={inputClass + ' min-w-32 flex-1'}
          placeholder="What are you waiting for?"
          value={title}
          onChange={(e) => setTitle(e.target.value)}
        />
        <input
          className={inputClass + ' max-w-44'}
          type="date"
          aria-label="Follow-up date"
          min={dayKey()}
          value={due}
          onChange={(e) => setDue(e.target.value)}
        />
        <button
          className={secondaryButton}
          disabled={busy || !title.trim() || !due}
          onClick={async () => {
            if (await apply('follow', { message: m.id, body: title, due })) {
              setTitle('');
              setDue('');
            }
          }}
        >
          Track reply
        </button>
      </div>
      {a.enabled.drafts && (
        <>
          {saved && <p className="text-emerald-300">Draft found in {a.address} · nothing sent</p>}
          <p>
            From {a.address} · To {m.from} · Re: {m.subject}
          </p>
          {review ? (
            <>
              <pre className="max-h-48 overflow-auto whitespace-pre-wrap text-zinc-100">{body}</pre>
              <div className="flex flex-wrap gap-2">
                <button
                  className={primaryButton}
                  disabled={busy}
                  onClick={async () => {
                    if (await apply('draft', { message: m.id, body, approved: true })) {
                      setSaved(true);
                      setReview(false);
                      setBody('');
                    }
                  }}
                >
                  Approve draft in {a.id}
                </button>
                <button disabled={busy} className={secondaryButton} onClick={() => setReview(false)}>
                  Edit
                </button>
              </div>
            </>
          ) : (
            <>
              <textarea
                className={inputClass}
                rows={4}
                placeholder="Write a reply. Nothing will be sent."
                value={body}
                onChange={(e) => {
                  setBody(e.target.value);
                  setSaved(false);
                }}
              />
              <button className={secondaryButton} disabled={!body.trim()} onClick={() => setReview(true)}>
                Review draft
              </button>
            </>
          )}
        </>
      )}
    </div>
  );
}
function Sources({
  a,
  busy,
  apply,
  selected,
  select,
}: {
  a: Account;
  busy: boolean;
  apply: Apply;
  selected: string;
  select: (id: string) => void;
}) {
  const [grant, setGrant] = useState(a.enabled);
  const msg = a.messages?.find((m) => m.id === selected);
  const [aside, setAside] = useState(false);
  const [search, setSearch] = useState('');
  return (
    <>
      <div className="flex flex-wrap items-center gap-3">
        {(['calendar', 'mail', 'drafts'] as const).map(
          (k) =>
            a.available[k] && (
              <label key={k} className="flex items-center gap-1">
                <input
                  type="checkbox"
                  disabled={busy || (k === 'drafts' && !grant.mail)}
                  checked={grant[k]}
                  onChange={(e) =>
                    setGrant({ ...grant, [k]: e.target.checked, ...(k === 'mail' && !e.target.checked ? { drafts: false } : {}) })
                  }
                />
                {{ calendar: 'Read calendar', mail: 'Read headers & selected messages', drafts: 'Create drafts' }[k]}
              </label>
            ),
        )}
        <button
          className={secondaryButton}
          disabled={busy || JSON.stringify(grant) === JSON.stringify(a.enabled)}
          onClick={() => void apply('grant', { grant })}
        >
          Save access
        </button>
        {(a.enabled.mail || a.enabled.calendar) && (
          <button
            className="text-rose-300"
            disabled={busy}
            onClick={() => {
              if (window.confirm('Stop access and clear local follow-ups for ' + a.id + '? Existing mailbox drafts will remain.'))
                void apply('revoke');
            }}
          >
            Revoke
          </button>
        )}
      </div>
      {a.warning && (
        <p role="alert" className="text-rose-300">
          {a.warning}
        </p>
      )}
      {a.checked && <p>Last checked {new Date(a.checked).toLocaleString()}</p>}
      {a.enabled.calendar && (
        <div className="space-y-2">
          <h3 className="font-semibold text-zinc-200">Next seven days</h3>
          {a.meetings?.length ? (
            a.meetings.map((m) => (
              <p key={m.id} className="border-l border-amber-300 pl-2">
                <b>{m.title}</b> · {m.all_day ? m.start.slice(0, 10) + ' · All day' : new Date(m.start).toLocaleString()}
                {!m.all_day && m.end && ' – ' + new Date(m.end).toLocaleString()}
                <br />
                {m.start}
              </p>
            ))
          ) : (
            <p>No meetings found</p>
          )}
        </div>
      )}
      {a.enabled.mail && (
        <>
          <h3 className="font-semibold text-zinc-200">Follow-ups</h3>
          {a.follows?.length ? (
            a.follows.map((f) => (
              <div className="flex flex-wrap items-center gap-2" key={f.message}>
                <button onClick={() => select(f.reply || f.message)} className="flex-1 text-left text-amber-300">
                  {f.title} · {f.reply ? 'Reply received' : 'Waiting until ' + f.due} · {f.correspondent}
                </button>
                <button disabled={busy} className={secondaryButton} onClick={() => void apply('close', { message: f.message })}>
                  Close
                </button>
              </div>
            ))
          ) : (
            <p>No replies tracked</p>
          )}
          <label className="flex gap-2">
            <input type="checkbox" checked={aside} onChange={(e) => setAside(e.target.checked)} />
            Show messages set aside in Breeze
          </label>
          <input
            className={inputClass}
            placeholder="Filter messages by sender or subject"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
          />
          <div className="max-h-48 divide-y divide-white/5 overflow-y-auto">
            {a.messages
              ?.filter((m) => !!m.set_aside === aside && (m.subject + ' ' + m.from).toLowerCase().includes(search.toLowerCase()))
              .map((m) => (
                <button
                  className={'block w-full py-2 text-left ' + (selected === m.id ? 'text-amber-300' : '')}
                  key={m.id}
                  disabled={busy}
                  onClick={() => select(m.id)}
                >
                  {m.subject || '(no subject)'} · {m.from} · {new Date(m.at).toLocaleDateString()}
                </button>
              ))}
          </div>
          {msg && (
            <>
              <button
                disabled={busy}
                className={secondaryButton}
                onClick={() => void apply(msg.set_aside ? 'restore' : 'aside', { message: msg.id })}
              >
                {msg.set_aside ? 'Restore to Breeze inbox' : 'Set aside in Breeze'}
              </button>
              {a.messages
                ?.filter((m) => m.id !== msg.id && m.thread === msg.thread)
                .map((m) => (
                  <button className="block text-amber-300" key={m.id} onClick={() => select(m.id)}>
                    In this thread · {m.from} · {new Date(m.at).toLocaleString()}
                  </button>
                ))}
              <Thread account={a} message={msg} key={msg.id} busy={busy} apply={apply} />
            </>
          )}
        </>
      )}
    </>
  );
}
export function Accounts({ initial = '', lazy = false, message = '' }: { initial?: string; lazy?: boolean; message?: string }) {
  const w = useWorkspace();
  const ref = useRef<HTMLElement>(null);
  const [open, setOpen] = useState(!lazy);
  const [key, setKey] = useState(initial);
  const [selected, setSelected] = useState(message);
  const [list, setList] = useState<Account[]>([]);
  const [tick, setTick] = useState(0);
  const [problem, setProblem] = useState('');
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    if (!lazy) return;
    const parent = ref.current?.closest('details');
    if (!parent) return;
    const toggle = () => {
      setOpen(parent.open);
      if (!parent.open) {
        setList([]);
        setSelected('');
      }
    };
    parent.addEventListener('toggle', toggle);
    return () => parent.removeEventListener('toggle', toggle);
  }, [lazy]);
  const a = key ? list.find((x) => x.key === key) : list[0];
  useEffect(() => {
    if (!open) return;
    let live = true;
    async function load() {
      const choices = await w.client.accounts();
      if (selected && key) {
        const [active] = await w.client.accounts(key, selected);
        const pos = choices.findIndex((x) => x.key === key);
        if (pos >= 0 && active) choices[pos] = active;
      }
      if (live) {
        setList(choices);
        setProblem(key && !choices.some((a) => a.key === key) ? 'Account configuration changed. Reopen this view.' : '');
      }
    }
    void load().catch((e) => {
      if (live) {
        setList([]);
        setProblem(errorMessage(e, 'Cannot read accounts'));
      }
    });
    const refresh = () => setTick((t) => t + 1);
    window.addEventListener('focus', refresh);
    return () => {
      live = false;
      window.removeEventListener('focus', refresh);
    };
  }, [w.client, open, tick, key, selected]);
  const apply: Apply = async (action, data) => {
    if (!a || busy) return false;
    setBusy(true);
    try {
      await w.client.account(a.key, action, data);
      if (action === 'revoke' || action === 'grant') setSelected('');
      setProblem('');
      w.refresh();
      return true;
    } catch (e) {
      w.notify(errorMessage(e, 'Account operation failed'));
      return false;
    } finally {
      setTick((t) => t + 1);
      setBusy(false);
    }
  };
  return (
    <section ref={ref} className={cardClass + ' mt-2 space-y-3 bg-[#15171d] text-xs break-words text-zinc-400'}>
      <div className="flex flex-wrap items-center gap-2">
        <h2 className="mr-auto text-base font-semibold text-zinc-100">Calendar &amp; mail</h2>
        <button disabled={busy} className={secondaryButton} onClick={() => (a?.enabled.mail ? void apply('sync') : setTick((t) => t + 1))}>
          Refresh
        </button>
      </div>
      <p>Local files only. No model access, sending or inbox changes.</p>
      {problem ? (
        <p className="text-rose-300">{problem}</p>
      ) : !a ? (
        <p>Add a calendar file or Maildir to accounts.json in your Breeze data folder. See the guide for setup.</p>
      ) : (
        <>
          <select
            className={inputClass}
            disabled={busy}
            aria-label="Account"
            value={a.key}
            onChange={(e) => {
              setKey(e.target.value);
              setSelected('');
            }}
          >
            {list.map((x) => (
              <option key={x.key} value={x.key}>
                {x.id} · {x.address}
              </option>
            ))}
          </select>
          <Sources
            key={a.key + JSON.stringify(a.enabled)}
            a={a}
            busy={busy}
            apply={apply}
            selected={selected}
            select={(id) => {
              setKey(a.key);
              setSelected(id);
            }}
          />
        </>
      )}
    </section>
  );
}
