import { useEffect, useState } from 'react';
import { Archive, ExternalLink, FilePlus2, MoreHorizontal } from 'lucide-react';
import type { FolderPlace, Project } from '../lib/api';
import { folderTrail, type FileView, type FolderNav } from '../components/Folders';
import { primaryButton, secondaryButton } from '../components/Cards';
import { Changes } from '../components/Changes';
import { Menu } from '../components/Menu';
import { Sheet } from '../components/Sheet';
import { errorMessage, noteTitle, relativeTime } from '../lib/format';
import { chatTitle } from '../lib/notes';
import { useWorkspace } from '../lib/workspace';
import { DirIcon, DocIcon, StatusDot } from './Icons';

/** One folder as it exists on disk, with its files and conversations. */
export function FolderView({
  nav,
  open,
  save,
  details,
}: {
  nav: FolderNav;
  open: (file: FileView) => void;
  save: (p: Project) => void;
  /** Opens the full folder settings screen. */
  details: () => void;
}) {
  const w = useWorkspace();
  const p = nav.folders.find((f) => f.name === nav.current);
  const [path, setPath] = useState('');
  const [places, setPlaces] = useState<FolderPlace[]>();
  const [problem, setProblem] = useState('');
  const [filter, setFilter] = useState<'all' | 'notes' | 'pages'>('all');
  const [archivedOpen, setArchivedOpen] = useState(false);
  useEffect(() => {
    setPath('');
    setFilter('all');
  }, [nav.current]);
  const seen = w.notes.map((n) => n.revision).join() + w.state?.artifacts.map((a) => a.updated_at + a.file).join();
  useEffect(() => {
    let live = true;
    const load = () =>
      w.client.contents(nav.current, path).then(
        (r) => {
          if (!live) return;
          setPlaces(r.places);
          setProblem('');
        },
        (e) => live && setProblem(errorMessage(e, 'Cannot read this folder')),
      );
    void load();
    window.addEventListener('focus', load);
    return () => {
      live = false;
      window.removeEventListener('focus', load);
    };
  }, [w.client, nav.current, path, seen]);
  const threads = (w.state?.threads ?? []).filter((t) => (t.folder || '') === nav.current && !t.empty && !t.parent);
  const asking = threads.filter((t) => t.asking).length;
  const title = p?.title || w.state?.companion_name || 'Breeze files';
  const files = places?.reduce((n, x) => n + x.items.length + (x.more ?? 0), 0);
  const subtitle = asking
    ? `${asking === 1 ? 'One chat needs' : asking + ' chats need'} your attention here.`
    : files === 0
      ? 'This folder is empty for now.'
      : 'Ordinary files on your computer — edit them anywhere and Breeze stays in sync.';
  const preview = async (file: string) => {
    try {
      open({ path: file, folder: nav.current, data: await w.client.preview(nav.current, file) });
    } catch (e) {
      w.notify(errorMessage(e, 'This file has no preview here. Open it in your file manager.'));
    }
  };
  const act = async (what: Promise<unknown>) => {
    try {
      await what;
    } catch (e) {
      w.notify(errorMessage(e, 'Could not open this folder'));
    }
  };
  const up = path.split('/').slice(0, -1).join('/');
  return (
    <main className="min-h-0 flex-1 overflow-y-auto px-5 pb-16 sm:px-8">
      <div className="mx-auto max-w-3xl pt-6 sm:pt-10" key={nav.current}>
        {p?.parent && (
          <nav className="mb-2 flex flex-wrap gap-x-2 text-xs text-dim" aria-label="Parent folders">
            {folderTrail(nav.folders, p.parent).map((f) => (
              <button type="button" key={f.id} className="link" onClick={() => nav.folder(f.name)}>
                {f.title}
              </button>
            ))}
          </nav>
        )}
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="min-w-0">
            <h1 className="studio-title">{title}</h1>
            <p className="mt-1.5 text-sm text-dim">{subtitle}</p>
          </div>
          <div className="flex flex-wrap items-center gap-2 pt-1">
            <button type="button" className={primaryButton} onClick={() => nav.start(nav.current)}>
              New chat here
            </button>
            {!p?.linked && (
              <button type="button" className={secondaryButton} onClick={() => nav.action('note')}>
                <FilePlus2 size={14} />
                New note
              </button>
            )}
            {path && (
              <button type="button" className={secondaryButton} onClick={() => void act(nav.workIn(nav.current, path))}>
                Work here
              </button>
            )}
            {p?.linked && <Changes key={p.name} folder={p.name} />}
            <Menu
              label="More for this folder"
              className={secondaryButton}
              items={[
                !!p?.linked && { label: 'New note here', icon: FilePlus2, onSelect: () => nav.action('note') },
                !p && { label: 'New folder', onSelect: () => nav.action('new') },
                !p &&
                  w.archived.length > 0 && {
                    label: `Archived notes (${w.archived.length})`,
                    icon: Archive,
                    onSelect: () => setArchivedOpen(true),
                  },
                !!p && { label: 'Rename & color', onSelect: () => nav.action('rename') },
                !!p?.parent && {
                  label: 'Hide from sidebar',
                  onSelect: () => {
                    save({ ...p, closed: true });
                    nav.folder(p.parent!);
                  },
                },
                { label: 'Folder settings', onSelect: details },
              ]}
            >
              <MoreHorizontal size={15} />
            </Menu>
          </div>
        </div>

        {problem && (
          <p role="alert" className="mt-5 text-sm text-danger">
            {problem}
          </p>
        )}

        {places?.map((place) => {
          const hasNotes = place.items.some((f) => !!f.note);
          const hasPages = place.items.some((f) => !!f.page);
          const showFilter = !place.linked && hasNotes && hasPages;
          const visibleItems = showFilter
            ? place.items.filter((f) =>
                filter === 'notes' ? !!f.note : filter === 'pages' ? !!f.page : true,
              )
            : place.items;
          return (
          <section key={place.path} className="mt-7" aria-label={'Files in ' + place.path}>
            <div className="mb-2 flex flex-wrap items-center gap-x-2 gap-y-1.5 text-xs text-dim">
              <DirIcon />
              <span className="min-w-0 flex-1 truncate font-mono select-all">{place.path}</span>
              {showFilter && (
                <div role="tablist" aria-label="Filter files" className="inline-flex rounded-lg border border-line bg-well p-0.5 text-[11px]">
                  {(['all', 'notes', 'pages'] as const).map((k) => (
                    <button
                      key={k}
                      type="button"
                      role="tab"
                      aria-selected={filter === k}
                      className={
                        'rounded-md px-2 py-0.5 font-medium transition-colors ' +
                        (filter === k ? 'bg-surface text-strong shadow-xs' : 'text-dim hover:text-ink')
                      }
                      onClick={() => setFilter(k)}
                    >
                      {k === 'all' ? 'All' : k === 'notes' ? 'Notes' : 'Pages'}
                    </button>
                  ))}
                </div>
              )}
              {w.state?.can_open_folders && !path && (
                <button
                  type="button"
                  className="inline-flex items-center gap-1 link"
                  onClick={() => void act(w.client.openFolder(nav.current, place.linked))}
                >
                  Open in file manager
                  <ExternalLink size={12} />
                </button>
              )}
            </div>
            <div className="divide-y divide-line overflow-hidden rounded-2xl border border-line bg-surface">
              {path && place.linked && (
                <button
                  type="button"
                  className="flex w-full items-center gap-3 px-4 py-2.5 text-left text-sm text-dim hover:bg-hover hover:text-ink"
                  onClick={() => setPath(up)}
                >
                  <DirIcon />
                  <span>.. / {up || title}</span>
                </button>
              )}
              {visibleItems.map((f) => {
                const full = path ? path + '/' + f.name : f.name;
                const note = f.note ? w.notes.find((n) => n.id === f.note) : undefined;
                const page = f.page ? w.state?.artifacts.find((a) => a.slug === f.page) : undefined;
                const about =
                  f.note === w.state?.about_me && f.note
                    ? 'Read in every chat'
                    : f.dir
                      ? ''
                      : page
                        ? page.pinned
                          ? 'Pinned page'
                          : 'Page'
                        : note
                          ? note.access === 'always'
                            ? 'Read in every chat here'
                            : note.access === 'general'
                              ? ''
                              : 'Private'
                          : f.note
                            ? 'Archived'
                            : '';
                const inner = (
                  <>
                    {f.dir ? <DirIcon /> : <DocIcon name={f.name} page={!!page} />}
                    <span className="min-w-0 flex-1 truncate text-sm text-ink">
                      {f.name}
                      {about && <span className="ml-2 text-xs text-faint">{about}</span>}
                    </span>
                    <time className="shrink-0 text-xs text-faint" dateTime={f.modified}>
                      {relativeTime(f.modified)}
                    </time>
                  </>
                );
                const go = f.dir
                  ? f.folder
                    ? () => nav.folder(f.folder!)
                    : place.linked
                      ? () => setPath(full)
                      : undefined
                  : page
                    ? () => w.openArtifact(page.slug)
                    : note
                      ? () => w.openNote(note.id)
                      : place.linked
                        ? () => void preview(full)
                        : undefined;
                return go ? (
                  <button
                    type="button"
                    key={f.name}
                    className="flex w-full items-center gap-3 px-4 py-2.5 text-left transition-colors hover:bg-hover"
                    onClick={go}
                  >
                    {inner}
                  </button>
                ) : (
                  <div key={f.name} className="flex items-center gap-3 px-4 py-2.5 opacity-75">
                    {inner}
                  </div>
                );
              })}
            </div>
            {!!place.more && <p className="mt-2 text-xs text-dim">And {place.more} more files in your file manager.</p>}
          </section>
          );
        })}

        <Sheet open={archivedOpen} title="Archived notes" onClose={() => setArchivedOpen(false)}>
          <div className="divide-y divide-line overflow-y-auto">
            {w.archived.length === 0 && <p className="py-4 text-sm text-dim">No archived notes.</p>}
            {w.archived.map((n) => (
              <div key={n.id} className="flex items-center gap-3 py-2.5">
                <span className="min-w-0 flex-1 truncate text-sm text-ink">{noteTitle(n)}</span>
                <button
                  type="button"
                  className={secondaryButton}
                  onClick={async () => {
                    const saved = await w.save({ ...n, archived: false });
                    if (saved) {
                      setArchivedOpen(false);
                      w.openNote(saved.id, saved.project);
                    }
                  }}
                >
                  Restore
                </button>
              </div>
            ))}
          </div>
        </Sheet>

        {threads.length > 0 && (
          <section className="mt-8" aria-label="Chats in this folder">
            <h2 className="mb-2 text-xs font-semibold tracking-wider text-faint uppercase">
              {p ? 'Chats here' : 'General chats'}
            </h2>
            <div className="divide-y divide-line overflow-hidden rounded-2xl border border-line bg-surface">
              {threads.slice(0, 8).map((t) => (
                <button
                  type="button"
                  key={t.id}
                  className="flex w-full items-center gap-3 px-4 py-2.5 text-left text-sm text-ink hover:bg-hover"
                  onClick={() => w.openChat(t.id)}
                >
                  <StatusDot is={t.asking ? 'need' : t.busy ? 'work' : t.unread ? 'new' : undefined} />
                  <span className="min-w-0 flex-1 truncate">{chatTitle(t)}</span>
                  <time className="shrink-0 text-xs text-faint" dateTime={t.updated_at}>
                    {relativeTime(t.updated_at)}
                  </time>
                </button>
              ))}
            </div>
          </section>
        )}
      </div>
    </main>
  );
}
