import { useEffect, useRef, useState } from 'react';
import {
  ArrowLeft,
  BookOpen,
  CalendarDays,
  Download,
  History,
  Link2,
  Lock,
  MessageSquare,
  Pencil,
  Pin,
  Plus,
  Search,
  Target,
  Upload,
} from 'lucide-react';
import type { Note, NoteAccess } from '../lib/api';
import { errorMessage, relativeTime } from '../lib/format';
import { dayKey, useWorkspace } from '../lib/workspace';
import { Markdown } from '../components/Markdown';
import { primaryButton, secondaryButton, inputClass, SectionTitle } from '../components/Cards';

const policies: Record<NoteAccess, string> = {
  private: 'Private · no AI',
  local: 'Local goals only',
  selected: 'Linked goals only',
  general: 'Chat and linked goals',
};
function links(note: Note) {
  return Array.from(note.body.matchAll(/\[\[([^\]\n]+)\]\]/g), (m) => m[1].trim().toLowerCase());
}

export function TaskList({ notes, all = false, limit = 100 }: { notes: Note[]; all?: boolean; limit?: number }) {
  const w = useWorkspace();
  const rows = notes
    .flatMap((n) => n.tasks.map((t) => ({ n, t })))
    .filter((r) => all || !r.t.done)
    .sort((a, b) => (a.t.due || 'z').localeCompare(b.t.due || 'z'));
  const [expanded, setExpanded] = useState(false);
  return (
    <div className="divide-y divide-white/5">
      {rows.slice(0, expanded ? undefined : limit).map(({ n, t }) => (
        <div key={n.id + '-' + t.line} className="flex items-center gap-3 py-2.5 text-sm">
          <input
            type="checkbox"
            checked={t.done}
            aria-label={t.text}
            className="size-4 shrink-0 cursor-pointer accent-amber-500"
            onChange={() => void w.toggle(n, t)}
          />
          <button className="min-w-0 flex-1 text-left hover:text-amber-300" onClick={() => w.openNote(n.id)}>
            <span className={'block break-words ' + (t.done ? 'text-zinc-500 line-through' : '')}>{t.text}</span>
            {!all && <span className="block truncate text-xs text-zinc-500">{n.title}</span>}
          </button>
          {t.due && (
            <span className={'text-xs ' + (!t.done && t.due <= dayKey() ? 'text-amber-300' : 'text-zinc-400')}>
              {t.due === dayKey() ? 'Today' : t.due}
            </span>
          )}
        </div>
      ))}
      {rows.length > limit && (
        <button className="pt-2 text-xs text-amber-300" onClick={() => setExpanded(!expanded)}>
          {expanded ? 'Show less' : 'All ' + rows.length + ' tasks'}
        </button>
      )}
    </div>
  );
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
  const note = w.notes.find((n) => n.id === id);
  const sharedDocs = w.state?.memory ?? [];
  const shared = sharedDocs.find((d) => 'memory:' + d.key === id);
  const pinned =
    archive || project
      ? []
      : sharedDocs.filter((d) => [d.title, d.key, d.content].join(' ').toLowerCase().includes(q.trim().toLowerCase()));
  const projects = [...new Set(list.map((n) => n.project).filter(Boolean))].sort();
  const shown = list.filter(
    (n) => (!project || n.project === project) && [n.title, n.project, n.body].join(' ').toLowerCase().includes(q.trim().toLowerCase()),
  );
  const projectGoals = project && !archive ? (w.state?.goals.filter((g) => g.project === project && g.status !== 'done') ?? []) : [];
  const related = note
    ? w.notes.filter(
        (n) => n.id !== note.id && (links(n).includes(note.title.toLowerCase()) || links(note).includes(n.title.toLowerCase())),
      )
    : [];
  const goals = w.state?.goals.filter((g) => g.note_id === id) || [];
  const reset = (next: string, edit: Partial<Note> | null = null) => {
    setID(next);
    setDraft(edit);
    dirty.current = false;
    setVersions(null);
    setSelectionText('');
  };
  const canLeave = () => !busy && (!dirty.current || window.confirm('Discard unsaved note changes?'));
  const open = (next: string) => {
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
  const saveShared = async () => {
    if (busy || !shared || !draft) return;
    setBusy(true);
    try {
      await w.client.saveMemory(shared.key, draft.body ?? '');
      w.refresh();
      reset(id);
      w.notify('Shared note saved');
    } catch (err) {
      w.notify(errorMessage(err, 'Could not save this shared note'));
    } finally {
      setBusy(false);
    }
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
      w.notify('Note saved');
    }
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
      w.notify('Previous text loaded as a draft. Review and save to restore.');
    } catch (err) {
      w.notify(errorMessage(err, 'Cannot open revision'));
    }
  };
  const follow = (text: string) => {
    if (!note) return;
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
  return (
    <div className="flex min-h-0 flex-1">
      <aside
        className={
          'w-full shrink-0 flex-col border-r border-zinc-800 bg-[#111318] p-4 md:w-64 lg:w-72 ' +
          (note || shared || draft ? 'hidden md:flex' : 'flex')
        }
      >
        <header className="mb-4 flex items-center justify-between">
          <h1 className="text-lg font-semibold">Notes</h1>
          <button className={primaryButton} onClick={() => create()}>
            <Plus size={15} />
            New note
          </button>
        </header>
        <div className="relative mb-2">
          <Search size={14} className="absolute top-3 left-3 text-zinc-500" />
          <input
            type="search"
            placeholder="Search notes or #tags"
            className={inputClass + ' pl-9'}
            value={q}
            onChange={(e) => setQ(e.target.value)}
          />
        </div>
        <select aria-label="Filter by project" className={inputClass} value={project} onChange={(e) => setProject(e.target.value)}>
          <option value="">All projects</option>
          {projects.map((p) => (
            <option key={p}>{p}</option>
          ))}
        </select>
        <div className="my-3 flex gap-2">
          <button
            className={secondaryButton}
            onClick={() => {
              if (w.daily) {
                open(w.daily.id);
                setArchive(false);
              } else create(dayKey(), '', 'Daily');
            }}
          >
            <CalendarDays size={14} />
            Daily note
          </button>
          <button className={secondaryButton} onClick={() => file.current?.click()}>
            <Upload size={14} />
            Import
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
        </div>
        {(!!w.archived.length || archive) && (
          <button
            className="mb-2 self-start text-xs text-amber-300"
            onClick={() => {
              if (canLeave()) {
                setArchive(!archive);
                setProject('');
                setQ('');
                reset('');
              }
            }}
          >
            {archive ? '← Back to notes' : 'Archived · ' + w.archived.length}
          </button>
        )}
        <div className="flex-1 space-y-1 overflow-y-auto">
          {!!projectGoals.length && (
            <div className="mb-3 border-b border-zinc-800 pb-3">
              <SectionTitle>Project goals</SectionTitle>
              {projectGoals.map((g) => (
                <button
                  key={g.id}
                  onClick={() => w.openGoal(g.id)}
                  className="mt-2 flex w-full items-center gap-2 text-left text-xs text-amber-200"
                >
                  <Target size={14} />
                  <span className="truncate">{g.title}</span>
                </button>
              ))}
            </div>
          )}
          {w.problem && (
            <p role="alert" className="text-xs text-rose-300">
              {w.problem}
            </p>
          )}
          {pinned.length > 0 && (
            <div className="mb-3 border-b border-zinc-800 pb-3">
              <div className="mb-1 flex items-center gap-1.5 text-xs font-medium text-amber-300">
                <Pin size={12} /> Always in Chat
              </div>
              {pinned.map((d) => (
                <button
                  key={d.key}
                  onClick={() => open('memory:' + d.key)}
                  className={
                    'block w-full truncate rounded-lg px-3 py-2 text-left text-sm ' +
                    (shared?.key === d.key ? 'bg-zinc-800' : 'hover:bg-zinc-800/50')
                  }
                >
                  {d.title}
                </button>
              ))}
            </div>
          )}
          {!shown.length && !pinned.length && (
            <p className="p-2 text-sm text-zinc-500">
              {archive || w.notes.length ? 'No matching notes.' : 'Start with a daily note or import a Markdown file.'}
            </p>
          )}
          {archive
            ? shown.map((n) => (
                <button
                  key={n.id}
                  className="block py-2 text-left text-sm text-zinc-300 hover:text-amber-300"
                  onClick={async () => {
                    const saved = await w.save({ ...n, archived: false });
                    if (saved) {
                      setArchive(false);
                      reset(saved.id);
                    }
                  }}
                >
                  Restore · {n.title}
                </button>
              ))
            : shown.map((n) => (
                <button
                  key={n.id}
                  onClick={() => open(n.id)}
                  className={'block w-full rounded-xl p-3 text-left ' + (n.id === id ? 'bg-zinc-800' : 'hover:bg-zinc-800/50')}
                >
                  <span className="flex items-center gap-2 text-sm font-medium">
                    <span className="flex-1 truncate">{n.title}</span>
                    {n.access === 'private' && <Lock size={12} className="text-zinc-500" />}
                  </span>
                  <span className="mt-1 block truncate text-xs text-zinc-400">
                    {n.project || 'Unfiled'} · {relativeTime(n.updated)}
                  </span>
                </button>
              ))}
        </div>
      </aside>
      <section
        className={'min-w-0 flex-1 flex-col overflow-y-auto px-5 py-6 lg:px-10 ' + (note || shared || draft ? 'flex' : 'hidden md:flex')}
      >
        <div className="mx-auto flex w-full max-w-3xl flex-1 flex-col gap-5">
          <button className="inline-flex items-center gap-1 text-xs text-zinc-400 md:hidden" onClick={() => open('')}>
            <ArrowLeft size={14} />
            All notes
          </button>
          {shared ? (
            <>
              <h2 className="text-xl font-semibold">{shared.title}</h2>
              <p className="text-sm text-zinc-400">
                Pinned profile · Included in every chat and in goals with Profile access.
                {shared.key === 'today' && ' A new journal starts each day.'}
              </p>
              {draft ? (
                <>
                  <textarea
                    autoFocus
                    aria-label="Shared note text"
                    className={inputClass + ' min-h-64 flex-1 font-mono text-sm'}
                    disabled={busy}
                    value={draft.body}
                    onChange={(e) => change({ body: e.target.value })}
                  />
                  <div className="flex justify-end gap-2">
                    <button className={secondaryButton} disabled={busy} onClick={() => open(id)}>
                      Cancel
                    </button>
                    <button className={primaryButton} disabled={busy || draft.title !== shared.title} onClick={saveShared}>
                      Save shared note
                    </button>
                  </div>
                </>
              ) : (
                <>
                  <div className="flex flex-wrap gap-2">
                    <button className={primaryButton} onClick={() => reset(id, { title: shared.title, body: shared.content })}>
                      Edit
                    </button>
                    <button className={secondaryButton} onClick={() => create(shared.title, shared.content, 'From memory')}>
                      Copy to private draft
                    </button>
                  </div>
                  <Markdown content={shared.content || 'Nothing saved yet.'} />
                </>
              )}
            </>
          ) : draft ? (
            <fieldset
              disabled={busy}
              className="flex flex-1 flex-col gap-4"
              onKeyDown={(e) => {
                if ((e.metaKey || e.ctrlKey) && e.key === 's') {
                  e.preventDefault();
                  void save();
                }
              }}
            >
              <input
                autoFocus
                className="w-full border-0 bg-transparent text-2xl font-semibold outline-none"
                placeholder="Note title"
                value={draft.title}
                onChange={(e) => change({ title: e.target.value })}
              />
              <div className="grid gap-2 lg:grid-cols-2">
                <input
                  className={inputClass}
                  placeholder="Project (optional)"
                  list="note-projects"
                  value={draft.project}
                  onChange={(e) => change({ project: e.target.value })}
                />
                <datalist id="note-projects">
                  {projects.map((p) => (
                    <option value={p} key={p} />
                  ))}
                </datalist>
                <select
                  className={inputClass}
                  aria-label="Note access"
                  value={draft.access}
                  onChange={(e) => change({ access: e.target.value as NoteAccess })}
                >
                  {Object.entries(policies).map(([k, v]) => (
                    <option key={k} value={k}>
                      {v}
                    </option>
                  ))}
                </select>
              </div>
              {draft.access !== 'private' && (
                <p className="text-xs text-zinc-400">
                  {draft.access === 'general' && 'Main Chat can find this note, read it and propose changes. '}
                  Shared content can remain in existing results and history if you change access later.
                </p>
              )}
              <textarea
                ref={editor}
                value={draft.body}
                onChange={(e) => change({ body: e.target.value })}
                placeholder={'Write in Markdown…\n\nLink a [[note]], add #tags or use - [ ] for a task.'}
                className="min-h-60 flex-1 resize-y rounded-xl border border-zinc-800 bg-zinc-950/50 p-4 font-mono text-sm leading-7 outline-none focus:border-amber-500/40"
              />
              <div className="flex flex-wrap items-center gap-2">
                <button
                  className={secondaryButton}
                  onClick={() => {
                    change({ body: (draft.body ? draft.body + '\n' : '') + '- [ ] ' });
                    editor.current?.focus();
                  }}
                >
                  + Task
                </button>
                <span className="mr-auto text-xs text-zinc-500">Due date @YYYY-MM-DD</span>
                <button className={secondaryButton} onClick={() => open(id)}>
                  Cancel
                </button>
                {note && note.revision !== draft.revision ? (
                  <button className={primaryButton} onClick={() => void save(true)}>
                    Changed elsewhere · Save a copy
                  </button>
                ) : (
                  <button className={primaryButton} disabled={!draft.title?.trim()} onClick={() => void save()}>
                    Save note
                  </button>
                )}
              </div>
            </fieldset>
          ) : note ? (
            <>
              <div className="flex flex-wrap items-center gap-2 text-xs text-zinc-400">
                <span className="mr-auto">
                  {note.project ? (
                    <button
                      className="text-amber-200"
                      onClick={() => {
                        setProject(note.project);
                        setQ('');
                        open('');
                      }}
                    >
                      {note.project}
                    </button>
                  ) : (
                    'Unfiled'
                  )}{' '}
                  · {policies[note.access]}
                  {note.origin === 'assistant' ? ' · From Breeze' : ''}
                  {note.source_chat && <a className="ml-2 text-amber-300 hover:underline" href={'#conversation=' + note.source_chat}>Source conversation</a>}
                </span>
                <button
                  className={secondaryButton}
                  onClick={async () => {
                    if (
                      window.confirm(
                        'Archive this note? Tasks will be hidden and linked goals will lose access. You can restore it later.',
                      ) &&
                      (await w.save({ ...note, archived: true, access: 'private' }))
                    )
                      reset('');
                  }}
                >
                  Archive
                </button>
                <button className={secondaryButton} onClick={history}>
                  <History size={14} />
                  History
                </button>
                <a
                  className={secondaryButton}
                  download={note.title + '.md'}
                  href={'data:text/markdown;charset=UTF-8,' + encodeURIComponent(note.body)}
                >
                  <Download size={14} />
                  Export
                </a>
                <button className={secondaryButton} onClick={() => reset(id, note)}>
                  <Pencil size={14} />
                  Edit
                </button>
              </div>
              {versions && (
                <div className="max-h-44 overflow-y-auto rounded-xl bg-zinc-900 p-3 text-sm">
                  {versions.length ? 'Open a revision to review before saving.' : 'No earlier revisions.'}
                  {versions.map((v) => (
                    <button key={v} onClick={() => version(v)} className="block py-1 text-xs text-amber-300">
                      {new Date(Number(v.slice(0, 13))).toLocaleString()}
                    </button>
                  ))}
                </div>
              )}
              <h1 className="text-3xl font-semibold tracking-tight break-words">{note.title}</h1>
              <div onMouseUp={() => setSelectionText(window.getSelection()?.toString().trim() || '')} className="break-words">
                <Markdown content={note.body || '*This note is empty.*'} tasks={note.tasks} onToggle={(t) => void w.toggle(note, t)} />
              </div>

              <div className="flex flex-wrap items-center gap-2 border-t border-zinc-800 pt-4">
                {note.access === 'private' ? (
                  <span className="inline-flex items-center gap-2 text-xs text-zinc-400">
                    <Lock size={14} />
                    Private. Edit access to link a goal or share with chat.
                  </span>
                ) : (
                  <button className={primaryButton} onClick={() => follow(selectionText)}>
                    <Target size={15} />
                    {selectionText ? 'Goal from selection' : 'Create linked goal'}
                  </button>
                )}
                {note.access === 'general' && (
                  <button className={secondaryButton} onClick={() => w.discuss(note)}>
                    <MessageSquare size={14} />
                    Discuss in chat
                  </button>
                )}
                {goals.map((g) => (
                  <button className={secondaryButton} key={g.id} onClick={() => w.openGoal(g.id)}>
                    {g.title} · {g.status.replace('_', ' ')}
                  </button>
                ))}
              </div>
              {related.length > 0 && (
                <div className="flex flex-wrap items-center gap-2">
                  <SectionTitle>Links & backlinks</SectionTitle>
                  {related.map((n) => (
                    <button key={n.id} className={secondaryButton} onClick={() => open(n.id)}>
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
              <h2 className="text-xl font-semibold">{project || 'Your notebook'}</h2>
              <p className="my-3 text-sm leading-6 text-zinc-400">
                Choose a note or capture a new idea. Markdown checkboxes appear in Tasks and stay linked to the original note.
              </p>
              <button className={primaryButton} onClick={() => create()}>
                Write a note
              </button>
            </div>
          )}
        </div>
      </section>
    </div>
  );
}
