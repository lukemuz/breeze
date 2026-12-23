import { useEffect, useRef, useState } from 'react';
import {
  Archive,
  ArrowLeft,
  BookOpen,
  CalendarDays,
  Download,
  History,
  Link2,
  MessageSquare,
  MoreHorizontal,
  Pencil,
  Plus,
  Search,
  Target,
  Upload,
  UserRound,
} from 'lucide-react';
import type { Note } from '../lib/api';
import { errorMessage, relativeTime } from '../lib/format';
import { aboutLines, accessFor, sharing, type Sharing, sharingOptions } from '../lib/notes';
import { dayKey, useWorkspace } from '../lib/workspace';
import { Markdown } from '../components/Markdown';
import { Menu } from '../components/Menu';
import { AboutMe } from '../components/notes/AboutMe';
import { SharingSelect } from '../components/notes/Sharing';
import { primaryButton, secondaryButton, inputClass, SectionTitle } from '../components/Cards';

const iconButton = 'inline-flex size-10 items-center justify-center rounded-xl text-zinc-400 hover:bg-white/5 hover:text-zinc-100';

function links(note: Note) {
  return Array.from(note.body.matchAll(/\[\[([^\]\n]+)\]\]/g), (m) => m[1].trim().toLowerCase());
}

export function NotesView({ selection, dirty }: { selection: { id: string }; dirty: React.MutableRefObject<boolean> }) {
  const w = useWorkspace();
  const [archive, setArchive] = useState(false);
  const list = archive ? w.archived : w.notes;
  const [q, setQ] = useState('');
  const [project, setProject] = useState('');
  const [id, setID] = useState('');
  const [draft, setDraft] = useState<Partial<Note> | null>(null);
  const [versions, setVersions] = useState<string[] | null>(null);
  const [busy, setBusy] = useState(false);
  const [selectionText, setSelectionText] = useState('');
  const file = useRef<HTMLInputElement>(null);
  const editor = useRef<HTMLTextAreaElement>(null);
  const markDirty = useRef((value: boolean) => {
    dirty.current = value;
  }).current;
  const note = w.notes.find((n) => n.id === id);
  const about = w.state?.memory.find((d) => d.key === 'profile');
  const showAbout = !!about && id === 'memory:profile';
  const open = note || showAbout || draft;
  const query = q.trim().toLowerCase();
  const projects = [...new Set(list.map((n) => n.project).filter(Boolean))].sort();
  const shown = list.filter(
    (n) => (!project || n.project === project) && [n.title, n.project, n.body].join(' ').toLowerCase().includes(query),
  );
  const related = note
    ? w.notes.filter(
        (n) => n.id !== note.id && (links(n).includes(note.title.toLowerCase()) || links(note).includes(n.title.toLowerCase())),
      )
    : [];
  const goals = w.state?.goals.filter((g) => g.note_id && g.note_id === id) || [];
  const reset = (next: string, edit: Partial<Note> | null = null) => {
    setID(next);
    setDraft(edit);
    dirty.current = false;
    setVersions(null);
    setSelectionText('');
  };
  const canLeave = () => !busy && (!dirty.current || window.confirm('Discard unsaved changes?'));
  const go = (next: string) => {
    if (canLeave()) reset(next);
  };
  const create = (title = '', body = '', group = project) => {
    if (canLeave()) {
      setArchive(false);
      reset('', { title, body, project: group, access: 'private' });
      dirty.current = !!body;
    }
  };
  useEffect(() => {
    if (selection.id) {
      setArchive(false);
      reset(selection.id);
    }
  }, [selection]);
  useEffect(() => {
    const warn = (e: BeforeUnloadEvent) => {
      if (dirty.current) {
        e.preventDefault();
        e.returnValue = true;
      }
    };
    window.addEventListener('beforeunload', warn);
    return () => window.removeEventListener('beforeunload', warn);
  }, [dirty]);
  const change = (changes: Partial<Note>) => {
    dirty.current = true;
    setDraft((d) => ({ ...d, ...changes }));
  };
  const save = async (copy = false) => {
    if (!draft?.title?.trim() || busy) return;
    setBusy(true);
    const n = await w.save(
      copy ? { ...draft, id: undefined, revision: undefined, title: draft.title + ' (copy)', access: 'private' } : draft,
    );
    setBusy(false);
    if (n) {
      reset(n.id);
      setProject('');
      setQ('');
    }
  };
  const share = async (choice: Sharing) => {
    if (!note || busy) return;
    setBusy(true);
    await w.save({ ...note, access: accessFor(choice, goals.length > 0) });
    setBusy(false);
  };
  const history = async () => {
    if (versions) {
      setVersions(null);
      return;
    }
    try {
      setVersions(await w.client.history(id));
    } catch (err) {
      w.notify(errorMessage(err, 'Cannot open history'));
    }
  };
  const version = async (v: string) => {
    if (!note) return;
    try {
      const previous = await w.client.version(id, v);
      reset(id, { ...note, title: previous.title, body: previous.body });
      dirty.current = true;
      w.notify('Earlier version loaded. Save to restore it.');
    } catch (err) {
      w.notify(errorMessage(err, 'Cannot open this version'));
    }
  };
  // A goal reads its linked note on every check, so the note must allow that.
  const follow = async (text: string) => {
    if (!note) return;
    if (note.access === 'private' && !(await w.save({ ...note, access: 'selected' }))) return;
    w.newGoal({
      note_id: note.id,
      project: note.project,
      objective: text ? 'Consider the selected passage and suggest a next step.' : '',
      passage: text || undefined,
      title: text ? '' : note.title,
      tools: [],
      profile: note.access === 'local' ? 'local' : '',
    });
  };
  const archiveNote = async () => {
    if (
      note &&
      (!goals.length || window.confirm('A goal uses this note and will lose access to it. Archive it anyway?')) &&
      (await w.save({ ...note, archived: true, access: 'private' }))
    ) {
      reset('');
      w.notify('Note archived');
    }
  };
  return (
    <div className="flex min-h-0 flex-1">
      <aside
        className={
          'w-full shrink-0 flex-col border-r border-zinc-800 bg-[#111318] p-4 md:w-64 lg:w-72 ' + (open ? 'hidden md:flex' : 'flex')
        }
      >
        <header className="mb-3 flex items-center gap-1">
          {archive ? (
            <button
              type="button"
              className="mr-auto inline-flex items-center gap-1 text-sm text-amber-300"
              onClick={() => {
                setArchive(false);
                setQ('');
                setProject('');
              }}
            >
              <ArrowLeft size={14} /> Archived notes
            </button>
          ) : (
            <h1 className="mr-auto text-lg font-semibold">Notes</h1>
          )}
          <Menu
            label="More note actions"
            className={iconButton}
            items={[
              {
                label: 'Today’s note',
                icon: CalendarDays,
                onSelect: () => {
                  if (w.daily) {
                    go(w.daily.id);
                    setArchive(false);
                  } else create(dayKey(), '', 'Daily');
                },
              },
              { label: 'Import a file', icon: Upload, onSelect: () => file.current?.click() },
              !!w.archived.length && {
                label: 'Archived notes',
                icon: Archive,
                onSelect: () => {
                  if (!canLeave()) return;
                  setArchive(true);
                  setProject('');
                  setQ('');
                  reset('');
                },
              },
            ]}
          >
            <MoreHorizontal size={18} />
          </Menu>
          <button type="button" className={primaryButton} onClick={() => create()}>
            <Plus size={15} />
            New
          </button>
          <input
            type="file"
            className="hidden"
            ref={file}
            accept=".md,.txt,.markdown"
            onChange={async (e) => {
              const f = e.target.files?.[0];
              e.target.value = '';
              if (!f) return;
              if (f.size > 1024 * 1024) return w.notify('Choose a file under 1 MiB');
              create(f.name.replace(/\.(md|txt|markdown)$/i, ''), await f.text());
            }}
          />
        </header>
        <div className="relative">
          <Search size={14} className="absolute top-3 left-3 text-zinc-500" />
          <input
            type="search"
            aria-label="Search notes"
            placeholder="Search notes"
            className={inputClass + ' pl-9'}
            value={q}
            onChange={(e) => setQ(e.target.value)}
          />
        </div>
        {projects.length > 1 && (
          <select
            aria-label="Filter by project"
            className={inputClass + ' mt-2'}
            value={project}
            onChange={(e) => setProject(e.target.value)}
          >
            <option value="">All projects</option>
            {projects.map((p) => (
              <option key={p}>{p}</option>
            ))}
          </select>
        )}
        <div className="mt-3 flex-1 space-y-1 overflow-y-auto">
          {w.problem && (
            <p role="alert" className="text-xs text-rose-300">
              {w.problem}
            </p>
          )}
          {about && !archive && !project && ['about me', about.content.toLowerCase()].some((t) => t.includes(query)) && (
            <button
              type="button"
              aria-current={showAbout ? 'page' : undefined}
              onClick={() => go('memory:profile')}
              className={
                'mb-2 flex w-full items-center gap-3 rounded-xl border border-amber-400/20 p-3 text-left ' +
                (showAbout ? 'bg-amber-400/10' : 'hover:bg-amber-400/5')
              }
            >
              <UserRound size={18} className="shrink-0 text-amber-300" />
              <span className="min-w-0">
                <span className="block text-sm font-medium">About me</span>
                <span className="block truncate text-xs text-zinc-400">
                  {aboutLines(about.content)
                    .filter((l) => !l.heading)
                    .map((l) => l.text)
                    .join(' · ') || 'What every chat should know'}
                </span>
              </span>
            </button>
          )}
          {!shown.length && (
            <p className="p-2 text-sm text-zinc-500">
              {list.length ? 'No matching notes.' : archive ? 'Nothing archived.' : 'No notes yet.'}
            </p>
          )}
          {archive
            ? shown.map((n) => (
                <div key={n.id} className="flex items-center gap-2 rounded-xl px-3 py-1 hover:bg-zinc-800/50">
                  <span className="min-w-0 flex-1 truncate text-sm">{n.title}</span>
                  <button
                    type="button"
                    className="p-2 text-xs text-amber-300"
                    onClick={async () => {
                      const saved = await w.save({ ...n, archived: false });
                      if (saved) {
                        setArchive(false);
                        reset(saved.id);
                      }
                    }}
                  >
                    Restore
                  </button>
                </div>
              ))
            : shown.map((n) => (
                <button
                  type="button"
                  key={n.id}
                  aria-current={n.id === id ? 'page' : undefined}
                  onClick={() => go(n.id)}
                  className={'block w-full rounded-xl p-3 text-left ' + (n.id === id ? 'bg-zinc-800' : 'hover:bg-zinc-800/50')}
                >
                  <span className="block truncate text-sm font-medium">{n.title}</span>
                  <span className="mt-1 block truncate text-xs text-zinc-400">
                    {[
                      relativeTime(n.updated),
                      n.project,
                      sharing(n.access) !== 'private' && sharingOptions.find((o) => o.id === n.access)?.label,
                    ]
                      .filter(Boolean)
                      .join(' · ')}
                  </span>
                </button>
              ))}
        </div>
      </aside>
      <section className={'min-w-0 flex-1 flex-col overflow-y-auto px-5 py-6 lg:px-10 ' + (open ? 'flex' : 'hidden md:flex')}>
        <div className="mx-auto flex w-full max-w-3xl flex-1 flex-col gap-5">
          {open && (
            <button type="button" className="inline-flex items-center gap-1 text-sm text-zinc-400 md:hidden" onClick={() => go('')}>
              <ArrowLeft size={15} />
              Notes
            </button>
          )}
          {draft ? (
            <fieldset
              disabled={busy}
              className="flex min-w-0 flex-1 flex-col gap-4"
              onKeyDown={(e) => {
                if ((e.metaKey || e.ctrlKey) && e.key === 's') {
                  e.preventDefault();
                  void save();
                }
              }}
            >
              <input
                autoFocus={!draft.id}
                className="w-full border-0 bg-transparent text-2xl font-semibold outline-none"
                placeholder="Title"
                aria-label="Note title"
                value={draft.title}
                onChange={(e) => change({ title: e.target.value })}
              />
              <textarea
                ref={editor}
                aria-label="Note text"
                value={draft.body}
                onChange={(e) => change({ body: e.target.value })}
                placeholder="Write anything. Markdown works."
                className="min-h-60 flex-1 resize-y rounded-xl border border-zinc-800 bg-zinc-950/50 p-4 text-[15px] leading-7 outline-none focus:border-amber-500/40"
              />
              <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-zinc-500">
                <button
                  type="button"
                  className="rounded-lg py-1 text-amber-300"
                  onClick={() => {
                    change({ body: (draft.body ? draft.body.trimEnd() + '\n' : '') + '- [ ] ' });
                    editor.current?.focus();
                  }}
                >
                  + Add a task
                </button>
                <span>Type @2027-01-31 after a task to give it a due date, or [[Note title]] to link a note.</span>
              </div>
              <div className="grid gap-4 border-t border-white/5 pt-4 sm:grid-cols-2">
                <SharingSelect value={sharing(draft.access)} onChange={(v) => change({ access: accessFor(v, goals.length > 0) })} />
                <label className="text-xs text-zinc-400">
                  Project (optional)
                  <input
                    className={inputClass + ' mt-1'}
                    list="note-projects"
                    value={draft.project}
                    onChange={(e) => change({ project: e.target.value })}
                  />
                </label>
                <datalist id="note-projects">
                  {projects.map((p) => (
                    <option value={p} key={p} />
                  ))}
                </datalist>
              </div>
              <div className="flex flex-wrap items-center justify-end gap-2">
                <button type="button" className={secondaryButton} onClick={() => go(id)}>
                  Cancel
                </button>
                {note && note.revision !== draft.revision ? (
                  <button type="button" className={primaryButton} onClick={() => void save(true)}>
                    Changed elsewhere · Save a copy
                  </button>
                ) : (
                  <button type="button" className={primaryButton} disabled={!draft.title?.trim()} onClick={() => void save()}>
                    Save
                  </button>
                )}
              </div>
            </fieldset>
          ) : showAbout ? (
            <AboutMe doc={about} onDirty={markDirty} />
          ) : note ? (
            <>
              <header className="space-y-3">
                <div className="flex items-start gap-1">
                  <h1 className="mr-auto min-w-0 text-2xl font-semibold tracking-tight break-words sm:text-3xl">{note.title}</h1>
                  <button
                    type="button"
                    className={iconButton + ' shrink-0'}
                    aria-label="Edit note"
                    title="Edit"
                    onClick={() => reset(id, note)}
                  >
                    <Pencil size={17} />
                  </button>
                  <Menu
                    label="More actions for this note"
                    className={iconButton + ' shrink-0'}
                    items={[
                      { label: 'Start a goal from this', icon: Target, onSelect: () => void follow('') },
                      { label: versions ? 'Hide earlier versions' : 'Earlier versions', icon: History, onSelect: () => void history() },
                      {
                        label: 'Download',
                        icon: Download,
                        download: { name: note.title + '.md', href: 'data:text/markdown;charset=UTF-8,' + encodeURIComponent(note.body) },
                      },
                      { label: 'Archive', icon: Archive, onSelect: () => void archiveNote() },
                    ]}
                  >
                    <MoreHorizontal size={18} />
                  </Menu>
                </div>
                <p className="text-xs text-zinc-500">
                  Updated {relativeTime(note.updated)}
                  {note.project && ' · ' + note.project}
                  {note.origin === 'assistant' && ' · Written by Breeze'}
                  {note.source_chat && (
                    <a className="ml-2 text-amber-300 hover:underline" href={'#conversation=' + note.source_chat}>
                      From this chat
                    </a>
                  )}
                </p>
                <div className="flex flex-wrap items-start gap-x-6 gap-y-3">
                  {note.access !== 'local' && (
                    <button type="button" className={primaryButton} onClick={() => w.discuss(note)}>
                      <MessageSquare size={14} />
                      Chat about this
                    </button>
                  )}
                  <SharingSelect value={sharing(note.access)} disabled={busy} onChange={(v) => void share(v)} />
                </div>
              </header>
              {versions && (
                <div className="max-h-44 overflow-y-auto rounded-xl bg-zinc-900 p-3 text-sm">
                  {versions.length ? 'Open a version to look at it before restoring.' : 'No earlier versions.'}
                  {versions.map((v) => (
                    <button type="button" key={v} onClick={() => version(v)} className="block py-1 text-xs text-amber-300">
                      {new Date(Number(v.slice(0, 13))).toLocaleString()}
                    </button>
                  ))}
                </div>
              )}
              <div
                onMouseUp={() => setSelectionText(window.getSelection()?.toString().trim() || '')}
                className="border-t border-white/5 pt-4 break-words"
              >
                <Markdown content={note.body || '*This note is empty.*'} tasks={note.tasks} onToggle={(t) => void w.toggle(note, t)} />
              </div>
              {(selectionText || goals.length > 0) && (
                <div className="flex flex-wrap items-center gap-2 border-t border-zinc-800 pt-4">
                  {selectionText && (
                    <button type="button" className={secondaryButton} onClick={() => void follow(selectionText)}>
                      <Target size={14} />
                      Start a goal from the selected text
                    </button>
                  )}
                  {goals.map((g) => (
                    <button type="button" className={secondaryButton} key={g.id} onClick={() => w.openGoal(g.id)}>
                      <Target size={14} />
                      {g.title} · {g.status.replace('_', ' ')}
                    </button>
                  ))}
                </div>
              )}
              {related.length > 0 && (
                <div className="flex flex-wrap items-center gap-2">
                  <SectionTitle>Linked notes</SectionTitle>
                  {related.map((n) => (
                    <button type="button" key={n.id} className={secondaryButton} onClick={() => go(n.id)}>
                      <Link2 size={13} />
                      {n.title}
                    </button>
                  ))}
                </div>
              )}
            </>
          ) : (
            <div className="m-auto max-w-sm text-center">
              <BookOpen className="mx-auto mb-4 text-amber-400" size={32} />
              <h2 className="text-xl font-semibold">Give Breeze something to work with</h2>
              <p className="my-3 text-sm leading-6 text-zinc-400">
                Write down what’s worth keeping, then add it to any chat. You decide which notes Breeze can use, and how.
              </p>
              <button type="button" className={primaryButton} onClick={() => create()}>
                Write a note
              </button>
            </div>
          )}
        </div>
      </section>
    </div>
  );
}
