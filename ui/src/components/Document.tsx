import { useEffect, useState } from 'react';
import { Archive, CheckCheck, Download, History, MoreHorizontal, Pencil, RefreshCw, Undo2 } from 'lucide-react';
import { Bar } from '../calm/Bar';
import type { Note } from '../lib/api';
import { usePins } from '../lib/pins';
import { useWorkspace } from '../lib/workspace';
import { errorMessage, relativeTime } from '../lib/format';
import { sharing } from '../lib/notes';
import { SharingSelect } from './notes/Sharing';
import { Markdown } from './Markdown';
import { Diff } from './Diff';
import { inputClass, primaryButton, secondaryButton } from './Cards';
import { paneIcon } from './ArtifactPane';
import { Menu } from './Menu';
import { Sheet } from './Sheet';
import type { FileView } from './Folders';

/** bar is where the title and actions go, if not above the text. */
export function Document({
  note,
  manage,
  onArchived,
  bar,
}: {
  note: Note;
  manage?: () => void;
  onArchived?: () => void;
  bar?: HTMLElement | null;
}) {
  const w = useWorkspace();
  const pins = usePins();
  const completed = note.tasks.filter((t) => t.done).length;
  const total = note.tasks.length;
  const [draft, edit] = useState<Note>();
  const [history, setHistory] = useState<string[]>([]);
  const [preview, view] = useState<Note>();
  const [busy, setBusy] = useState(false);
  const [problem, fail] = useState('');
  const [versions, show] = useState(false);
  const save = async (n: Note) => {
    setBusy(true);
    const saved = await w.save(n);
    if (saved) {
      edit(undefined);
      view(undefined);
      show(false);
    } else fail('Could not save. Compare your draft with the current note before trying again.');
    setBusy(false);
  };
  useEffect(() => {
    let live = true;
    w.client.history(note.id).then(
      (h) => {
        if (live) setHistory(h);
      },
      () => {
        if (live) setHistory([]);
      },
    );
    return () => {
      live = false;
    };
  }, [w.client, note.id, note.revision]);
  const earlier = async (v: string, undo = false) => {
    try {
      const old = await w.client.version(note.id, v);
      if (undo) await save({ ...note, body: old.body, title: old.title });
      else view(old);
    } catch (err) {
      w.notify(errorMessage(err, 'Version unavailable'));
    }
  };
  const startEdit = () => {
    fail('');
    edit(note);
  };
  const showHistory = () => {
    view(undefined);
    show(true);
  };
  const archiveNote = async () => {
    setBusy(true);
    const ok = await w.save({ ...note, archived: true, access: 'private' });
    setBusy(false);
    if (ok) {
      w.notify('Note archived');
      onArchived?.();
    }
  };
  const menuItems = [
    pins.item('note:' + note.id),
    { label: 'Earlier versions', icon: History, onSelect: showHistory },
    {
      label: 'Download .md',
      icon: Download,
      download: { name: note.title + '.md', href: 'data:text/markdown;charset=UTF-8,' + encodeURIComponent(note.body) },
    },
    { label: 'Archive note', icon: Archive, onSelect: () => void archiveNote() },
  ];
  return (
    <article className="document mx-auto w-full max-w-3xl px-5 py-4 sm:px-8 sm:py-7">
      {bar !== undefined && (
        <Bar into={bar} title={note.title}>
          <button type="button" className={secondaryButton} onClick={startEdit}>
            <Pencil size={13} />
            Edit
          </button>
          <Menu label="More for this note" className={paneIcon} items={menuItems}>
            <MoreHorizontal size={16} />
          </Menu>
        </Bar>
      )}
      {bar === undefined && <div className="mb-3 flex flex-wrap items-center gap-2 sm:mb-4">
        <h1 className="display-title mr-auto min-w-0 break-words">{note.title}</h1>
        <button
          className={secondaryButton}
          onClick={startEdit}
        >
          <Pencil size={14} />
          Edit
        </button>
        <button
          className={secondaryButton}
          onClick={showHistory}
        >
          <History size={14} />
          History
        </button>
        <Menu label="More for this note" className={secondaryButton} items={menuItems}>
          <MoreHorizontal size={15} />
        </Menu>
      </div>}
      {note.access !== 'always' && note.access !== 'general' && (
        <p className="mb-5 text-sm text-dim">Only you can see this. To use it in chat, attach it or change who can use it in Edit.</p>
      )}
      {total > 0 && (
        <div className="mb-3 flex items-center gap-2 text-xs text-dim" role="status">
          <span className="progress-track h-1.5 w-20 overflow-hidden rounded-full bg-active">
            <span className="block h-full rounded-full bg-good" style={{ width: (completed / total) * 100 + '%' }} />
          </span>
          {completed === total ? (
            <span className="all-done inline-flex items-center gap-1 text-good">
              <CheckCheck size={14} /> All done
            </span>
          ) : (
            completed + ' of ' + total + ' done'
          )}
        </div>
      )}
      <Markdown content={note.body} tasks={note.tasks} onToggle={(t) => void w.toggle(note, t)} />
      <div className="mt-5 flex flex-wrap items-center gap-3 border-t border-line pt-3 text-xs text-dim">
        <CheckCheck className="text-good" size={16} />
        {note.editor || 'You'} · {relativeTime(note.updated)}
        {history.length > 0 && (
          <button disabled={busy} className="flex items-center gap-1 hover:text-ink" onClick={() => void earlier(history[0], true)}>
            <Undo2 size={14} />
            Undo
          </button>
        )}
        {note.source_chat && (
          <a className="link" href={'#conversation=' + note.source_chat}>
            Source
          </a>
        )}
        {manage && (
          <button className="ml-auto link" onClick={manage}>
            Details
          </button>
        )}
      </div>
      <Sheet open={!!draft} title="Edit note" onClose={() => edit(undefined)}>
        {draft && (
          <form
            className="flex min-h-0 flex-col gap-3 overflow-auto"
            onSubmit={(e) => {
              e.preventDefault();
              void save(draft);
            }}
          >
            <input
              className={inputClass}
              aria-label="Note title"
              value={draft.title}
              onChange={(e) => edit({ ...draft, title: e.target.value })}
            />
            <textarea
              autoFocus
              className={inputClass + ' min-h-28 h-[37dvh] leading-6'}
              aria-label="Note text"
              value={draft.body}
              onChange={(e) => edit({ ...draft, body: e.target.value })}
            />
            <SharingSelect value={sharing(draft.access)} onChange={(access) => edit({ ...draft, access })} />
            {draft.revision !== note.revision ? (
              <div role="alert" className="text-sm text-accent">
                Another edit arrived. Your draft is still here.
                <details>
                  <summary>Compare current version</summary>
                  <p className="whitespace-pre-wrap">{note.body}</p>
                  <button type="button" className="link" onClick={() => edit({ ...note, body: draft.body, title: draft.title })}>
                    Keep my text for review
                  </button>
                </details>
              </div>
            ) : (
              problem && (
                <p role="alert" className="text-danger">
                  {problem}
                </p>
              )
            )}
            <div className="flex justify-end gap-2">
              <button type="button" className={secondaryButton} onClick={() => edit(undefined)}>
                Cancel
              </button>
              <button disabled={busy || !draft.title.trim() || draft.revision !== note.revision} className={primaryButton}>
                Save changes
              </button>
            </div>
          </form>
        )}
      </Sheet>
      <Sheet open={versions} title="Version history" onClose={() => show(false)}>
        <div className="space-y-2 overflow-auto">
          {!preview ? (
            <>
              <div className="py-2 text-dim">
                Current · {note.editor || 'You'} · {new Date(note.updated).toLocaleString()}
              </div>
              {history.map((v) => (
                <button className="block w-full rounded-lg p-2 text-left hover:bg-hover" key={v} onClick={() => void earlier(v)}>
                  Before {new Date(Number(v.slice(0, 13))).toLocaleString()}
                </button>
              ))}
            </>
          ) : (
            <>
              <p className="text-xs text-dim">
                {preview.editor || 'You'} · {preview.title}
              </p>
              <Markdown content={preview.body} />
              <div className="flex justify-between py-2">
                <button className={secondaryButton} onClick={() => view(undefined)}>
                  Back
                </button>
                <button
                  disabled={busy}
                  className={primaryButton}
                  onClick={() => void save({ ...note, body: preview.body, title: preview.title })}
                >
                  Restore text
                </button>
              </div>
            </>
          )}
        </div>
      </Sheet>
    </article>
  );
}

