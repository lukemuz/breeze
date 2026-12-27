import { useCallback, useEffect, useState } from 'react';
import { ChevronRight, FileDiff, X } from 'lucide-react';
import { Bar } from '../calm/Bar';
import type { FileChange, ProjectChanges } from '../lib/api';
import { errorMessage } from '../lib/format';
import { useWorkspace } from '../lib/workspace';
import { paneIcon } from './ArtifactPane';
import { inputClass, primaryButton, secondaryButton } from './Cards';
import { Diff } from './Diff';
import { Sheet } from './Sheet';

const files = (n: number) => `${n} changed ${n === 1 ? 'file' : 'files'}`;

/** Opens everything that changed in a project, or in a task's separate copy. */
export function Changes({ folder, session, onOpen }: { folder: string; session?: string; onOpen?: () => void }) {
  const w = useWorkspace();
  const copy = !!session && !!w.state?.threads?.find((t) => t.id === session)?.copy;
  const [changes, setChanges] = useState<ProjectChanges>();
  const [open, setOpen] = useState(false);
  const load = useCallback(
    () =>
      w.client.changes(copy ? { session: session! } : { folder }).then(setChanges, (err) => {
        setChanges(undefined);
        return errorMessage(err, 'Could not read the changes');
      }),
    [w.client, folder, session, copy],
  );
  // Look again after each step here, and when the user comes back from an editor.
  const moment = `${w.state?.chat_busy} ${w.state?.messages.length}`;
  useEffect(() => {
    void load();
    const back = () => void load();
    window.addEventListener('focus', back);
    return () => window.removeEventListener('focus', back);
  }, [load, moment]);
  const count = (changes?.files.length ?? 0) + (changes?.more ?? 0);
  if (!changes?.git || (!count && !copy && !open)) return null;
  const title = copy ? 'Changes in this separate copy' : 'Changes in ' + w.folderTitle(folder);
  return (
    <>
      <button
        type="button"
        aria-label={(copy ? 'Separate copy, ' : '') + files(count)}
        className={'changes inline-flex shrink-0 items-center gap-1.5 rounded-lg px-2 py-1 text-xs hover:bg-hover hover:text-ink ' + (copy ? 'text-accent' : 'text-dim')}
        onClick={() => {
          void load();
          if (onOpen) onOpen();
          else setOpen(true);
        }}
      >
        <FileDiff size={14} className="shrink-0" />
        <span className="hidden sm:inline">{copy ? `Separate copy · ${files(count)}` : files(count)}</span>
        <span className="sm:hidden">{copy ? `Copy · ${count}` : count}</span>
      </button>
      {!onOpen && (
        <Sheet open={open} wide title={title} onClose={() => setOpen(false)}>
          <Review changes={changes} folder={folder} session={copy ? session! : ''} reload={load} close={() => setOpen(false)} />
        </Sheet>
      )}
    </>
  );
}

/** Docked diff & commit pane rendered in the side canvas beside a chat. */
export function ChangesPane({
  folder,
  session,
  bar,
  onClose,
}: {
  folder: string;
  session?: string;
  bar?: HTMLElement | null;
  onClose: () => void;
}) {
  const w = useWorkspace();
  const copy = !!session && !!w.state?.threads?.find((t) => t.id === session)?.copy;
  const [changes, setChanges] = useState<ProjectChanges>();
  const [problem, setProblem] = useState('');
  const load = useCallback(
    () =>
      w.client.changes(copy ? { session: session! } : { folder }).then(
        (res) => {
          setChanges(res);
          setProblem('');
        },
        (err) => {
          setProblem(errorMessage(err, 'Could not read the changes'));
        },
      ),
    [w.client, folder, session, copy],
  );
  const moment = `${w.state?.chat_busy} ${w.state?.messages.length}`;
  useEffect(() => {
    void load();
    const back = () => void load();
    window.addEventListener('focus', back);
    return () => window.removeEventListener('focus', back);
  }, [load, moment]);
  const title = copy ? 'Changes in separate copy' : 'Changes in ' + w.folderTitle(folder);
  const closeButton = (
    <button type="button" aria-label="Close changes" title="Close" className={paneIcon} onClick={onClose}>
      <X size={18} />
    </button>
  );
  return (
    <section aria-label={title} className="flex min-h-0 flex-1 flex-col">
      {bar !== undefined ? (
        <Bar into={bar} title={title}>
          {closeButton}
        </Bar>
      ) : (
        <header className="flex h-12 shrink-0 items-center gap-2 border-b border-line px-4">
          <FileDiff size={15} className="shrink-0 text-dim" />
          <h2 className="min-w-0 flex-1 truncate text-sm font-medium text-ink">{title}</h2>
          {closeButton}
        </header>
      )}
      <div className="flex min-h-0 flex-1 flex-col p-4">
        {problem && (
          <p role="alert" className="text-xs text-danger">
            {problem}
          </p>
        )}
        {changes ? (
          <Review changes={changes} folder={folder} session={copy ? session! : ''} reload={load} close={onClose} />
        ) : !problem ? (
          <p className="text-sm text-dim">Reading changes…</p>
        ) : null}
      </div>
    </section>
  );
}

