import { useEffect, useState } from 'react';
import { Check, Pencil, Plus, Trash2, X } from 'lucide-react';
import type { MemoryChange, MemoryDoc } from '../../lib/api';
import { errorMessage, relativeTime } from '../../lib/format';
import { aboutLines, editAbout } from '../../lib/notes';
import { useWorkspace } from '../../lib/workspace';
import { inputClass, primaryButton, secondaryButton } from '../Cards';
import { changeText } from '../Remembered';

const iconButton = 'shrink-0 rounded-lg p-2 text-zinc-500 hover:bg-white/5 hover:text-zinc-100 disabled:opacity-40';

/** What every chat knows about the user, one fact per row. */
export function AboutMe({ doc, onDirty }: { doc: MemoryDoc; onDirty: (dirty: boolean) => void }) {
  const w = useWorkspace();
  const [adding, setAdding] = useState('');
  const [editing, setEditing] = useState<{ line: number; text: string }>();
  const [raw, setRaw] = useState<{ text: string; revision: string }>();
  const [busy, setBusy] = useState(false);
  const [changes, setChanges] = useState<MemoryChange[]>([]);
  useEffect(() => {
    let live = true;
    w.client.memoryChanges(doc.key).then(
      (list) => live && setChanges(list),
      () => {},
    );
    return () => {
      live = false;
    };
  }, [w.client, doc.key, doc.revision]);
  useEffect(() => {
    onDirty(!!adding.trim() || !!editing || (!!raw && raw.text !== doc.content));
  }, [adding, editing, raw, doc.content, onDirty]);
  const run = async (action: () => Promise<unknown>) => {
    if (busy) return false;
    setBusy(true);
    try {
      await action();
      return true;
    } catch (err) {
      w.notify(errorMessage(err, 'Could not update About me'));
      return false;
    } finally {
      setBusy(false);
      w.refresh();
    }
  };
  const save = (content: string, revision = doc.revision) => run(() => w.client.saveMemory(doc.key, content, revision));
  const lines = aboutLines(doc.content);
  return (
    <>
      <header>
        <h1 className="text-2xl font-semibold">About me</h1>
        <p className="mt-2 text-sm leading-6 text-zinc-400">
          Every chat knows this, whichever model you use. Breeze adds to it as you talk and shows you each change with an Undo button. You
          can edit anything here.
        </p>
      </header>
      {raw ? (
        <>
          <textarea
            autoFocus
            aria-label="About me text"
            className={inputClass + ' min-h-72 flex-1 font-mono text-sm leading-6'}
            disabled={busy}
            value={raw.text}
            onChange={(e) => setRaw({ ...raw, text: e.target.value })}
          />
          <div className="flex justify-end gap-2">
            <button type="button" className={secondaryButton} disabled={busy} onClick={() => setRaw(undefined)}>
              Cancel
            </button>
            <button
              type="button"
              className={primaryButton}
              disabled={busy}
              onClick={async () => {
                if (await save(raw.text, raw.revision)) setRaw(undefined);
              }}
            >
              Save
            </button>
          </div>
        </>
      ) : (
        <>
          <form
            className="flex gap-2"
            onSubmit={async (e) => {
              e.preventDefault();
              if (adding.trim() && (await save(editAbout(doc.content, undefined, adding)))) setAdding('');
            }}
          >
            <input
              className={inputClass}
              aria-label="Add something about you"
              placeholder={lines.length ? 'Add something…' : 'e.g. I’m vegetarian and live in Lisbon'}
              value={adding}
              onChange={(e) => setAdding(e.target.value)}
            />
            <button className={primaryButton} disabled={busy || !adding.trim()}>
              <Plus size={15} />
              Add
            </button>
          </form>
          <ul className="divide-y divide-white/5">
            {lines.map(({ line, text, heading }) => (
              <li key={line} className="flex items-start gap-1 py-1">
                {editing?.line === line ? (
                  <form
                    className="flex flex-1 items-center gap-1"
                    onSubmit={async (e) => {
                      e.preventDefault();
                      if (await save(editAbout(doc.content, line, editing.text))) setEditing(undefined);
                    }}
                  >
                    <input
                      autoFocus
                      aria-label="Edit entry"
                      className={inputClass}
                      value={editing.text}
                      onChange={(e) => setEditing({ line, text: e.target.value })}
                      onKeyDown={(e) => e.key === 'Escape' && setEditing(undefined)}
                    />
                    <button className={iconButton} aria-label="Save entry" disabled={busy || !editing.text.trim()}>
                      <Check size={16} />
                    </button>
                    <button type="button" className={iconButton} aria-label="Cancel edit" onClick={() => setEditing(undefined)}>
                      <X size={16} />
                    </button>
                  </form>
                ) : (
                  <>
                    <span
                      className={'min-w-0 flex-1 py-2 text-[15px] leading-6 break-words ' + (heading ? 'font-semibold' : 'text-zinc-200')}
                    >
                      {text}
                    </span>
                    <button type="button" className={iconButton} aria-label={'Edit: ' + text} onClick={() => setEditing({ line, text })}>
                      <Pencil size={15} />
                    </button>
                    <button
                      type="button"
                      className={iconButton}
                      aria-label={'Delete: ' + text}
                      disabled={busy}
                      onClick={() => void save(editAbout(doc.content, line, ''))}
                    >
                      <Trash2 size={15} />
                    </button>
                  </>
                )}
              </li>
            ))}
          </ul>
          {!lines.length && <p className="text-sm text-zinc-500">Nothing here yet. Add a fact above, or just start chatting.</p>}
          <div className="flex flex-wrap items-start gap-x-6 gap-y-2 border-t border-white/5 pt-3 text-xs text-zinc-400">
            <button
              type="button"
              className="py-1 hover:text-amber-300"
              onClick={() => setRaw({ text: doc.content, revision: doc.revision })}
            >
              Edit as text
            </button>
            {changes.length > 0 && (
              <details className="min-w-0 flex-1">
                <summary className="w-fit cursor-pointer py-1 hover:text-amber-300">What Breeze changed</summary>
                <ul className="mt-2 max-h-72 space-y-2 overflow-y-auto">
                  {changes.slice(0, 50).map((c) => (
                    <li key={c.id} className="flex flex-wrap items-baseline gap-x-2">
                      <span className={'break-words ' + (c.undone ? 'text-zinc-500 line-through' : 'text-zinc-300')}>{changeText(c)}</span>
                      <span className="text-zinc-500">{relativeTime(c.at)}</span>
                      {!c.undone && (
                        <button
                          type="button"
                          className="text-amber-300"
                          disabled={busy}
                          onClick={() => void run(() => w.client.undoMemory(doc.key, c.id))}
                        >
                          Undo
                        </button>
                      )}
                    </li>
                  ))}
                </ul>
              </details>
            )}
          </div>
        </>
      )}
    </>
  );
}
