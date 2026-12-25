import { useState } from 'react';
import type { Note } from '../lib/api';
import { dayLabel, noteTitle } from '../lib/format';
import { dayKey, useWorkspace } from '../lib/workspace';

export function TaskList({ notes, all = false, limit = 100 }: { notes: Note[]; all?: boolean; limit?: number }) {
  const w = useWorkspace();
  const rows = notes
    .flatMap((n) => n.tasks.map((t) => ({ n, t })))
    .filter((r) => all || !r.t.done)
    .sort((a, b) => (a.t.due || 'z').localeCompare(b.t.due || 'z'));
  const [expanded, setExpanded] = useState(false);
  return (
    <div className="divide-y divide-line">
      {rows.slice(0, expanded ? undefined : limit).map(({ n, t }) => (
        <div key={n.id + '-' + t.line} className="flex items-center gap-3 py-2.5 text-sm">
          <input
            type="checkbox"
            checked={t.done}
            aria-label={t.text}
            onChange={() => void w.toggle(n, t)}
          />
          <button className="min-w-0 flex-1 text-left hover:text-ink" onClick={() => w.openNote(n.id)}>
            <span className={'block break-words ' + (t.done ? 'text-faint line-through' : '')}>{t.text}</span>
            {!all && <span className="block truncate text-xs text-faint">{noteTitle(n)}</span>}
          </button>
          {t.due && (
            <span className={'text-xs ' + (!t.done && t.due <= dayKey() ? 'text-accent' : 'text-dim')}>
              {dayLabel(t.due)}
            </span>
          )}
        </div>
      ))}
      {rows.length > limit && (
        <button className="pt-2 text-xs link" onClick={() => setExpanded(!expanded)}>
          {expanded ? 'Show less' : 'All ' + rows.length + ' tasks'}
        </button>
      )}
    </div>
  );
}
