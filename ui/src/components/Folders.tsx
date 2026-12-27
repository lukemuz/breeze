import { type ReactNode, useEffect, useState } from 'react';
import {
  ArrowLeft,
  ArrowUpRight,
  BookOpen,
  ChevronDown,
  ChevronRight,
  FileText,
  Folder,
  FolderOpen,
  FolderPlus,
  Link2,
  MessageSquare,
  MoreHorizontal,
  Pin,
  Plus,
  Search,
  SquarePen,
  Sunrise,
  Unlink,
  UserRound,
  Wind,
} from 'lucide-react';
import { FolderIcon, FolderColors } from './FolderIcon';
import type { Note, Preview, Project } from '../lib/api';
import { useWorkspace } from '../lib/workspace';
import { chatTitle, topNotes } from '../lib/notes';
import { errorMessage, noteTitle, relativeTime } from '../lib/format';
import { inputClass, primaryButton, secondaryButton } from './Cards';
import { Changes } from './Changes';
import { Select } from './Fields';
import { Menu } from './Menu';
import { Sheet } from './Sheet';

export type FolderAction = 'new' | 'link' | 'file' | 'rename' | 'note' | 'decision';
export type Section = 'notes' | 'tasks' | 'ongoing' | 'artifacts' | 'today' | 'settings';
export type FolderNav = {
  folders: Project[];
  current: string;
  activeNote?: string;
  section: (tab: Section) => void;
  folder: (name: string, resume?: boolean) => void;
  action: (kind: FolderAction) => void;
  start: (name: string) => void;
  workIn: (folder: string, path: string) => Promise<void>;
};
const link = 'flex min-h-11 w-full min-w-0 items-center gap-2.5 rounded-lg px-3 text-sm text-soft hover:bg-hover lg:min-h-9';
const label = 'px-3 text-xs font-medium text-faint';
const keys = 'ml-auto hidden rounded border border-line px-1 text-[11px] text-faint lg:inline';
const mac = navigator.platform.includes('Mac');

export function folderTrail(folders: Project[], name: string) {
  const trail: Project[] = [];
  let p = folders.find((f) => f.name === name);
  while (p && !trail.includes(p)) {
    trail.unshift(p);
    const parent = p.parent;
    p = parent ? folders.find((f) => f.name === parent) : undefined;
  }
  return trail;
}

function AddFolder({ nav }: { nav: FolderNav }) {
  const w = useWorkspace();
  return (
    <Menu
      label="Add folder"
      className="p-2 rounded-lg hover:bg-hover text-dim"
      items={[
        !w.state?.device && { label: 'Add existing folder', icon: FolderOpen, onSelect: () => nav.action('link') },
        { label: 'New folder', icon: FolderPlus, onSelect: () => nav.action('new') },
      ]}
    >
      <Plus size={16} />
    </Menu>
  );
}

function NoteRow({ n, active, children }: { n: Note; active?: boolean; children?: ReactNode }) {
  const w = useWorkspace();
  const Icon = n.id === w.state?.about_me ? UserRound : FileText;
  return (
    <button className={link + (active ? ' bg-active' : '')} onClick={() => w.openNote(n.id)}>
      <Icon size={16} className="shrink-0 text-faint" />
      <span className="truncate">{noteTitle(n)}</span>
      {children}
    </button>
  );
}