export function FilePreview({ file, update, bar }: { file: FileView; update: (f: FileView) => void; bar?: HTMLElement | null }) {
  const w = useWorkspace();
  const pins = usePins();
  const markdown = /\.(md|markdown)$/i.test(file.path);
  const tasks = file.data.tasks ?? [];
  const completed = tasks.filter((t) => t.done).length;
  const [draft, setDraft] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  const refresh = async (diff = !!file.data.diff) => {
    try {
      update({ ...file, data: await w.client.preview(file.folder, file.path, diff) });
    } catch (e) {
      w.notify(errorMessage(e, 'File unavailable'));
    }
  };
  const save = async () => {
    if (draft === undefined || busy || !file.data.revision) return;
    setBusy(true);
    setProblem('');
    try {
      const next = await w.client.saveFolderFile(file.folder, file.path, file.data.revision, draft);
      update({ ...file, data: next });
      setDraft(undefined);
    } catch (e) {
      setProblem(errorMessage(e, 'Could not save file'));
    } finally {
      setBusy(false);
    }
  };
  const toggleTask = async (line: number, done: boolean) => {
    if (busy || !file.data.revision) return;
    setBusy(true);
    try {
      const next = await w.client.toggleFolderTask(file.folder, file.path, file.data.revision, line, done);
      update({ ...file, data: next });
    } catch (e) {
      w.notify(errorMessage(e, 'Could not update task'));
    } finally {
      setBusy(false);
    }
  };
  const startEdit = () => {
    setProblem('');
    setDraft(file.data.text ?? '');
  };
  return (
    <article className="document mx-auto w-full max-w-3xl px-5 py-4 sm:px-8 sm:py-7">
      {bar !== undefined ? (
        <Bar into={bar} title={file.path.split('/').at(-1)!}>
          {!file.data.diff && file.data.revision && (
            <button type="button" className={secondaryButton} onClick={startEdit}>
              <Pencil size={13} />
              Edit
            </button>
          )}
          <Menu
            label="More for this file"
            className={paneIcon}
            items={[
              pins.item('file:' + file.folder + '/' + file.path),
              { label: file.data.diff ? 'Show the file' : 'Git diff', onSelect: () => void refresh(!file.data.diff) },
              { label: 'Refresh', icon: RefreshCw, onSelect: () => void refresh() },
            ]}
          >
            <MoreHorizontal size={16} />
          </Menu>
        </Bar>
      ) : (
        <>
      <div className="flex flex-wrap items-center gap-2">
        <h1 className="min-w-0 flex-1 truncate text-base font-semibold">{file.path}</h1>
        {!file.data.diff && file.data.revision && (
          <button
            type="button"
            className={secondaryButton}
            onClick={startEdit}
          >
            <Pencil size={14} />
            Edit
          </button>
        )}
        <button className={secondaryButton} onClick={() => void refresh(!file.data.diff)}>
          {file.data.diff ? 'File' : 'Git diff'}
        </button>
        <button className={secondaryButton} onClick={() => void refresh()}>
          <RefreshCw size={14} />
          Refresh
        </button>
      </div>
      <p className="my-3 text-xs text-dim">The model reads this version with your next message · {file.data.revision?.slice(0, 8)}</p>
        </>
      )}
      {markdown && !file.data.diff && tasks.length > 0 && (
        <div className="mb-3 flex items-center gap-2 text-xs text-dim" role="status">
          <span className="progress-track h-1.5 w-20 overflow-hidden rounded-full bg-active">
            <span className="block h-full rounded-full bg-good" style={{ width: (completed / tasks.length) * 100 + '%' }} />
          </span>
          {completed === tasks.length ? (
            <span className="all-done inline-flex items-center gap-1 text-good">
              <CheckCheck size={14} /> All done
            </span>
          ) : (
            completed + ' of ' + tasks.length + ' done'
          )}
        </div>
      )}
      {file.data.diff ? (
        <Diff text={file.data.diff} className="mt-2" />
      ) : markdown ? (
        <Markdown content={file.data.text ?? ''} tasks={tasks} onToggle={(t) => void toggleTask(t.line, !t.done)} />
      ) : (
        <pre className="overflow-auto rounded-xl bg-well p-4 text-sm">{file.data.text}</pre>
      )}
      <Sheet open={draft !== undefined} title={'Edit ' + file.path} onClose={() => setDraft(undefined)}>
        {draft !== undefined && (
          <form
            className="flex min-h-0 flex-col gap-3 overflow-auto"
            onSubmit={(e) => {
              e.preventDefault();
              void save();
            }}
          >
            <textarea
              autoFocus
              className={inputClass + ' h-[45dvh] min-h-32 font-mono text-sm leading-6'}
              aria-label="File text"
              value={draft}
              onChange={(e) => setDraft(e.target.value)}
            />
            {problem && (
              <p role="alert" className="text-danger">
                {problem}
              </p>
            )}
            <div className="flex justify-end gap-2">
              <button type="button" className={secondaryButton} onClick={() => setDraft(undefined)}>
                Cancel
              </button>
              <button disabled={busy} className={primaryButton}>
                Save file
              </button>
            </div>
          </form>
        )}
      </Sheet>
    </article>
  );
}
