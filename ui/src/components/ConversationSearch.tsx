import { useEffect, useRef, useState } from 'react';
import { ArrowLeft, CalendarDays, Search, X } from 'lucide-react';
import type { ConversationHit, ConversationView, Project } from '../lib/api';
import { useWorkspace } from '../lib/workspace';
import { errorMessage } from '../lib/format';
import { secondaryButton } from './Cards';
import { DateField } from './Fields';

export function ConversationSearch({
  openThread,
  folders,
  openFolder,
  activeFolder,
  openFile,
}: {
  openThread: (id: string) => void;
  folders: Project[];
  openFolder: (name: string) => void;
  activeFolder?: string;
  openFile?: (folder: string, path: string) => void;
}) {
  const { client, state, notes, openNote, openArtifact, folderTitle } = useWorkspace();
  const dialog = useRef<HTMLDialogElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const match = useRef<HTMLDivElement>(null);
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [repoFiles, setRepoFiles] = useState<string[]>([]);
  const q = query.trim().toLowerCase();
  const matchedFiles =
    activeFolder && openFile && q
      ? repoFiles
          .filter((p) => p.toLowerCase().includes(q))
          .slice(0, 6)
          .map((p) => ({ title: p, label: folderTitle(activeFolder), open: () => openFile(activeFolder, p) }))
      : [];
  const results = [
    ...matchedFiles,
    ...folders.map((f) => ({ title: folderTitle(f.name), label: 'Folder', open: () => openFolder(f.name) })),
    ...notes.map((n) => ({ title: n.title, label: folderTitle(n.project) || 'Note', open: () => openNote(n.id) })),
    ...(state?.artifacts ?? []).map((a) => ({ title: a.title, label: 'Page', open: () => openArtifact(a.slug) })),
  ]
    .filter((r) => r.title.toLowerCase().includes(q))
    .slice(0, 9);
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
    const link = (e?: Event) => {
      const hash = window.location.hash;
      if (hash !== '#search' && !/^#conversation=[a-f0-9]{32}$/.test(hash)) return;
      show(hash === '#search' ? '' : hash.slice('#conversation='.length));
      // Following a link added a history entry. Drop it, so Back still leaves this screen.
      if (e) history.back();
      else history.replaceState(null, '', location.pathname + location.search);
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
    if (!open || !activeFolder) {
      setRepoFiles([]);
      return;
    }
    let live = true;
    client.folderFiles(activeFolder).then(
      (res) => {
        if (live) setRepoFiles(res.files || []);
      },
      () => {
        if (live) setRepoFiles([]);
      },
    );
    return () => {
      live = false;
    };
  }, [open, activeFolder, client]);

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
    const timer = setTimeout(
      async () => {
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
      },
      selected ? 0 : 200,
    );
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [open, query, from, to, offset, selected, client]);

  useEffect(() => {
    if (view) match.current?.scrollIntoView({ block: 'center' });
  }, [view]);

  return (
    <dialog
      ref={dialog}
      aria-label="Conversation search"
      onClose={() => {
        setOpen(false);
        setSelected('');
        setView(undefined);
      }}
      className="m-auto w-[min(94vw,42rem)] rounded-2xl border border-edge bg-surface text-sm text-ink shadow-2xl backdrop:bg-scrim"
    >
      <div className="flex max-h-[85dvh] flex-col">
        <div className="flex items-center gap-3 border-b border-line p-4">
          {selected ? (
            <>
              <button type="button" onClick={() => setSelected('')} aria-label="Back to search">
                <ArrowLeft size={18} />
              </button>
              <h2 className="flex-1 truncate font-semibold">{view?.title || 'Conversation'}</h2>
            </>
          ) : (
            <>
              <Search className="size-4 shrink-0 text-dim" />
              <input
                type="search"
                ref={input}
                aria-label="Search messages"
                placeholder="Search chats, files, notes and pages…"
                value={query}
                className="min-w-0 flex-1 bg-transparent text-base outline-none"
                onChange={(e) => {
                  setQuery(e.target.value);
                  setOffset(0);
                }}
              />
              <button
                type="button"
                aria-expanded={dates}
                aria-label="Filter by date"
                title="Filter by date"
                onClick={() => setDates(!dates)}
                className={dates || from || to ? 'text-ink' : 'text-dim'}
              >
                <CalendarDays size={17} />
              </button>
            </>
          )}
          <button aria-label="Close search" onClick={() => dialog.current?.close()}>
            <X size={18} />
          </button>
        </div>
        {!selected && dates && (
          <div className="flex flex-wrap items-center gap-3 px-4 pt-3 text-xs text-dim">
            From{' '}
            <DateField
              aria-label="From"
              placeholder="any day"
              value={from}
              onChange={(day) => {
                setFrom(day);
                setOffset(0);
              }}
            />
            through{' '}
            <DateField
              aria-label="Through"
              placeholder="any day"
              value={to}
              onChange={(day) => {
                setTo(day);
                setOffset(0);
              }}
            />
            <button
              type="button"
              className="link"
              onClick={() => {
                setFrom('');
                setTo('');
                setOffset(0);
              }}
            >
              Clear dates
            </button>
          </div>
        )}
        <div className="min-h-0 space-y-2 overflow-auto p-3" key={selected || offset}>
          {!selected &&
            !from &&
            !to &&
            results.map((r, i) => (
              <button
                key={i}
                type="button"
                className="flex w-full items-center gap-4 rounded-lg p-3 text-left hover:bg-hover"
                onClick={() => {
                  dialog.current?.close();
                  r.open();
                }}
              >
                <span className="min-w-0 flex-1 truncate">{r.title}</span>
                <span className="text-xs text-dim">{r.label}</span>
              </button>
            ))}
          {problem ? (
            <p role="alert" className="p-2 text-danger">
              {problem}
            </p>
          ) : loading ? (
            <p className="p-2 text-dim">Loading…</p>
          ) : selected ? (
            view?.messages.map((m) => (
              <div
                key={m.id}
                ref={m.id === view.match ? match : undefined}
                className={
                  'rounded-xl p-3 leading-relaxed whitespace-pre-wrap break-words ' +
                  (m.id === view.match ? 'border border-primary/30 bg-primary/5' : '')
                }
              >
                <p className="mb-1 text-xs text-dim">
                  {m.role === 'user' ? 'You' : 'Assistant'}
                  {m.created_at && ' · ' + new Date(m.created_at).toLocaleString()}
                </p>
                {m.body}
              </div>
            ))
          ) : hits.length ? (
            hits.map((hit) => (
              <button
                key={hit.link}
                type="button"
                onClick={() => setSelected(hit.link.slice('#conversation='.length))}
                className="block w-full space-y-1 rounded-xl p-3 text-left hover:bg-hover focus:bg-hover"
              >
                <span className="flex flex-wrap items-center gap-2 text-xs text-dim">
                  <span className="min-w-0 flex-1 truncate text-ink">{hit.title}</span>
                  {hit.archived && 'Archive · '}
                  {hit.date && (hit.approximate ? 'Conversation date ' : '')}
                  {hit.date}
                </span>
                {hit.before && <span className="block truncate text-xs text-faint">{hit.before}</span>}
                <span className="block break-words">
                  <b className="font-medium">{hit.role === 'user' ? 'You' : 'Assistant'} · </b>
                  {hit.snippet}
                </span>
                {hit.after && <span className="block truncate text-xs text-faint">{hit.after}</span>}
              </button>
            ))
          ) : (
            <p className="p-2 text-dim">
              {query.trim()
                ? 'No matches. Try fewer words or change the dates.'
                : 'Search active and archived general chats. Use quotes for an exact phrase.'}
            </p>
          )}
        </div>
        {view ? (
          <div className="flex items-center justify-between gap-2 border-t border-line p-4">
            <span className="text-xs text-dim">{view.thread ? 'Active conversation' : 'Archived conversation'}</span>
            {view.thread && (
              <button
                className={secondaryButton}
                onClick={() => {
                  dialog.current?.close();
                  openThread(view.thread!);
                }}
              >
                Open chat
              </button>
            )}
          </div>
        ) : (
          !selected &&
          (offset > 0 || next !== undefined) && (
            <div className="flex justify-between p-3">
              <button className={secondaryButton} disabled={!offset} onClick={() => setOffset(Math.max(0, offset - 20))}>
                Previous
              </button>
              <button className={secondaryButton} disabled={!next} onClick={() => next && setOffset(next)}>
                Next
              </button>
            </div>
          )
        )}
      </div>
    </dialog>
  );
}