function FolderRow({ nav, p }: { nav: FolderNav; p: Project }) {
  const w = useWorkspace();
  const active = folderTrail(nav.folders, nav.current).includes(p);
  const [expanded, set] = useState(active);
  useEffect(() => set(active), [active, nav.current]);
  const threads = w.state?.threads?.filter((t) => t.folder === p.name) ?? [];
  const attention = threads.find((t) => t.asking) ?? threads.find((t) => t.unread || t.busy);
  const notes = w.notes.filter((n) => n.project === p.name);
  const icon = 'shrink-0 text-faint';
  return (
    <>
      <div className="flex items-center rounded-lg hover:bg-hover">
        <button
          type="button"
          aria-expanded={expanded}
          aria-label={'Show contents of ' + p.title}
          className="p-2 text-faint"
          onClick={() => set(!expanded)}
        >
          {expanded ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
        </button>
        <button
          className="flex min-h-11 min-w-0 flex-1 items-center gap-2 text-sm font-medium lg:min-h-9"
          onClick={() => nav.folder(p.name, true)}
        >
          <FolderIcon color={p.color} open={expanded} />
          <span className="truncate">{p.title}</span>
          {p.pinned && <Pin size={12} className={icon} />}
          {p.linked && <Link2 size={14} className={'ml-auto ' + icon} />}
        </button>
        {attention && (
          <button type="button" className="shrink-0 px-1 py-2 text-xs text-accent" onClick={() => w.openChat(attention.id)}>
            {attention.asking ? 'Needs you' : attention.busy ? 'Working' : 'New'}
          </button>
        )}
        <button
          type="button"
          aria-label={'New chat in ' + w.folderTitle(p.name)}
          title="New chat in this folder"
          className="flex size-11 shrink-0 items-center justify-center rounded-lg text-faint hover:text-ink lg:size-9"
          onClick={() => nav.start(p.name)}
        >
          <SquarePen size={15} />
        </button>
      </div>
      {expanded && (
        <div className="ml-4 border-l border-line pl-1">
          {nav.folders.filter((child) => child.parent === p.name && !child.closed).map((child) => (
            <FolderRow key={child.id} nav={nav} p={child} />
          ))}
          {notes.slice(0, 4).map((n) => (
            <button key={n.id} className={link + (nav.activeNote === n.id ? ' bg-active' : '')} onClick={() => w.openNote(n.id)}>
              <FileText size={14} className={icon} />
              <span className="truncate">{n.title}</span>
            </button>
          ))}
          {threads
            .filter((t) => !t.empty)
            .slice(0, 2)
            .map((t) => (
              <button className={link} key={t.id} onClick={() => w.openChat(t.id)}>
                <MessageSquare size={14} className={icon} />
                <span className="truncate">{chatTitle(t)}</span>
              </button>
            ))}
          <button className={link + ' text-xs text-dim'} onClick={() => nav.folder(p.name)}>
            <ArrowUpRight size={14} />
            View folder
          </button>
        </div>
      )}
    </>
  );
}

export function FolderTree({ nav, onNew }: { nav: FolderNav; onNew: () => void }) {
  const { state, notes } = useWorkspace();
  return (
    <>
      <div className="mb-3 hidden items-center gap-2.5 px-3 py-3 text-lg font-semibold tracking-tight lg:flex">
        <Wind size={19} className="text-primary" />
        {state?.companion_name || 'Breeze'}
      </div>
      <button className={link + ' mb-1 bg-surface shadow-xs ring-1 ring-line font-medium'} aria-keyshortcuts="Control+Shift+O Meta+Shift+O" onClick={onNew}>
        <SquarePen size={16} className="text-accent" />
        New chat
        <kbd aria-hidden="true" className={keys}>
          {mac ? '⌘ ⇧' : 'Ctrl Shift'} O
        </kbd>
      </button>
      <button className={link} onClick={() => nav.section('today')}>
        <Sunrise size={16} />
        Today{' '}
        {!!state?.pending_count && <span className="ml-auto rounded-lg bg-primary/10 px-2 text-xs text-accent">{state.pending_count}</span>}
      </button>
      <button className={link} onClick={() => nav.section('notes')}>
        <BookOpen size={16} />
        Notes
      </button>
      <a className={link} href="#search">
        <Search size={16} />
        Search
        <kbd className={keys}>
          {mac ? '⌘' : 'Ctrl'} K
        </kbd>
      </a>
      <div className="mt-5 flex items-center justify-between">
        <button className={label + ' flex flex-1 items-center gap-2 py-2 text-left hover:text-ink'} onClick={() => nav.folder('')}>
          Library
        </button>
        <AddFolder nav={nav} />
      </div>
      {topNotes(notes, state?.about_me, 3, '').map((n) => (
        <NoteRow key={n.id} n={n} active={nav.activeNote === n.id} />
      ))}
      {nav.folders.filter((p) => !p.parent).map((p) => (
        <FolderRow key={p.id} nav={nav} p={p} />
      ))}
      {!state?.device && (
        <button className={link + ' text-dim'} onClick={() => nav.action('link')}>
          <FolderOpen size={16} />
          Add existing folder
        </button>
      )}
      {!nav.folders.length && (
        <button className={link + ' text-dim'} onClick={() => nav.action('new')}>
          <FolderPlus size={16} />
          New folder
        </button>
      )}
      {state?.threads?.some((t) => !t.empty) && <h2 className={label + ' mt-6 mb-2'}>Recent chats</h2>}
    </>
  );
}

export type FileView = { path: string; folder: string; data: Preview };
function Directory({ nav, open }: { nav: FolderNav; open: (file: FileView) => void }) {
  const { client, notify } = useWorkspace();
  const folder = nav.current;
  const [working, setWorking] = useState(false);
  const workIn = async (dir: string) => {
    setWorking(true);
    try {
      await nav.workIn(folder, dir);
    } catch (e) {
      notify(errorMessage(e, 'Could not open project'));
    } finally {
      setWorking(false);
    }
  };
  const [path, set] = useState('');
  const [data, show] = useState<Preview>();
  const [error, fail] = useState('');
  const [tick, reload] = useState(0);
  useEffect(() => {
    let live = true;
    show(undefined);
    fail('');
    client.preview(folder, path).then(
      (d) => {
        if (live) show(d);
      },
      (e) => {
        if (live) fail(errorMessage(e, 'Folder unavailable'));
      },
    );
    return () => {
      live = false;
    };
  }, [client, folder, path, tick]);
  const choose = async (file: string) => {
    try {
      open({ path: file, folder, data: await client.preview(folder, file) });
    } catch (e) {
      notify(errorMessage(e, 'Cannot open file'));
    }
  };
  return (
    <section className="mt-7">
      <div className="flex items-center gap-2 border-b border-line pb-2">
        {path && (
          <button aria-label="Parent directory" onClick={() => set(path.split('/').slice(0, -1).join('/'))}>
            <ArrowLeft size={16} />
          </button>
        )}
        <h2 className="flex-1 truncate text-sm font-medium">{path || 'Files on desktop'}</h2>
        {path && data && (
          <button className={secondaryButton} disabled={working} onClick={() => void workIn(path)}>Work here</button>
        )}
        <button className="text-xs text-dim hover:text-ink" onClick={() => reload(tick + 1)}>
          Refresh
        </button>
      </div>
      <p className="my-2 text-xs text-dim">
        {error ||
          (!data
            ? 'Loading…'
            : !data.entries?.length
              ? 'No visible files here.'
              : data.entries.some((f) => f.dir)
                ? 'Work here opens a project with its own chats and notes. Any model can work on its files.'
                : 'Open a file to ask about it. Hidden files are not listed.')}
      </p>
      <div className="max-h-[45dvh] overflow-y-auto" key={path}>
        {data?.entries?.map((f) => {
          const full = path ? path + '/' + f.name : f.name;
          const child = f.dir && !path && nav.folders.find((p) => p.parent === folder && p.subdir === f.name);
          return (
            <div className="flex items-center gap-2" key={full}>
              <button className={link + ' flex-1'} onClick={() => (f.dir ? set(full) : void choose(full))}>
                {f.dir ? <Folder size={16} className="shrink-0 text-accent" /> : <FileText size={16} className="shrink-0 text-faint" />}
                <span className="truncate">{f.name}</span>
                {f.dir && <ChevronRight size={14} className="shrink-0 text-faint" />}
              </button>
              {f.dir && (
                <button
                  className="shrink-0 rounded-lg px-2 py-2 text-xs font-medium text-accent hover:bg-hover"
                  aria-label={'Work in ' + f.name}
                  disabled={working}
                  onClick={() => void workIn(full)}
                >
                  {child && !child.closed ? 'Open project' : 'Work here'}
                </button>
              )}
            </div>
          );
        })}
      </div>
    </section>
  );
}

export function FolderPage({ nav, open, save }: { nav: FolderNav; open: (file: FileView) => void; save: (p: Project) => void }) {
  const w = useWorkspace();
  const p = nav.folders.find((f) => f.name === nav.current);
  const notes = w.notes.filter((n) => n.project === nav.current);
  const chats = w.state?.threads?.filter((t) => (t.folder || '') === nav.current && !t.empty) ?? [];
  const apps = w.state?.artifacts.filter((a) => (a.folder || '') === nav.current);
  const section = 'mb-2 mt-7 text-sm font-medium text-dim';
  const libraryPath = w.state?.library_path;
  const about = w.state?.about_me;
  const path = p ? p.root : libraryPath;
  const reveal = async (linked: boolean) => {
    try {
      await w.client.revealFolder(p?.name ?? '', linked);
    } catch (e) {
      w.notify(errorMessage(e, 'Could not open folder'));
    }
  };
  return (
    <main className="min-w-0 flex-1 overflow-auto pb-safe">
      <div className="mx-auto max-w-3xl px-5 py-7 sm:py-12">
        {p?.parent && (
          <nav className="mb-3 flex flex-wrap items-center gap-1 text-xs text-dim" aria-label="Parent folders">
            {folderTrail(nav.folders, p.parent).map((ancestor) => (
              <button key={ancestor.id} className="flex items-center gap-1 hover:text-ink" onClick={() => nav.folder(ancestor.name)}>
                {ancestor.title} <ChevronRight size={14} />
              </button>
            ))}
          </nav>
        )}
        <div className="flex items-center gap-3">
          <FolderIcon color={p?.color} size={40} open />
          <h1 className="display-title min-w-0 flex-1 truncate">{p?.title || 'Library'}</h1>
          {p ? (
            <Menu
              label="Folder options"
              className={secondaryButton}
              items={[
                { label: p.pinned ? 'Unpin' : 'Pin folder', icon: Pin, onSelect: () => save({ ...p, pinned: !p.pinned }) },
                { label: 'Name and color', onSelect: () => nav.action('rename') },
                !!p.parent && {
                  label: p.closed ? 'Show in sidebar' : 'Close project',
                  onSelect: () => {
                    save({ ...p, closed: !p.closed });
                    if (!p.closed) nav.folder(p.parent!);
                  },
                },
                !p.parent && p.linked &&
                  !w.state?.device && {
                    label: 'Unlink directory',
                    icon: Unlink,
                    onSelect: () => {
                      if (window.confirm('Remove access to this directory and its subprojects? Original files will stay on the computer.'))
                        save({ ...p, root: '' });
                    },
                  },
              ]}
            >
              <MoreHorizontal size={17} />
            </Menu>
          ) : null}
        </div>
        {(path || libraryPath) && (
          <div className="mt-3 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-dim">
            {path && <span className="min-w-0 truncate select-all" title={path}>{path}</span>}
            {libraryPath && (
              <button className="link inline-flex items-center gap-1" onClick={() => void reveal(!!p?.linked)}>
                <FolderOpen size={14} />
                Open in file manager
              </button>
            )}
            {p?.linked && <Changes key={p.name} folder={p.name} />}
          </div>
        )}
        {!p && <p className="mt-3 text-sm leading-6 text-dim">Everything you and Breeze have saved, in folders and outside them.</p>}
        {p?.linked && (
          <>
            <p className="mt-3 text-sm leading-6 text-dim">Chats here can work on these files with any model.</p>
            <label className="mt-2 flex flex-wrap items-center gap-2 text-sm text-dim">
              New chats and tasks start with
              <Select
                size="small"
                className="min-h-11 sm:min-h-9"
                value={p.auto ? 'auto' : 'ask'}
                onChange={(e) =>
                  void w.client
                    .setFolderAuto(p.name, e.target.value === 'auto')
                    .catch((err) => w.notify(errorMessage(err, 'Could not change this')))
                }
              >
                <option value="ask">Ask me first</option>
                {/* A phone can take this permission away, but not give it. */}
                <option value="auto" disabled={!!w.state?.device && !p.auto}>Approve for me</option>
              </Select>
            </label>
            {nav.folders.some((f) => f.parent === p.name) && (
              <p className="mt-1 text-xs text-dim">Projects inside follow this, unless you choose something else there.</p>
            )}
          </>
        )}
        <div className="mt-5 flex flex-wrap gap-2">
          <button className={primaryButton} onClick={() => nav.start(nav.current)}>
            <SquarePen size={15} />
            New chat
          </button>
          <button className={secondaryButton} onClick={() => nav.action('note')}>
            New note
          </button>
          {!p && !w.state?.device && (
            <button className={secondaryButton} onClick={() => nav.action('link')}>
              <FolderOpen size={15} />
              Add existing folder
            </button>
          )}
          {!p && (
            <button className={secondaryButton} onClick={() => nav.action('new')}>
              <FolderPlus size={15} />
              New folder
            </button>
          )}
          {p && (
            <button className={secondaryButton} onClick={() => nav.action('decision')}>
              Add context
            </button>
          )}
        </div>
        {!p && (
          <>
            <div className="my-6 flex flex-wrap gap-3 text-sm text-soft">
              {(['tasks', 'ongoing', 'artifacts'] as const).map((v, i) => (
                <button key={v} className="link" onClick={() => nav.section(v)}>
                  {['Tasks', 'Ongoing', 'Artifacts'][i]}
                </button>
              ))}
            </div>
            <div className={section + ' flex items-center justify-between'}>
              <h2>Notes</h2>
              <button className="link text-xs" onClick={() => nav.section('notes')}>All notes</button>
            </div>
            {!about && (
              <p className="mb-2 text-sm text-dim">
                About me, the note every chat reads, appears here once you tell Breeze something about yourself.
              </p>
            )}
            {topNotes(w.notes, about, 8).map((n) => (
              <NoteRow key={n.id} n={n}>
                <span className="ml-auto max-w-[40%] shrink-0 truncate text-xs text-dim">{w.folderTitle(n.project) || 'Library'}</span>
                <span className="shrink-0 text-xs text-faint">{relativeTime(n.updated)}</span>
              </NoteRow>
            ))}
            {!!nav.folders.length && <h2 className={section}>Folders</h2>}
            {nav.folders.filter((f) => !f.parent).map((f) => (
              <button className={link} key={f.id} onClick={() => nav.folder(f.name)}>
                <FolderIcon color={f.color} />
                {f.title}
              </button>
            ))}
          </>
        )}
        {p?.linked && <Directory key={p.id} nav={nav} open={open} />}
        {p && nav.folders.some((f) => f.parent === p.name) && (
          <>
            <h2 className={section}>Projects</h2>
            {nav.folders.filter((f) => f.parent === p.name).map((child) => (
              <button className={link} key={child.id} onClick={() => nav.folder(child.name)}>
                <FolderIcon color={child.color} />
                {child.title}
                {child.closed && <span className="ml-auto text-xs text-dim">Closed</span>}
              </button>
            ))}
          </>
        )}
        {p && (
          <>
            <h2 className={section}>Folder context</h2>
            {!notes.some((n) => n.access === 'always') && (
              <button className="text-left text-sm leading-6 text-dim hover:text-ink" onClick={() => nav.action('decision')}>
                Save a decision or preference for every chat in this folder.
              </button>
            )}
            {notes
              .filter((n) => n.access === 'always')
              .map((n) => (
                <button
                  key={n.id}
                  className="mb-2 block w-full rounded-xl border border-line bg-surface p-3 text-left hover:border-edge"
                  onClick={() => w.openNote(n.id)}
                >
                  <span className="block text-sm font-medium">{n.title}</span>
                  <span className="line-clamp-2 text-sm text-dim">{n.body}</span>
                </button>
              ))}
          </>
        )}
        {p && (
          <>
            <div className={section + ' flex items-center justify-between'}>
              <h2>{(p.linked ? 'Breeze notes' : 'Notes') + (apps?.length ? ' and artifacts' : '')}</h2>
              {p.linked && libraryPath && (
                <button className="link text-xs" onClick={() => void reveal(false)}>Show notes on disk</button>
              )}
            </div>
            {notes.filter((n) => n.access !== 'always').map((n) => (
              <button key={n.id} className={link} onClick={() => w.openNote(n.id)}>
                <FileText size={16} className="shrink-0 text-faint" />
                <span className="truncate">{n.title}</span>
                <span className="ml-auto shrink-0 text-xs text-faint">{relativeTime(n.updated)}</span>
              </button>
            ))}
            {apps?.map((a) => (
              <button className={link} key={a.slug} onClick={() => w.openArtifact(a.slug)}>
                <ArrowUpRight size={16} />
                {a.title}
              </button>
            ))}
            {!notes.length && !apps?.length && <p className="text-sm text-dim">Notes you or Breeze create here will appear together.</p>}
          </>
        )}
        {!!chats.length && (
          <>
            <h2 className={section}>Chats</h2>
            {chats.map((t) => (
              <button key={t.id} className={link} onClick={() => w.openChat(t.id)}>
                <MessageSquare size={16} />
                <span className="truncate">{chatTitle(t)}</span>
              </button>
            ))}
          </>
        )}
      </div>
    </main>
  );
}

export function FolderForm({
  kind,
  initial,
  source,
  current,
  nav,
  close,
  done,
}: {
  kind: FolderAction;
  initial?: string;
  source?: string;
  current?: Project;
  nav: FolderNav;
  close: () => void;
  done: (p: Project, kind: FolderAction) => Promise<void>;
}) {
  const w = useWorkspace();
  const [name, setName] = useState(kind === 'rename' ? (current?.title ?? '') : kind === 'decision' ? 'Decision' : '');
  const [color, chooseColor] = useState((kind === 'rename' && current?.color) || 'Honey');
  const [body, setBody] = useState(initial ?? '');
  const [root, setRoot] = useState('');
  const [picker, setPicker] = useState<Awaited<ReturnType<typeof w.client.directories>>>();
  const [location, visit] = useState('');
  const [manual, enterPath] = useState(false);
  useEffect(() => {
    if (kind !== 'link' || manual) return;
    let live = true;
    setPicker(undefined);
    setRoot('');
    fail('');
    w.client.directories(location).then(
      (d) => {
        if (!live) return;
        setPicker(d);
        if (d.selectable) setRoot(d.path);
      },
      (e) => {
        if (live) fail(errorMessage(e, 'Could not open this directory'));
      },
    );
    return () => {
      live = false;
    };
  }, [kind, manual, location, w.client]);
  const [choice, setChoice] = useState('');
  const [busy, setBusy] = useState(false);
  const [problem, fail] = useState('');
  const doc = kind === 'note' || kind === 'decision';
  const folder = choice || name.trim() || root.trim().replaceAll('\\', '/').split('/').filter(Boolean).at(-1) || '';
  const submit = async () => {
    if (busy) return;
    setBusy(true);
    try {
      if (doc) {
        const n = await w.client.saveNote({
          title: name.trim(),
          body,
          source_chat: source,
          project: current?.name || '',
          access: kind === 'decision' ? 'always' : 'general',
        });
        await w.reload();
        close();
        w.openNote(n.id, n.project);
      } else {
        const existing = nav.folders.find((f) => f.name === folder);
        if (existing && !choice && kind !== 'rename') throw new Error('A folder with this name already exists. Choose a different name.');
        const p = choice
          ? existing!
          : await w.client.saveProject(
              kind === 'rename' ? { ...current, title: folder, color } : { name: folder, title: folder, root, color },
            );
        await done(p, kind);
        close();
      }
    } catch (e) {
      fail(errorMessage(e, 'Could not save. Try again.'));
    } finally {
      setBusy(false);
    }
  };
  const title = {
    new: 'New folder',
    link: 'Add existing folder',
    file: 'Keep together',
    rename: 'Name and color',
    note: 'New note',
    decision: 'Add folder context',
  }[kind];
  return (
    <Sheet open title={title} onClose={close}>
      <form
        className="space-y-4 overflow-auto py-2"
        onSubmit={(e) => {
          e.preventDefault();
          void submit();
        }}
      >
        {kind === 'new' && !w.state?.device && (
          <button type="button" className="link flex items-center gap-2" onClick={() => nav.action('link')}>
            <FolderOpen size={16} /> Add existing folder
          </button>
        )}
        {kind === 'file' && (
          <>
            <p className="text-dim">Keep this chat and the notes it created in one folder. Its history and attachments stay with it.</p>
            {!!nav.folders.length && (
              <select aria-label="Folder" className={inputClass} value={choice} onChange={(e) => setChoice(e.target.value)}>
                <option value="">Create a folder</option>
                {nav.folders.map((f) => (
                  <option key={f.id} value={f.name}>
                    {w.folderTitle(f.name)}
                  </option>
                ))}
              </select>
            )}
          </>
        )}
        {kind === 'link' && (
          <>
            <div className="flex items-center justify-between gap-3">
              <span className="text-dim">On this computer</span>
              <button
                type="button"
                className="link"
                onClick={() => {
                  enterPath(!manual);
                  setRoot('');
                  fail('');
                }}
              >
                {manual ? 'Browse folders' : 'Enter path'}
              </button>
            </div>
            {manual ? (
              <input
                aria-label="Directory path"
                required
                autoFocus
                className={inputClass}
                placeholder={navigator.platform.startsWith('Win') ? 'C:\\Users\\me\\Projects' : '~/Projects'}
                value={root}
                onChange={(e) => setRoot(e.target.value)}
              />
            ) : (
              picker && (
                <div className="rounded-xl border border-line">
                  <div className="flex items-center gap-2 border-b border-line p-2">
                    <button
                      type="button"
                      aria-label="Up one folder"
                      disabled={picker.parent === picker.path}
                      className="p-1 disabled:opacity-40"
                      onClick={() => visit(picker.parent)}
                    >
                      <ArrowLeft size={16} />
                    </button>
                    <span className="min-w-0 truncate text-xs" title={picker.path}>
                      {picker.path}
                    </span>
                  </div>
                  <div key={picker.path} className="max-h-[26dvh] overflow-auto p-1">
                    {picker.entries.map((d) => (
                      <button className={link} type="button" key={d.path} onClick={() => visit(d.path)}>
                        <Folder className="text-accent" size={15} />
                        <span className="flex-1 truncate text-left">{d.name}</span>
                        <ChevronRight size={14} />
                      </button>
                    ))}
                    {!picker.entries.length && <p className="p-3 text-xs text-faint">No subfolders here.</p>}
                  </div>
                  {!picker.selectable && (
                    <p className="border-t border-line p-2 text-xs text-dim">Choose a subfolder outside Breeze’s own storage.</p>
                  )}
                </div>
              )
            )}

            <p className="text-xs leading-5 text-dim">
              Files stay in place, and paired devices can browse them. Chats in this folder can work on its files with any model, and ask before changing them.
            </p>
          </>
        )}
        {!choice && (
          <label className="block">
            {doc ? 'Title' : kind === 'link' ? 'Name in Library (optional)' : 'Folder name'}
            <input
              required={kind !== 'link'}
              autoFocus={kind !== 'link' && !initial}
              className={inputClass + ' mt-1'}
              placeholder={kind === 'link' ? folder || 'Use the directory name' : doc ? 'Itinerary' : 'Lisbon trip'}
              maxLength={120}
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
          </label>
        )}
        {!doc && !choice && <FolderColors color={color} choose={chooseColor} />}
        {doc && (
          <>
            <textarea
              autoFocus={!!initial}
              className={inputClass + ' min-h-40'}
              aria-label="Note text"
              value={body}
              placeholder="Write in Markdown…"
              onChange={(e) => setBody(e.target.value)}
            />
            <p className="text-xs text-dim">
              {kind === 'decision' ? 'Every chat in this folder will use this text.' : 'Chats here can find and edit this note.'}
            </p>
          </>
        )}
        {problem && (
          <p role="alert" className="text-danger">
            {problem}
          </p>
        )}
        <div className="flex justify-end gap-2">
          <button type="button" className={secondaryButton} onClick={close}>
            Cancel
          </button>
          <button
            disabled={busy || !folder || (kind === 'link' && !root.trim()) || (kind === 'decision' && !body.trim())}
            className={primaryButton}
          >
            {kind === 'file' ? 'Keep together' : kind === 'link' ? 'Add to Library' : doc || kind === 'rename' ? 'Save' : 'Create folder'}
          </button>
        </div>
      </form>
    </Sheet>
  );
}
