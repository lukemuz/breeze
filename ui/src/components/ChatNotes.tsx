import { useRef, useState } from 'react';
import { Check, NotebookText, Search, X } from 'lucide-react';
import type { NoteRef } from '../lib/api';
import { sharing } from '../lib/notes';
import { useWorkspace } from '../lib/workspace';

/** The notes attached to this chat, shown above the message box. */
export function AttachedNotes({ notes, onChange }: { notes: NoteRef[]; onChange: (ids: string[]) => void }) {
  const w = useWorkspace();
  if (!notes.length) return null;
  return (
    <ul aria-label="Notes in this chat" className="flex flex-wrap gap-2">
      {notes.map((n) => (
        <li key={n.id} className="flex items-center rounded-xl border border-zinc-800 bg-[#14161b] pl-2.5 text-xs text-zinc-200">
          <NotebookText size={14} className="shrink-0 text-amber-300" />
          <button
            type="button"
            title="Open note"
            className="max-w-52 truncate px-2 py-2 hover:text-amber-200"
            onClick={() => w.openNote(n.id)}
          >
            {n.title}
          </button>
          <button
            type="button"
            aria-label={'Remove note from chat: ' + n.title}
            className="rounded-lg p-2 text-zinc-500 hover:text-zinc-100"
            onClick={() => onChange(notes.filter((x) => x.id !== n.id).map((x) => x.id))}
          >
            <X size={14} />
          </button>
        </li>
      ))}
    </ul>
  );
}

/** Opens from outside through `ref.showModal()`. */
export function NotePicker({
  dialog,
  attached,
  onChange,
}: {
  dialog: React.RefObject<HTMLDialogElement | null>;
  attached: string[];
  onChange: (ids: string[]) => void;
}) {
  const w = useWorkspace();
  const [query, setQuery] = useState('');
  const input = useRef<HTMLInputElement>(null);
  const q = query.trim().toLowerCase();
  // Notes in every chat are already there.
  const rows = w.notes.filter(
    (n) => n.access !== 'local' && n.access !== 'always' && [n.title, n.project, n.body].join(' ').toLowerCase().includes(q),
  );
  const close = () => dialog.current?.close();
  return (
    <dialog
      ref={dialog}
      aria-label="Add notes to this chat"
      onClose={() => setQuery('')}
      onClick={(e) => e.target === e.currentTarget && close()}
      className="mx-auto mt-auto mb-0 w-full max-w-full rounded-t-2xl border border-zinc-700 bg-[#14161b] text-left text-sm text-zinc-100 backdrop:bg-black/70 sm:mb-auto sm:w-[30rem] sm:rounded-2xl"
    >
      <div className="flex max-h-[75dvh] flex-col p-4 pb-safe">
        <div className="mb-1 flex items-center justify-between">
          <h2 className="text-base font-semibold">Add notes to this chat</h2>
          <button type="button" aria-label="Close" className="rounded-lg p-2 hover:bg-white/5" onClick={close}>
            <X size={18} />
          </button>
        </div>
        <p className="mb-3 text-xs text-zinc-400">Breeze reads their current text with every message in this chat.</p>
        <label className="flex items-center gap-2 rounded-xl border border-zinc-700 bg-black/20 px-3 focus-within:border-amber-500/50">
          <Search size={15} className="shrink-0 text-zinc-500" />
          <input
            ref={input}
            type="search"
            aria-label="Search notes"
            placeholder="Search notes"
            className="min-w-0 flex-1 bg-transparent py-2.5 text-base outline-none placeholder:text-zinc-500 sm:text-sm"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
        </label>
        <div className="mt-2 min-h-24 flex-1 overflow-y-auto">
          {rows.map((n) => {
            const on = attached.includes(n.id);
            return (
              <button
                key={n.id}
                type="button"
                aria-pressed={on}
                className={
                  'flex min-h-12 w-full items-center gap-3 rounded-xl px-3 py-2 text-left ' + (on ? 'bg-amber-400/10' : 'hover:bg-white/5')
                }
                onClick={() => onChange(on ? attached.filter((id) => id !== n.id) : [...attached, n.id])}
              >
                <span className="min-w-0 flex-1">
                  <span className={'block truncate ' + (on ? 'text-amber-200' : '')}>{n.title}</span>
                  <span className="block truncate text-xs text-zinc-500">
                    {[n.project, sharing(n.access) === 'general' && 'Chats can already look this up'].filter(Boolean).join(' · ')}
                  </span>
                </span>
                {on && <Check size={16} className="shrink-0 text-amber-300" />}
              </button>
            );
          })}
          {!rows.length && <p className="p-3 text-zinc-400">{q ? 'No matching notes.' : 'No notes to add yet. Write one in Library.'}</p>}
        </div>
      </div>
    </dialog>
  );
}