function Review({
  changes, folder, session, reload, close,
}: {
  changes: ProjectChanges;
  folder: string;
  /** Set for a separate copy. */
  session: string;
  reload: () => Promise<unknown>;
  close: () => void;
}) {
  const w = useWorkspace();
  const [skipped, setSkipped] = useState(() => new Set(changes.files.filter((f) => f.private).map((f) => f.path)));
  const [message, setMessage] = useState('');
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  const [conflicts, setConflicts] = useState<string[]>([]);
  const [discarding, setDiscarding] = useState(false);
  const picked = changes.files.filter((f) => !skipped.has(f.path)).map((f) => f.path);
  const attempt = async (work: () => Promise<void>) => {
    setBusy(true);
    setProblem('');
    try {
      await work();
    } catch (err) {
      setProblem(errorMessage(err, 'Something went wrong'));
    }
    setBusy(false);
  };
  const commit = () =>
    attempt(async () => {
      const { commit } = await w.client.commit(folder, message, picked);
      setMessage('');
      await reload();
      w.notify('Committed as ' + commit);
      if (picked.length === changes.files.length) close();
    });
  const end = (action: 'bring' | 'combine' | 'discard') =>
    attempt(async () => {
      const result = await w.client.endCopy(session, action);
      if (action === 'bring' && result.conflicts?.length) return setConflicts(result.conflicts);
      w.refresh();
      w.notify({ bring: 'The changes are in the project', combine: 'Breeze is combining both', discard: 'Copy discarded' }[action]);
      close();
    });
  return (
    <div className="flex min-h-0 flex-col gap-3">
      <p className="text-xs text-dim">
        {session
          ? 'The project itself has none of this yet. Bringing it in changes the files there and commits nothing.'
          : changes.branch
            ? 'Not committed yet, on branch ' + changes.branch
            : 'Not committed yet'}
      </p>
      <ul className="min-h-0 flex-1 space-y-1 overflow-y-auto">
        {changes.files.map((f) => (
          <File
            key={f.path}
            file={f}
            only={changes.files.length === 1}
            picked={session ? undefined : !skipped.has(f.path)}
            onPick={(on) => {
              const next = new Set(skipped);
              if (on) next.delete(f.path);
              else next.add(f.path);
              setSkipped(next);
            }}
          />
        ))}
        {!!changes.more && <li className="px-2 py-1 text-xs text-dim">{changes.more} more files are not listed here.</li>}
        {!changes.files.length && <li className="px-2 py-6 text-center text-dim">Nothing changed.</li>}
      </ul>
      {problem && (
        <p role="alert" className="max-h-40 overflow-y-auto text-xs whitespace-pre-wrap text-danger">
          {problem}
        </p>
      )}
      {session ? (
        <>
          {conflicts.length > 0 && (
            <p role="alert" className="text-sm text-soft">
              The project changed the same lines in {conflicts.join(', ')}, so nothing was brought in. Breeze can combine both here. You review the
              result again.
            </p>
          )}
          <div className="flex flex-wrap items-center justify-end gap-2">
            <button type="button" className={secondaryButton + (discarding ? ' text-danger' : '')} disabled={busy} onClick={() => (discarding ? void end('discard') : setDiscarding(true))}>
              {discarding ? `Discard ${files(changes.files.length)} for good` : 'Discard'}
            </button>
            <button type="button" className={primaryButton} disabled={busy || !changes.files.length} onClick={() => void end(conflicts.length ? 'combine' : 'bring')}>
              {conflicts.length ? 'Combine both' : 'Bring into the project'}
            </button>
          </div>
        </>
      ) : (
        <form
          className="flex flex-col gap-2 sm:flex-row sm:items-end"
          onSubmit={(e) => {
            e.preventDefault();
            void commit();
          }}
        >
          <textarea
            aria-label="Commit message"
            placeholder="What changed, for the commit message"
            rows={Math.min(6, message.split('\n').length)}
            className={inputClass + ' resize-none'}
            value={message}
            onChange={(e) => setMessage(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) e.currentTarget.form?.requestSubmit();
            }}
          />
          <button type="submit" className={primaryButton + ' shrink-0 justify-center py-2.5'} disabled={busy || !message.trim() || !picked.length}>
            {busy ? 'Committing…' : `Commit ${picked.length} ${picked.length === 1 ? 'file' : 'files'}`}
          </button>
        </form>
      )}
    </div>
  );
}

function File({ file, only, picked, onPick }: { file: FileChange; only: boolean; picked?: boolean; onPick: (on: boolean) => void }) {
  const [open, setOpen] = useState(only);
  const cut = file.path.lastIndexOf('/') + 1;
  return (
    <li>
      <div className="flex items-center gap-2 rounded-lg px-2 hover:bg-hover">
        {picked !== undefined && (
          <input type="checkbox" className="size-4 shrink-0 accent-primary" aria-label={'Commit ' + file.path} checked={picked} onChange={(e) => onPick(e.target.checked)} />
        )}
        <button type="button" aria-expanded={open} className="flex min-h-9 min-w-0 flex-1 items-center gap-1.5 text-left" onClick={() => setOpen(!open)}>
          <ChevronRight size={13} className={'shrink-0 text-faint transition-transform ' + (open ? 'rotate-90' : '')} />
          <span className="min-w-0 truncate" title={file.path}>
            <span className="text-dim">{file.path.slice(0, cut)}</span>
            {file.path.slice(cut)}
          </span>
          {file.status !== 'changed' && <span className="shrink-0 text-xs text-dim">{file.status}</span>}
          {file.private && <span className="shrink-0 text-xs text-accent">may hold passwords or keys</span>}
          <span className="ml-auto shrink-0 pl-2 font-mono text-xs">
            {file.added > 0 && <span className="text-good">+{file.added}</span>} {file.removed > 0 && <span className="text-danger">−{file.removed}</span>}
          </span>
        </button>
      </div>
      {open && <Diff text={file.diff || 'Nothing to show.'} className="my-1 max-h-[50dvh]" />}
    </li>
  );
}
