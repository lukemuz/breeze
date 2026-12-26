import { FileText, Layers, X } from 'lucide-react';
import { useState } from 'react';
import type { ModelChoice, Note, Work, BreezeState } from '../lib/api';
import { agentLimits, isAgent, modelKey, modelName, providerName } from '../lib/models';
import { useWorkspace } from '../lib/workspace';
import { Sheet } from './Sheet';
import { primaryButton, secondaryButton } from './Cards';

export type Review = { work: Work; files: string[]; answer: (ok: boolean) => void };

export function useSharing(
  state: BreezeState | null,
  notes: Note[],
  folder: string,
  workspace: boolean,
  auto: boolean,
  note: Note | undefined,
  file: { path: string; data: { revision?: string; diff?: string } } | undefined,
) {
  const [review, setReview] = useState<Review>();
  const live = notes.filter(
    (n) =>
      (n.project === folder && n.access === 'always') ||
      n.id === note?.id ||
      (state?.chat_notes?.some((a) => a.id === n.id) && n.access !== 'local'),
  );
  const workFor = async (model?: ModelChoice, files: string[] = []): Promise<Work | undefined> => {
    const destination = model ?? state?.chat_model;
    if (!destination) return;
    const work: Work = {
      folder,
      agent_workspace: isAgent(destination.provider) && workspace,
      agent_auto: auto && destination.provider === state?.chat_model?.provider && isAgent(destination.provider),
      destination,
      diff: !!file?.data.diff,
      references: Object.fromEntries(live.map((n) => [n.id, n.revision])),
      note: note?.id,
      file: file?.path,
      revision: note?.revision || file?.data.revision,
    };
    const last = state?.messages
      .slice()
      .reverse()
      .find((m) => m.model)?.model;
    const changed = last ? modelKey(last) !== modelKey(destination) : !!(live.length || state?.messages.length);
    if (file || changed) {
      const ok = await new Promise<boolean>((answer) => setReview({ work, files, answer }));
      setReview(undefined);
      if (!ok) return;
      work.shared = true;
    }
    return work;
  };
  return { review, live, workFor };
}

export function Using({
  fresh,
  live,
  target,
  file,
  folder,
  show,
  clear,
  review,
  artifact,
}: {
  live: Note[];
  target?: Note;
  file?: string;
  folder: string;
  show: () => void;
  clear: () => void;
  review?: Review;
  artifact?: string;
  fresh: () => void;
}) {
  const { state, notes, folderTitle, folders } = useWorkspace();
  const [open, setOpen] = useState(false);
  const model = review?.work.destination ?? state?.chat_model;
  const close = () => {
    setOpen(false);
    review?.answer(false);
  };
  const links = folders.filter((p) => p.linked && (folder ? p.name === folder : !p.parent));
  const named = target?.title || file;
  const count = live.length + Number(!!file) + Number(!!artifact);
  const searchable = notes.filter((n) => n.project === folder && n.access === 'general' && !live.includes(n));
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
            <button aria-label="Remove current document" className="p-2" onClick={clear}>
              <X size={14} />
            </button>
          </>
        )}
        <button
          className="ml-auto flex shrink-0 items-center gap-1.5 rounded-lg px-2 py-1.5 hover:bg-hover"
          aria-label={count ? 'Using ' + count + (count === 1 ? ' item' : ' items') : 'Context'}
          onClick={() => setOpen(true)}
        >
          <Layers size={14} />
          <span className={count ? '' : 'context-label'}>{count ? 'Using ' + count + ' item' + (count === 1 ? '' : 's') : 'Context'}</span>
        </button>
      </div>
      <Sheet open={open || !!review} title={review ? 'Review before sending' : 'What Breeze can use'} onClose={close}>
        <div className="space-y-4 overflow-auto py-2 leading-6">
          {model && (
            <div className="font-medium text-strong">
              {modelName(model)} · {providerName(model.provider)}
            </div>
          )}
          {isAgent(model?.provider) ? (
            <p className="text-soft">
              This agent receives the conversation as text, About me and shared documents. Earlier messages may be shortened. It can save a
              separate session on the host.
            </p>
          ) : (
            <p className="text-soft">
              This conversation, including earlier attachments, tool results and any summary, plus About me. The chosen model may also
              summarize older messages.
            </p>
          )}
          {isAgent(model?.provider) && links.length > 0 && (
            <p className="text-soft">
              {folder && links[0].agent_workspace
                ? 'The agent works in ' + folderTitle(folder) + ' and can use its own tools.'
                : 'The agent receives linked names and paths for browsing. ' + links.map((p) => p.title).join(', ') + '.'}
              {' '}Its permission rules apply. {review?.work.agent_auto && 'The agent reviews actions for you.'}
            </p>
          )}
          {count > 0 && (
            <ul className="divide-y divide-line rounded-xl border border-line px-3">
              {live.map((n) => (
                <li key={n.id} className="py-2">
                  {n.title} <span className="text-xs text-dim">· {n.access === 'always' ? 'Folder context' : 'Live document'}</span>
                </li>
              ))}
              {file && (
                <li className="break-words py-2">
                  {file} · Current file{review?.work.diff ? ' and Git changes' : ''}, read only
                </li>
              )}
              {artifact && <li className="py-2">{artifact} · Artifact</li>}
            </ul>
          )}
          {!!review?.files.length && <p>Attached snapshots · {review.files.join(', ')}</p>}
          {isAgent(model?.provider) ? (
            <p className="text-dim">{agentLimits}</p>
          ) : (
            <p className="text-dim">
              Breeze can search chats and shared work in {folderTitle(folder) || 'the Library root'}
              {searchable.length
                ? ' including ' +
                  searchable
                    .slice(0, 4)
                    .map((n) => n.title)
                    .join(', ')
                : ''}
              . Other folders, unshared notes and other files stay outside this search.
            </p>
          )}
          <p className="text-xs text-dim">
            Earlier replies may quote removed items. Start a new chat for a clean history. Connected tools and approved coding jobs may send
            data to their own services.
          </p>
          {!review && (
            <button
              className={secondaryButton}
              onClick={() => {
                close();
                fresh();
              }}
            >
              New chat here
            </button>
          )}
          {review && (
            <div className="flex justify-end gap-2">
              <button className={secondaryButton} onClick={close}>
                Cancel
              </button>
              <button className={primaryButton} onClick={() => review.answer(true)}>
                Share and send
              </button>
            </div>
          )}
        </div>
      </Sheet>
    </>
  );
}
