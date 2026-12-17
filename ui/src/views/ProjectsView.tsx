import { useEffect, useState } from 'react';
import { useWorkspace } from '../lib/workspace';
import type { Project } from '../lib/api';
import { errorMessage } from '../lib/format';
import { cardClass, inputClass, primaryButton, secondaryButton, SectionTitle } from '../components/Cards';
import { TaskList } from './NotesView';

type Draft = { project: string; title: string; body: string; fromChat: boolean; task: string; due: string };
export function ProjectsView({
  active,
  decision,
  clear,
}: {
  active: boolean;
  decision: { text: string; project?: string } | null;
  clear: () => void;
}) {
  const w = useWorkspace();
  const [all, setAll] = useState<Project[]>([]);
  const [renaming, setRenaming] = useState<{ project?: Project; value: string }>();
  const [current, setCurrent] = useState('');
  const [draft, setDraft] = useState<Draft>();
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  const [tick, setTick] = useState(0);
  const project = all.find((p) => p.id === current) ?? all[0];
  const notes = w.notes.filter((n) => n.project === project?.name);
  const goals = (w.state?.goals || []).filter((g) => project && g.project === project.name);
  const apps = w.state?.artifacts || [];
  const names = JSON.stringify([w.notes.map((n) => n.project), w.state?.goals.map((g) => g.project)]);
  useEffect(() => {
    if (!active) return;
    let live = true;
    w.client
      .projects()
      .then((ps) => {
        if (live) {
          setAll(ps);
          setProblem('');
        }
      })
      .catch((e) => {
        if (live) setProblem(errorMessage(e, 'Cannot open projects'));
      });
    return () => {
      live = false;
    };
  }, [w.client, active, names, tick]);
  const save = async (p: Partial<Project>) => {
    if (busy) return;
    setBusy(true);
    try {
      const created = await w.client.saveProject(p);
      setCurrent(created.id);
      setRenaming(undefined);
    } catch (e) {
      w.notify(errorMessage(e, 'Project could not be saved'));
    } finally {
      setBusy(false);
      setTick((t) => t + 1);
    }
  };
  const start = (text = '', name = project?.name || '') => {
    setDraft({
      project: name,
      title: '',
      task: '',
      due: '',
      fromChat: !!text,
      body:
        '## Decision\n\n\n## Why and what I ruled out\n\n\n## Strongest counterargument\n\n\n## Assumptions and constraints\n\n\n## Open questions\n\n' +
        (text ? '\n## From our conversation\n\n' + text : ''),
    });
  };
  useEffect(() => {
    if (!active || !decision || draft) return;
    start(decision.text, decision.project || '');
    clear();
  }, [decision, active, draft]);
  const capture = async (access: 'private' | 'general' | 'selected') => {
    if (!draft || busy) return;
    setBusy(true);
    const body =
      draft.body.trimEnd() + (draft.task.trim() ? '\n\n- [ ] ' + draft.task.trim() + (draft.due ? ' @' + draft.due : '') : '') + '\n';
    const n = await w.save({
      title: draft.title,
      project: draft.project,
      body,
      origin: draft.fromChat ? 'assistant' : '',
      access,
    });
    setBusy(false);
    if (!n) return;
    setDraft(undefined);
    setCurrent(all.find((p) => p.name === n.project)?.id || '');
    if (access === 'selected')
      w.newGoal({
        title: n.title,
        project: n.project,
        note_id: n.id,
        objective: 'Review the decision and propose one concrete next step. Explain what could change the recommendation.',
        tools: [],
      });
    else w.openNote(n.id);
  };
  return (
    <main className="flex-1 overflow-auto p-5">
      <div className="mx-auto max-w-4xl space-y-5 text-sm">
        <div className="flex flex-wrap items-center gap-2">
          <h1 className="mr-auto text-2xl font-semibold">Projects</h1>
          <button className={secondaryButton} disabled={busy || !!draft} onClick={() => setRenaming({ value: '' })}>
            ＋ Project
          </button>
          <button className={primaryButton} disabled={!!draft || !!renaming} onClick={() => start()}>
            New decision
          </button>
        </div>
        {renaming && (
          <form
            className={cardClass + ' space-y-3'}
            onSubmit={(e) => {
              e.preventDefault();
              const name = renaming.value.trim();
              if (!renaming.project && all.some((p) => p.name === name)) {
                w.notify('A project with this key already exists');
                return;
              }
              void save(renaming.project ? { ...renaming.project, title: name } : { name, title: name });
            }}
          >
            <label className="block text-xs text-zinc-400">
              {renaming.project ? 'New title · project key stays ' + renaming.project.name : 'Project name · notes and goals use this key'}
              <input
                autoFocus
                className={inputClass}
                required
                value={renaming.value}
                onChange={(e) => setRenaming({ ...renaming, value: e.target.value })}
              />
            </label>
            <div className="flex gap-2">
              <button className={primaryButton} disabled={busy || !renaming.value.trim()}>
                Save project
              </button>
              <button type="button" className={secondaryButton} disabled={busy} onClick={() => setRenaming(undefined)}>
                Cancel
              </button>
            </div>
          </form>
        )}
        {problem && (
          <p role="alert" className="text-rose-300">
            {problem}
          </p>
        )}
        {decision && draft && (
          <p className="text-xs text-amber-200">Another conversation is waiting. Finish or cancel this draft to open it.</p>
        )}
        {draft ? (
          <section className={cardClass + ' space-y-3'}>
            <SectionTitle>Decision note</SectionTitle>
            <div className="grid gap-3 sm:grid-cols-2">
              <input
                className={inputClass}
                placeholder="Decision title"
                value={draft.title}
                onChange={(e) => setDraft({ ...draft, title: e.target.value })}
              />
              <input
                className={inputClass}
                list="project-keys"
                placeholder="Project name"
                value={draft.project}
                onChange={(e) => setDraft({ ...draft, project: e.target.value })}
              />
              <datalist id="project-keys">
                {all.map((p) => (
                  <option key={p.id} value={p.name}>
                    {p.title}
                  </option>
                ))}
              </datalist>
            </div>
            <textarea
              aria-label="Decision Markdown"
              rows={16}
              className={inputClass + ' font-mono'}
              value={draft.body}
              onChange={(e) => setDraft({ ...draft, body: e.target.value })}
            />
            <div className="flex flex-wrap gap-2">
              <input
                className={inputClass + ' min-w-36 flex-1'}
                placeholder="Next task (optional)"
                value={draft.task}
                onChange={(e) => setDraft({ ...draft, task: e.target.value })}
              />
              <input
                className={inputClass + ' max-w-44'}
                type="date"
                aria-label="Next task due"
                value={draft.due}
                onChange={(e) => setDraft({ ...draft, due: e.target.value })}
              />
            </div>
            <p className="text-xs text-zinc-400">
              Private notes stay out of Chat. Save for Chat to revisit this decision later, or share it only with linked goals.
            </p>
            <div className="flex flex-wrap gap-2">
              <button
                className={primaryButton}
                disabled={busy || !draft.title.trim() || !draft.project.trim()}
                onClick={() => void capture('private')}
              >
                Save private note
              </button>
              <button
                className={secondaryButton}
                disabled={busy || !draft.title.trim() || !draft.project.trim()}
                onClick={() => void capture('general')}
              >
                Save for Chat
              </button>
              <button
                className={secondaryButton}
                disabled={busy || !draft.title.trim() || !draft.project.trim()}
                onClick={() => void capture('selected')}
              >
                Save for linked goals &amp; draft goal
              </button>
              <button className={secondaryButton} disabled={busy} onClick={() => setDraft(undefined)}>
                Cancel
              </button>
            </div>
          </section>
        ) : project ? (
          <div className="space-y-4" key={project.id}>
            <div className="flex flex-wrap items-center gap-2">
              <select
                aria-label="Project"
                className={inputClass + ' min-w-40 flex-1'}
                value={project.id}
                onChange={(e) => setCurrent(e.target.value)}
              >
                {all.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.title}
                    {p.title !== p.name ? ' · ' + p.name : ''}
                  </option>
                ))}
              </select>
              <button className={secondaryButton} disabled={busy} onClick={() => setRenaming({ project, value: project.title })}>
                Rename
              </button>
            </div>
            <section className={cardClass + ' space-y-2'}>
              <SectionTitle>Notes &amp; conversations</SectionTitle>
              {!notes.length && <p className="text-zinc-400">Start with a decision or set a note’s project to {project.name}.</p>}
              {notes.map((n) => (
                <div key={n.id} className="flex flex-wrap items-center gap-2 border-t border-white/5 py-2">
                  <button className="min-w-40 flex-1 text-left" onClick={() => w.openNote(n.id)}>
                    <strong>{n.title}</strong> · <small className="text-zinc-400">{n.access}</small>
                    <p className="line-clamp-2 text-xs whitespace-pre-line text-zinc-400">{n.body.replace(/^## Decision\s*/, '')}</p>
                  </button>
                  {n.access === 'general' && (
                    <button className={secondaryButton} onClick={() => w.discuss(n)}>
                      Conversation
                    </button>
                  )}
                </div>
              ))}
            </section>
            {notes.some((n) => n.tasks.some((t) => !t.done)) && (
              <section className={cardClass}>
                <SectionTitle>Open tasks</SectionTitle>
                <TaskList notes={notes} />
              </section>
            )}
            {!!goals.length && (
              <section className={cardClass + ' space-y-3'}>
                <SectionTitle>Goals &amp; evidence</SectionTitle>
                {goals.map((g) => (
                  <div key={g.id} className="space-y-1 border-t border-white/5 pt-2">
                    <button onClick={() => w.openGoal(g.id)} className="text-left">
                      <strong>{g.title}</strong> · {g.status.replaceAll('_', ' ')}
                      <p className="text-xs text-zinc-400">{g.last_run?.error || g.last_run?.summary || g.objective}</p>
                    </button>
                    {g.last_run?.evidence?.map(
                      (ev, i) =>
                        /^https?:\/\//.test(ev.url) && (
                          <a key={i} href={ev.url} target="_blank" rel="noreferrer" className="block truncate text-xs text-amber-300">
                            {ev.url}
                          </a>
                        ),
                    )}
                  </div>
                ))}
              </section>
            )}
            {!!apps.length && (
              <section className={cardClass + ' space-y-3'}>
                <SectionTitle>Dashboards</SectionTitle>
                <div className="flex flex-wrap gap-2">
                  {apps
                    .filter((a) => project.apps?.includes(a.slug) || goals.some((g) => g.app === a.slug))
                    .map((a) => (
                      <button className={secondaryButton} key={a.slug} onClick={() => w.openArtifact(a.slug)}>
                        {a.title}
                      </button>
                    ))}
                </div>
                <details>
                  <summary className="cursor-pointer text-xs text-zinc-400">Manage shortcuts · permissions stay unchanged</summary>
                  {apps.map((a) => (
                    <label className="mt-2 flex gap-2" key={a.slug}>
                      <input
                        type="checkbox"
                        checked={!!project.apps?.includes(a.slug)}
                        disabled={busy}
                        onChange={(e) =>
                          void save({
                            ...project,
                            apps: e.target.checked ? [...(project.apps || []), a.slug] : project.apps?.filter((id) => id !== a.slug),
                          })
                        }
                      />
                      {a.title}
                    </label>
                  ))}
                </details>
              </section>
            )}
          </div>
        ) : (
          <p className="text-zinc-400">
            Capture a decision, its trade-offs and the first step. Existing notes and goals with the same project name appear together.
          </p>
        )}
      </div>
    </main>
  );
}
