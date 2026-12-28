import { inChat } from '../lib/notes';
import { useState } from 'react';
import { AppWindow, ChevronDown, ChevronRight, ExternalLink } from 'lucide-react';
import type { ArtifactMeta, Note, Task } from '../lib/api';
import type { TurnSurfaces } from '../lib/chat';
import { dayLabel, noteTitle } from '../lib/format';
import { dayKey, useWorkspace } from '../lib/workspace';
import { useCalm } from '../lib/look';
import { plain } from '../lib/start';
import { briefingSections } from '../lib/today';
import { Briefing, useBriefing } from './Briefing';
import { cardClass } from './Cards';

function InlineChecklistCard({ note }: { note: Note }) {
  const w = useWorkspace();
  const [busyLine, setBusyLine] = useState<number | null>(null);
  if (!inChat(note) || !note.tasks.length) return null;
  const today = dayKey();
  const doneCount = note.tasks.filter((t) => t.done).length;
  const toggle = async (t: Task) => {
    if (busyLine !== null) return;
    setBusyLine(t.line);
    try {
      await w.toggle(note, t);
    } finally {
      setBusyLine(null);
    }
  };
  return (
    <section className={`${cardClass} space-y-2.5`} aria-label={`Checklist: ${note.title}`}>
      <div className="flex items-center justify-between gap-2">
        <div className="min-w-0">
          <h3 className="truncate text-sm font-semibold text-ink">{noteTitle(note)}</h3>
          <p className="text-xs text-faint">
            {doneCount} of {note.tasks.length} done{note.project ? ` · ${w.folderTitle(note.project)}` : ''}
          </p>
        </div>
        <button type="button" onClick={() => w.openNote(note.id)} className="shrink-0 text-xs link">
          Open note →
        </button>
      </div>
      <ul className="divide-y divide-line">
        {note.tasks.map((t) => {
          const overdue = !t.done && !!t.due && t.due < today;
          const dueToday = !t.done && t.due === today;
          return (
            <li key={`${note.revision}:${t.line}`} className="flex items-start gap-2.5 py-1.5">
              <input
                type="checkbox"
                checked={t.done}
                disabled={busyLine !== null}
                aria-label={`${t.done ? 'Reopen' : 'Complete'} ${t.text}`}
                onChange={() => void toggle(t)}
                className="mt-0.5"
              />
              <span className={'min-w-0 flex-1 text-sm break-words ' + (t.done ? 'text-faint line-through' : 'text-ink')}>
                {plain(t.text)}
              </span>
              {t.due && (
                <span
                  className={
                    'shrink-0 rounded-md px-1.5 py-0.5 text-xs ' +
                    (overdue
                      ? 'bg-danger/15 text-danger'
                      : dueToday
                        ? 'bg-primary/15 text-accent'
                        : 'bg-active text-dim')
                  }
                >
                  {overdue ? 'Overdue · ' + dayLabel(t.due) : dayLabel(t.due)}
                </span>
              )}
            </li>
          );
        })}
      </ul>
    </section>
  );
}

/** In the calm screens the answer says it. The card only adds what is left to do. */
function TodayIfAny({ onOpenToday }: { onOpenToday: () => void }) {
  const { report } = useBriefing();
  const { needs, agenda, news } = briefingSections(report?.items ?? []);
  return needs.length + agenda.length + news.length ? <InlineTodayCard onOpenToday={onOpenToday} /> : null;
}

function InlineTodayCard({ onOpenToday }: { onOpenToday: () => void }) {
  const [open, setOpen] = useState(true);
  return (
    <section className="space-y-3 rounded-2xl border border-line bg-surface p-4" aria-label="Today briefing">
      <div className="flex items-center justify-between gap-2">
        <button
          type="button"
          onClick={() => setOpen((v) => !v)}
          className="inline-flex items-center gap-1.5 text-sm font-semibold text-ink hover:text-ink"
        >
          {open ? <ChevronDown className="h-4 w-4 text-dim" /> : <ChevronRight className="h-4 w-4 text-dim" />}
          Today
        </button>
        <button type="button" onClick={onOpenToday} className="text-xs link">
          Open Today →
        </button>
      </div>
      {open && (
        <div className="space-y-3">
          <Briefing />
        </div>
      )}
    </section>
  );
}

function ArtifactCard({ artifact, open }: { artifact: ArtifactMeta; open: boolean }) {
  const w = useWorkspace();
  return (
    <button
      type="button"
      aria-label={`Open ${artifact.title}`}
      aria-expanded={open}
      onClick={() => w.openArtifact(artifact.slug)}
      className={
        'flex w-full items-center gap-3 rounded-2xl border bg-surface p-3 text-left hover:bg-hover sm:max-w-md ' +
        (open ? 'border-edge' : 'border-line')
      }
    >
      <span className="grid size-10 shrink-0 place-items-center rounded-xl bg-well text-dim">
        <AppWindow size={18} />
      </span>
      <span className="min-w-0 flex-1">
        <span className="block truncate text-sm font-medium text-ink">{artifact.title}</span>
        <span className="block truncate text-xs text-dim">{artifact.description || artifact.file || 'Artifact'}</span>
      </span>
      <span className="shrink-0 pr-1 text-xs text-dim">{open ? 'Showing' : <ChevronRight size={16} />}</span>
    </button>
  );
}

export function ChatSurfaces({
  surfaces,
  openArtifact,
  onOpenToday,
}: {
  surfaces: TurnSurfaces;
  /** The artifact now shown beside the chat. */
  openArtifact?: string;
  onOpenToday: () => void;
}) {
  const w = useWorkspace();
  const calm = useCalm();
  const notes = surfaces.notes
    .map((id) => w.notes.find((n) => n.id === id && inChat(n) && n.tasks.length > 0))
    .filter((n): n is Note => Boolean(n));
  const artifacts = surfaces.artifacts
    .map((slug) => w.state?.artifacts.find((a) => a.slug === slug))
    .filter((a): a is ArtifactMeta => Boolean(a));

  if (!surfaces.briefing && !notes.length && !artifacts.length) return null;
  return (
    <div className="space-y-3">
      {surfaces.briefing && (calm ? <TodayIfAny onOpenToday={onOpenToday} /> : <InlineTodayCard onOpenToday={onOpenToday} />)}
      {notes.map((n) => (
        <InlineChecklistCard key={n.id} note={n} />
      ))}
      {artifacts.map((a) => (
        <ArtifactCard key={a.slug} artifact={a} open={a.slug === openArtifact} />
      ))}
    </div>
  );
}
