import { useState } from 'react';
import { Check, NotebookText, Search, X } from 'lucide-react';
import type { NoteRef } from '../lib/api';
import { sharing } from '../lib/notes';
import { noteTitle } from '../lib/format';
import { useWorkspace } from '../lib/workspace';
import { Sheet } from './Sheet';

/** The notes attached to this chat, shown above the message box. */
export function AttachedNotes({ notes, onChange }: { notes: NoteRef[]; onChange: (ids: string[]) => void }) {
  const w = useWorkspace();
  if (!notes.length) return null;
  return (
    <ul aria-label="Notes in this chat" className="flex flex-wrap gap-2">
      {notes.map((n) => (
        <li key={n.id} className="flex items-center rounded-xl border border-line bg-surface pl-2.5 text-xs text-ink">
          <NotebookText size={14} className="shrink-0 text-dim" />
          <button
            type="button"
            title="Open note"
            className="max-w-52 truncate px-2 py-2 hover:text-ink"
            onClick={() => w.openNote(n.id)}
          >
            {noteTitle(n)}
          </button>
          <button
            type="button"
            aria-label={'Remove note from chat: ' + n.title}
            className="rounded-lg p-2 text-faint hover:text-ink"
            onClick={() => onChange(notes.filter((x) => x.id !== n.id).map((x) => x.id))}
          >
            <X size={14} />
          </button>
        </li>
      ))}
    </ul>
  );
}

export function NotePicker({
  open,
  onClose,
  attached,
  onChange,
}: {
  open: boolean;
  onClose: () => void;
  attached: string[];
  onChange: (ids: string[]) => void;
}) {
  const w = useWorkspace();
  const [query, setQuery] = useState('');
  const q = query.trim().toLowerCase();
  // Notes in every chat are already there.
  const rows = w.notes.filter(
    (n) => n.access !== 'local' && n.access !== 'always' && [n.title, w.folderTitle(n.project), n.body].join(' ').toLowerCase().includes(q),
  );
  return (
    <Sheet
      open={open}
      title="Add notes to this chat"
      onClose={() => {
        setQuery('');
        onClose();
      }}
    >
        <p className="mb-3 text-xs text-dim">Breeze reads their current text with every message in this chat.</p>
        <label className="flex items-center gap-2 rounded-xl border border-edge bg-well px-3 focus-within:border-primary/50">
          <Search size={15} className="shrink-0 text-faint" />
          <input
            type="search"
            aria-label="Search notes"
            placeholder="Search notes"
            className="min-w-0 flex-1 bg-transparent py-2.5 text-base outline-none placeholder:text-faint sm:text-sm"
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
                  'flex min-h-12 w-full items-center gap-3 rounded-xl px-3 py-2 text-left ' + (on ? 'bg-primary/10' : 'hover:bg-hover')
                }
                onClick={() => onChange(on ? attached.filter((id) => id !== n.id) : [...attached, n.id])}
              >
                <span className="min-w-0 flex-1">
                  <span className={'block truncate ' + (on ? 'text-ink' : '')}>{noteTitle(n)}</span>
                  <span className="block truncate text-xs text-faint">
                    {[w.folderTitle(n.project), sharing(n.access) === 'general' && 'Chats in its folder can find it'].filter(Boolean).join(' · ')}
                  </span>
                </span>
                {on && <Check size={16} className="shrink-0 text-accent" />}
              </button>
            );
          })}
          {!rows.length && <p className="p-3 text-dim">{q ? 'No matching notes.' : 'No notes to add yet. Write one in Library.'}</p>}
        </div>
    </Sheet>
  );
}
