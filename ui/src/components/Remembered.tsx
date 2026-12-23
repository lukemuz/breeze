import { useState } from 'react';
import { UserRound } from 'lucide-react';
import type { MemoryChange } from '../lib/api';
import { errorMessage } from '../lib/format';
import { useWorkspace } from '../lib/workspace';

export function changeText(c: MemoryChange) {
  if (!c.added) return 'Forgot: ' + c.removed;
  return (c.removed ? 'Updated: ' : 'Remembered: ') + c.added;
}

/** Shows what a reply changed in About me, with a way back. */
export function Remembered({ changes }: { changes: MemoryChange[] }) {
  const w = useWorkspace();
  const [busy, setBusy] = useState('');
  const undo = async (id: string) => {
    setBusy(id);
    try {
      await w.client.undoMemory('profile', id);
    } catch (err) {
      w.notify(errorMessage(err, 'Could not undo this'));
    } finally {
      setBusy('');
      w.refresh();
    }
  };
  return (
    <ul aria-label="Saved to About me" className="mt-2 space-y-1 text-xs text-zinc-400">
      {changes.map((c) => (
        <li key={c.id} className="flex items-start gap-2">
          <UserRound size={13} className="mt-1 shrink-0 text-amber-300/80" />
          <button
            type="button"
            title="Open About me"
            className={'min-h-6 text-left break-words hover:text-zinc-200 ' + (c.undone ? 'text-zinc-500 line-through' : '')}
            onClick={() => w.openNote('memory:profile')}
          >
            {changeText(c)}
          </button>
          {!c.undone && (
            <button type="button" className="min-h-6 shrink-0 px-1 text-amber-300" disabled={!!busy} onClick={() => void undo(c.id)}>
              Undo
            </button>
          )}
        </li>
      ))}
    </ul>
  );
}
