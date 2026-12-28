import { FileText, Layers, X } from 'lucide-react';
import { useState } from 'react';
import type { ModelChoice, Note, Work, BreezeState } from '../lib/api';
import { isAgent, modelName, providerName } from '../lib/models';
import { useWorkspace } from '../lib/workspace';
import { Sheet } from './Sheet';
import { secondaryButton } from './Cards';

/** What goes along with a message besides the conversation. */
export function useWork(
  state: BreezeState | null,
  notes: Note[],
  folder: string,
  place: string,
  note: Note | undefined,
  file: { folder: string; path: string; data: { revision?: string; diff?: string } } | undefined,
) {
  const live = notes.filter(
    (n) =>
      (n.access === 'always' && (!n.project || n.project === folder || n.project === place)) ||
      n.id === note?.id ||
      (state?.chat_notes?.some((a) => a.id === n.id) && n.access !== 'local'),
  );
  const workFor = (model?: ModelChoice): Work | undefined => {
    const destination = model ?? state?.chat_model;
    return (
      destination && {
        folder: file ? file.folder : note ? note.project : folder,
        destination,
        diff: !!file?.data.diff,
        note: note?.id,
        file: file?.path,
        revision: note?.revision || file?.data.revision,
      }
    );
  };
  return { live, workFor };
}

export function Using({
  fresh,
  live,
  target,
  file,
  folder,
  place,
  show,
  clear,
  artifact,
}: {
  live: Note[];
  target?: Note;
  file?: string;
  folder: string;
  /** The linked folder it works in. */
  place: string;
  show: () => void;
  clear: () => void;
  artifact?: string;
  fresh: () => void;
}) {
  const { state, notes, folderTitle, folders } = useWorkspace();
  const [open, setOpen] = useState(false);
  const model = state?.chat_model;
  const close = () => setOpen(false);
  const links = folders.filter((p) => p.linked && (!p.parent || p.name === place));
  const named = target?.title || file;
  const count = live.length + Number(!!file) + Number(!!artifact);
  // Notes that every chat reads go without saying.
  const chosen = count - live.filter((n) => n.access === 'always' && n.id !== target?.id).length;
  const searchable = notes.filter((n) => (!folder || n.project === folder) && n.access === 'general' && !live.includes(n)).length;
  return (
    <>
      <div className="context-controls flex min-w-0 items-center gap-1 text-xs text-dim">
        {named && (
          <>
            <button
              className="flex min-w-0 items-center gap-1.5 rounded-lg bg-active px-2 py-1.5 text-soft hover:text-strong"
              onClick={show}
            >
              <FileText size={14} className="shrink-0" />
              <span className="truncate">{named}</span>
              <span className="shrink-0 text-faint">{file ? '· Preview' : '· Live'}</span>
            </button>
            <button aria-label={'Remove current ' + (file ? 'file' : 'note')} className="p-2" onClick={clear}>
              <X size={14} />
            </button>
          </>
        )}
        <button
          className="ml-auto flex shrink-0 items-center gap-1.5 rounded-lg px-2 py-1.5 hover:bg-hover"
          aria-label={chosen ? 'Using ' + chosen + (chosen === 1 ? ' item' : ' items') : 'Context'}
          onClick={() => setOpen(true)}
        >
          <Layers size={14} />
          <span className={chosen ? '' : 'context-label'}>{chosen ? 'Using ' + chosen + ' item' + (chosen === 1 ? '' : 's') : 'Context'}</span>
        </button>
      </div>
      <Sheet open={open} title="What Breeze can use" onClose={close}>
        <div className="space-y-4 overflow-auto py-2 leading-6">
          {model && (
            <div className="font-medium text-strong">
              {modelName(model)} · {providerName(model.provider)}
            </div>
          )}
          <p className="text-soft">This conversation, with its attachments and results, goes to the model you choose.</p>
          {count > 0 && (
            <div>
              <h3 className="mb-1 text-xs font-medium text-dim">Read with every message</h3>
              <ul className="divide-y divide-line rounded-xl border border-line px-3">
                {live.map((n) => (
                  <li key={n.id} className="flex items-baseline gap-3 py-2">
                    <span className="min-w-0 flex-1 truncate">{n.title}</span>
                    <span className="shrink-0 text-xs text-dim">
                      {n.id === target?.id ? 'Open beside the chat' : n.access === 'always' ? 'In every chat' : 'Attached here'}
                    </span>
                  </li>
                ))}
                {file && (
                  <li className="flex items-baseline gap-3 py-2">
                    <span className="min-w-0 flex-1 break-words">{file}</span>
                    <span className="shrink-0 text-xs text-dim">Open beside the chat</span>
                  </li>
                )}
                {artifact && (
                  <li className="flex items-baseline gap-3 py-2">
                    <span className="min-w-0 flex-1 truncate">{artifact}</span>
                    <span className="shrink-0 text-xs text-dim">Artifact</span>
                  </li>
                )}
              </ul>
            </div>
          )}
          <div>
            <h3 className="mb-1 text-xs font-medium text-dim">Looked up when it helps</h3>
            <ul className="list-disc space-y-1 pl-5 text-soft">
              <li>
                {folder ? 'Chats and artifacts in ' + folderTitle(folder) : 'All your chats and artifacts'}, and {searchable}{' '}
                {searchable === 1 ? 'other note' : 'other notes'}
              </li>
              {links.length > 0 && (
                <li>
                  Files in {links.map((p) => p.title).join(', ')}
                  {place ? `. It works in ${folderTitle(place)} now and asks before it goes to another.` : '. It asks you before it works in one.'}
                </li>
              )}
              <li>The web, and the services you connected</li>
            </ul>
          </div>
          {isAgent(model?.provider) && (
            <p className="text-xs text-dim">{modelName(model)} also uses its own tools and settings, and may keep its own history.</p>
          )}
          <button
            className={secondaryButton}
            onClick={() => {
              close();
              fresh();
            }}
          >
            New chat here
          </button>
        </div>
      </Sheet>
    </>
  );
}
