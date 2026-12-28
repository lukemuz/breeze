import { ChevronRight, FilePlus2, FolderOpen, FolderPlus, Link2, MoreHorizontal, Pin, Plus, X } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import type { FolderItem, FolderPlace, Project } from '../lib/api';
import type { FileView, FolderNav } from '../components/Folders';
import { Menu } from '../components/Menu';
import { errorMessage } from '../lib/format';
import type { Source } from '../lib/start';
import { useWorkspace } from '../lib/workspace';
import { DirIcon, DocIcon } from './Icons';

/** A directory in the tree. Notes and pages of a linked folder are kept apart from its own files. */
interface Dir {
  folder: string;
  path: string;
  linked: boolean;
}
const keyOf = (d: Dir) => (d.linked ? 'at:' : 'in:') + d.folder + '/' + d.path;
const HOME: Dir = { folder: '', path: '', linked: false };
const OPEN = 'breeze.tree';

/** Real folders on the computer as a clean file tree. What the open chat uses is marked inline. */
export function Explorer({
  nav,
  sources,
  current,
  openFile,
  go,
}: {
  nav: FolderNav;
  sources: Source[];
  /** What is open in the canvas now, in the words of Source.is. */
  current?: string;
  openFile: (file: FileView) => void;
  /** Closes the sidebar first on narrow screens. */
  go: (act: () => void) => () => void;
}) {
  const w = useWorkspace();
  const [opened, setOpened] = useState<Record<string, boolean>>(() => {
    try {
      return JSON.parse(localStorage.getItem(OPEN) || '{}') ?? {};
    } catch {
      return {};
    }
  });
  const [lists, setLists] = useState<Record<string, FolderPlace | string>>({});
  const isOpen = (d: Dir) => opened[keyOf(d)] ?? (d.folder === '' && d.path === '' && !d.linked);
  const open = (changes: Record<string, boolean>) =>
    setOpened((old) => {
      const next = { ...old, ...changes };
      localStorage.setItem(OPEN, JSON.stringify(next));
      return next;
    });

  const load = async (d: Dir) => {
    let list: FolderPlace | string;
    try {
      const { places } = await w.client.contents(d.folder, d.path);
      list = places.find((p) => p.linked === d.linked) ?? { path: '', linked: d.linked, items: [] };
    } catch (e) {
      list = errorMessage(e, 'Cannot read this folder');
    }
    setLists((old) => ({ ...old, [keyOf(d)]: list }));
  };
  const showing = useRef(new Map<string, Dir>());
  showing.current = new Map();
  const seen = w.notes.map((n) => n.revision).join() + w.state?.artifacts.map((a) => a.updated_at + a.file).join() + w.folders.length;
  useEffect(() => {
    const all = () => showing.current.forEach((d) => void load(d));
    all();
    window.addEventListener('focus', all);
    return () => window.removeEventListener('focus', all);
  }, [w.client, seen]);

  // A file or sub-project in use auto-expands so it's never hidden in a closed folder.
  const using = new Map(sources.map((s) => [s.is, s]));
  const file = sources.find((s) => s.is.startsWith('file:'));
  const activeSub = sources
    .filter((s) => s.is.startsWith('folder:'))
    .map((s) => w.folders.find((f) => f.name === s.is.slice(7) && f.linked && f.parent))
    .find(Boolean);
  useEffect(() => {
    if (!file?.within) return;
    const { folder, path } = file.within;
    const parts = path.split('/').slice(0, -1);
    const dirs = [...parts.keys(), parts.length].map((n) => ({ folder, path: parts.slice(0, n).join('/'), linked: true }));
    open(Object.fromEntries(dirs.map((d) => [keyOf(d), true])));
    dirs.forEach((d) => void load(d));
  }, [file?.is]);
  useEffect(() => {
    if (!activeSub) return;
    const chain: Project[] = [];
    for (let cur: Project | undefined = activeSub; cur?.parent; ) {
      const parent = w.folders.find((f) => f.name === cur!.parent);
      if (!parent) break;
      chain.unshift(parent);
      cur = parent;
    }
    if (!chain.length) return;
    const root = chain[0];
    const parts = [...chain.slice(1).map((p) => p.subdir || ''), activeSub.subdir || ''].filter(Boolean);
    const dirs = parts.slice(0, -1).map((_, i) => ({ folder: root.name, path: parts.slice(0, i + 1).join('/'), linked: true }));
    dirs.unshift({ folder: root.name, path: '', linked: true });
    open(Object.fromEntries(dirs.map((d) => [keyOf(d), true])));
    dirs.forEach((d) => void load(d));
  }, [activeSub?.name]);

  const preview = async (folder: string, path: string) => {
    try {
      openFile({ path, folder, data: await w.client.preview(folder, path) });
    } catch (e) {
      w.notify(errorMessage(e, 'This file has no preview here. Open it in your file manager.'));
    }
  };
  const act = (what: Promise<unknown>) => void what.catch((e) => w.notify(errorMessage(e, 'Could not open this folder')));

  const mark = (is: string) => {
    const s = using.get(is);
    if (!s) return null;
    if (s.always) return <em className="always-tag">always</em>;
    return s.drop ? (
      <button type="button" className="drop" aria-label={'Stop using ' + s.name} title="Stop using this" onClick={s.drop}>
        <em>in use</em>
        <X size={12} />
      </button>
    ) : (
      <em>in use</em>
    );
  };
  const indent = (depth: number) => ({ paddingLeft: 0.25 + depth * 0.85 + 'rem' });

  const directory = (d: Dir, label: React.ReactNode, tooltip: string, depth: number, is?: string, linkedBadge?: boolean) => {
    const on = isOpen(d);
    if (on) showing.current.set(keyOf(d), d);
    const list = lists[keyOf(d)];
    return (
      <li key={keyOf(d)}>
        <div className="studio-tree-row" data-used={(is && using.has(is)) || undefined}>
          <button
            type="button"
            className="name"
            style={indent(depth)}
            aria-expanded={on}
            title={tooltip}
            onClick={() => {
              if (!on) void load(d);
              open({ [keyOf(d)]: !on });
            }}
          >
            <ChevronRight size={13} className="twist" />
            <DirIcon open={on} />
            <span className="min-w-0 flex-1 truncate font-medium">{label}</span>
            {linkedBadge && !using.has(is || '') && <Link2 size={12} className="shrink-0 text-faint" />}
          </button>
          {is && mark(is)}
          <Menu
            label={'Options for ' + tooltip}
            className="more"
            items={[
              !d.path && { label: 'New chat here', onSelect: go(() => nav.start(d.folder)) },
              !!d.path && { label: 'Work in this folder', onSelect: go(() => act(nav.workIn(d.folder, d.path))) },
              !d.path && { label: 'Browse folder', onSelect: go(() => nav.folder(d.folder)) },
              !d.path &&
                w.state?.can_open_folders && {
                  label: 'Open in file manager',
                  onSelect: () => act(w.client.openFolder(d.folder, d.linked)),
                },
            ]}
          >
            <MoreHorizontal size={14} />
          </Menu>
        </div>
        {on && typeof list === 'string' && (
          <p className="py-1 text-xs text-faint" style={indent(depth + 2)}>
            {list}
          </p>
        )}
        {on && list && typeof list !== 'string' && <ul>{inside(d, list, depth + 1)}</ul>}
      </li>
    );
  };

  const inside = (d: Dir, list: FolderPlace, depth: number) => {
    const items: FolderItem[] = [...list.items];
    if (d === HOME)
      for (const f of w.folders)
        if (!f.linked && !f.parent && !items.some((it) => it.folder === f.name))
          items.unshift({ name: f.title, dir: true, folder: f.name, modified: '' });
    const rows = items.map((it) => {
      const path = d.path ? d.path + '/' + it.name : it.name;
      if (it.dir && (it.folder || d.linked)) {
        const next: Dir = it.folder ? { folder: it.folder, path: '', linked: false } : { folder: d.folder, path, linked: true };
        const own = it.folder && !w.folders.find((f) => f.name === it.folder)?.linked;
        const sub = d.linked
          ? w.folders.find((f) => {
              if (!f.linked || !f.parent || f.closed) return false;
              const segs: string[] = [];
              let cur: Project | undefined = f;
              while (cur?.parent) {
                if (cur.subdir) segs.unshift(cur.subdir);
                cur = w.folders.find((x) => x.name === cur!.parent);
              }
              return cur?.name === d.folder && segs.join('/') === path;
            })
          : undefined;
        return directory(next, it.name, it.name, depth, own ? 'folder:' + it.folder : sub ? 'folder:' + sub.name : undefined);
      }
      const is = it.note ? 'note:' + it.note : it.page ? 'page:' + it.page : 'file:' + d.folder + '/' + path;
      const openItem = it.note
        ? () => w.openNote(it.note!, d.folder)
        : it.page
          ? () => w.openArtifact(it.page!)
          : d.linked && !it.dir
            ? () => void preview(d.folder, path)
            : undefined;
      const dot = it.name.lastIndexOf('.');
      const pinned = !!(it.page && w.state?.artifacts.find((a) => a.slug === it.page)?.pinned);
      return (
        <li key={it.name}>
          <div className="studio-tree-row" data-used={using.has(is) || undefined}>
            <button
              type="button"
              className="name"
              style={indent(depth)}
              aria-current={current === is ? 'page' : undefined}
              disabled={!openItem}
              title={it.name}
              onClick={openItem && go(openItem)}
            >
              <span className="twist" />
              <DocIcon name={it.name} page={!!it.page} />
              <span className="min-w-0 flex-1 truncate">
                {dot > 0 && !it.dir ? it.name.slice(0, dot) : it.name}
                {dot > 0 && !it.dir && <span className="text-faint">{it.name.slice(dot)}</span>}
              </span>
              {pinned && !using.has(is) && <Pin size={11} className="shrink-0 text-faint" aria-label="Pinned" />}
            </button>
            {mark(is)}
          </div>
        </li>
      );
    });
    if (!rows.length)
      rows.push(
        <li key="">
          <p className="py-1 text-xs text-faint" style={indent(depth + 1)}>
            Empty
          </p>
        </li>,
      );
    if (list.more)
      rows.push(
        <li key="…">
          <p className="py-1 text-xs text-faint" style={indent(depth + 1)}>
            and {list.more} more
          </p>
        </li>,
      );
    return rows;
  };

  const away = w.state?.device;
  const linkedFolders = w.folders.filter((f) => f.linked && !f.parent);

  return (
    <section aria-label="Files">
      <div className="mb-1 flex items-center justify-between px-2.5">
        <span className="text-[11px] font-semibold tracking-wider text-faint uppercase">
          {away ? 'Computer files' : 'Files'}
        </span>
        <Menu
          label="Add file or folder"
          className="grid size-6 place-items-center rounded-md text-faint hover:bg-hover hover:text-ink"
          items={[
            { label: 'New note', icon: FilePlus2, onSelect: go(() => nav.action('note')) },
            !away && { label: 'Link folder on computer…', icon: FolderOpen, onSelect: go(() => nav.action('link')) },
            { label: 'New folder…', icon: FolderPlus, onSelect: go(() => nav.action('new')) },
          ]}
        >
          <Plus size={14} />
        </Menu>
      </div>
      <ul className="space-y-0.5">
        {w.state?.files_path && directory(HOME, w.state?.companion_name || 'Breeze', w.state.files_path, 0, 'folder:')}
        {linkedFolders.map((f) =>
          directory({ folder: f.name, path: '', linked: true }, f.title, f.path || f.title, 0, 'folder:' + f.name, true),
        )}
      </ul>
    </section>
  );
}
