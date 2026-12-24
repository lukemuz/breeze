import { useState } from 'react';
import { LayoutDashboard, NotebookText } from 'lucide-react';
import type { SavedChange } from '../lib/api';
import { errorMessage } from '../lib/format';
import { useWorkspace } from '../lib/workspace';

/** Shows what a reply saved, with a way back. */
export function Saved({ changes }: { changes: SavedChange[] }) {
  const w = useWorkspace();
  const [busy, setBusy] = useState('');
  const undo = async (id: string) => {
    setBusy(id);
    try {
      await w.client.undoSave(w.state?.session_id ?? '', id);
    } catch (err) {
      w.notify(errorMessage(err, 'Could not undo this'));
    } finally {
      setBusy('');
      void w.reload();
      w.refresh();
    }
  };
  return (
    <ul aria-label="Saved changes" className="mt-2 space-y-1 text-xs text-dim">
      {changes.map((c) => {
        const Icon = c.kind === 'dashboard' ? LayoutDashboard : NotebookText;
        return (
          <li key={c.id} className="flex items-start gap-2">
            <Icon size={13} className="mt-1.5 shrink-0 text-dim" />
            <button
              type="button"
              disabled={c.undone && c.action === 'Created'}
              className={'min-h-6 py-0.5 text-left break-words ' + (c.undone ? 'text-faint line-through' : 'hover:text-ink')}
              onClick={() => (c.kind === 'dashboard' ? w.openArtifact(c.target) : w.openNote(c.target))}
            >
              {c.action} <span className={c.undone ? '' : 'text-ink'}>{c.title}</span>
            </button>
            {!c.undone && (
              <button type="button" className="min-h-6 shrink-0 px-1 link" disabled={!!busy} onClick={() => void undo(c.id)}>
                Undo
              </button>
            )}
          </li>
        );
      })}
    </ul>
  );
}
