import { useEffect, useRef, useState } from 'react';
import { ArrowLeft, CalendarDays, Search, X } from 'lucide-react';
import type { ConversationHit, ConversationView } from '../lib/api';
import { useWorkspace } from '../lib/workspace';
import { errorMessage } from '../lib/format';
import { inputClass, secondaryButton } from './Cards';

export function ConversationSearch({ openThread }: { openThread: (id: string) => void }) {
  const { client } = useWorkspace();
  const dialog = useRef<HTMLDialogElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const match = useRef<HTMLDivElement>(null);
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [from, setFrom] = useState('');
  const [to, setTo] = useState('');
  const [dates, setDates] = useState(false);
  const [offset, setOffset] = useState(0);
  const [next, setNext] = useState<number>();
  const [hits, setHits] = useState<ConversationHit[]>([]);
  const [selected, setSelected] = useState('');
  const [view, setView] = useState<ConversationView>();
  const [loading, setLoading] = useState(false);
  const [problem, setProblem] = useState('');

  useEffect(() => {
    const show = (ref = '') => {
      setOpen(true);
      setSelected(ref);
      dialog.current?.showModal();
      if (!ref) input.current?.focus();
    };
    const link = () => {
      const hash = window.location.hash;
      if (hash !== '#search' && !/^#conversation=[a-f0-9]{32}$/.test(hash)) return;
      show(hash === '#search' ? '' : hash.slice('#conversation='.length));
      history.replaceState(null, '', location.pathname + location.search);
    };
    const shortcut = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k' && !document.querySelector('dialog[open]')) {
        e.preventDefault();
        show();
      }
    };
    link();
    window.addEventListener('hashchange', link);
    window.addEventListener('keydown', shortcut);
    return () => {
      window.removeEventListener('hashchange', link);
      window.removeEventListener('keydown', shortcut);
    };
  }, []);

  useEffect(() => {
    if (!open) return;
    setProblem('');
    setView(undefined);
    setHits([]);
    setNext(undefined);
    setLoading(!!(selected || query.trim()));
    if (!selected && !query.trim()) return;
    const controller = new AbortController();
    const { signal } = controller;
    const timer = setTimeout(async () => {
      try {
        if (selected) {
          const result = await client.conversation(selected, signal);
          if (!signal.aborted) setView(result);
        } else {
          const page = await client.searchConversations(query, from, to, offset, signal);
          if (!signal.aborted) {
            setHits(page.hits);
            setNext(page.next_offset);
          }
        }
      } catch (err) {
        if (!signal.aborted) setProblem(errorMessage(err, 'Could not search conversations'));
      } finally {
        if (!signal.aborted) setLoading(false);
      }
    }, selected ? 0 : 200);
    return () => { clearTimeout(timer); controller.abort(); };
  }, [open, query, from, to, offset, selected, client]);

  useEffect(() => {
    if (view) match.current?.scrollIntoView({ block: 'center' });
  }, [view]);

  return (
    <dialog
      ref={dialog} aria-label="Conversation search"
      onClose={() => { setOpen(false); setSelected(''); setView(undefined); }}
      className="m-auto w-[min(94vw,42rem)] rounded-2xl border border-zinc-700 bg-[#14161b] text-sm text-zinc-100 shadow-2xl backdrop:bg-black/70"
    >
      <div className="flex max-h-[85dvh] flex-col">
        <div className="flex items-center gap-3 border-b border-white/10 p-4">
          {selected ? (
            <>
              <button type="button" onClick={() => setSelected('')} aria-label="Back to search"><ArrowLeft size={18} /></button>
              <h2 className="flex-1 truncate font-semibold">{view?.title || 'Conversation'}</h2>
            </>
          ) : (
            <>
              <Search className="size-4 shrink-0 text-amber-300" />
              <input type="search" ref={input} aria-label="Search messages" placeholder="Search conversations…" value={query}
                className="min-w-0 flex-1 bg-transparent text-base outline-none"
                onChange={(e) => { setQuery(e.target.value); setOffset(0); }} />
              <button type="button" aria-expanded={dates} aria-label="Filter by date" title="Filter by date"
                onClick={() => setDates(!dates)} className={dates || from || to ? 'text-amber-300' : 'text-zinc-400'}>
                <CalendarDays size={17} />
              </button>
            </>
          )}
          <button aria-label="Close search" onClick={() => dialog.current?.close()}><X size={18} /></button>
        </div>
        {!selected && dates && (
          <div className="flex flex-wrap items-center gap-3 px-4 pt-3 text-xs text-zinc-400">
            <label>From<input type="date" className={inputClass} value={from} onChange={(e) => { setFrom(e.target.value); setOffset(0); }} /></label>
            <label>Through<input type="date" className={inputClass} value={to} onChange={(e) => { setTo(e.target.value); setOffset(0); }} /></label>
            <button onClick={() => { setFrom(''); setTo(''); setOffset(0); }}>Clear dates</button>
          </div>
        )}
        <div className="min-h-0 space-y-2 overflow-auto p-3" key={selected || offset}>
          {problem ? <p role="alert" className="p-2 text-rose-300">{problem}</p>
            : loading ? <p className="p-2 text-zinc-400">Loading…</p>
            : selected ? view?.messages.map((m) => (
              <div key={m.id} ref={m.id === view.match ? match : undefined}
                className={'rounded-xl p-3 leading-relaxed whitespace-pre-wrap break-words ' +
                  (m.id === view.match ? 'border border-amber-400/30 bg-amber-400/5' : '')}>
                <p className="mb-1 text-xs text-zinc-400">{m.role === 'user' ? 'You' : 'Assistant'}
                  {m.created_at && ' · ' + new Date(m.created_at).toLocaleString()}</p>
                {m.body}
              </div>
            ))
            : hits.length ? hits.map((hit) => (
              <button key={hit.link} type="button" onClick={() => setSelected(hit.link.slice('#conversation='.length))}
                className="block w-full space-y-1 rounded-xl p-3 text-left hover:bg-white/5 focus:bg-white/5">
                <span className="flex flex-wrap items-center gap-2 text-xs text-zinc-400">
                  <span className="min-w-0 flex-1 truncate text-amber-200">{hit.title}</span>
                  {hit.archived && 'Archive · '}{hit.date && (hit.approximate ? 'Conversation date ' : '')}{hit.date}
                </span>
                {hit.before && <span className="block truncate text-xs text-zinc-500">{hit.before}</span>}
                <span className="block break-words"><b className="font-medium">{hit.role === 'user' ? 'You' : 'Assistant'} · </b>{hit.snippet}</span>
                {hit.after && <span className="block truncate text-xs text-zinc-500">{hit.after}</span>}
              </button>
            )) : (
              <p className="p-2 text-zinc-400">
                {query.trim() ? 'No matches. Try fewer words or change the dates.' : 'Search active and archived general chats. Use quotes for an exact phrase.'}
              </p>
            )}
        </div>
        {view ? (
          <div className="flex items-center justify-between gap-2 border-t border-white/10 p-4">
            <span className="text-xs text-zinc-400">{view.thread ? 'Active conversation' : 'Archived conversation'}</span>
            {view.thread && <button className={secondaryButton} onClick={() => { dialog.current?.close(); openThread(view.thread!); }}>Open chat</button>}
          </div>
        ) : !selected && (offset > 0 || next !== undefined) && (
          <div className="flex justify-between p-3">
            <button className={secondaryButton} disabled={!offset} onClick={() => setOffset(Math.max(0, offset - 20))}>Previous</button>
            <button className={secondaryButton} disabled={!next} onClick={() => next && setOffset(next)}>Next</button>
          </div>
        )}
      </div>
    </dialog>
  );
}
