import { inChat } from '../lib/notes';
import { useState } from 'react';
import { ChevronDown, ChevronRight, ExternalLink } from 'lucide-react';
import type { ArtifactMeta, Note, Task } from '../lib/api';
import type { TurnSurfaces } from '../lib/chat';
import { dayLabel, noteTitle } from '../lib/format';
import { dayKey, useWorkspace } from '../lib/workspace';
import { ArtifactFrame } from './ArtifactFrame';
import { Briefing } from './Briefing';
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
            {doneCount} of {note.tasks.length} done{note.project ? ` · ${note.project}` : ''}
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
                {t.text}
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

function InlineDashboardCard({ artifact, rev }: { artifact: ArtifactMeta; rev: number }) {
  const w = useWorkspace();
  const [expanded, setExpanded] = useState(true);
  return (
    <section className="overflow-hidden rounded-2xl border border-line bg-surface" aria-label={`Dashboard: ${artifact.title}`}>
      <div className="flex items-center justify-between gap-2 border-b border-line px-4 py-2.5">
        <button
          type="button"
          onClick={() => setExpanded((v) => !v)}
          className="inline-flex min-w-0 items-center gap-1.5 text-sm font-semibold text-ink hover:text-ink"
        >
          {expanded ? <ChevronDown className="h-4 w-4 shrink-0 text-dim" /> : <ChevronRight className="h-4 w-4 shrink-0 text-dim" />}
          <span className="truncate">{artifact.title}</span>
        </button>
        <button
          type="button"
          onClick={() => w.openArtifact(artifact.slug)}
          className="inline-flex shrink-0 items-center gap-1 text-xs link"
        >
          Open full screen
          <ExternalLink className="h-3 w-3" />
        </button>
      </div>
      {expanded && (
        <div className="flex h-[380px] flex-col">
          <ArtifactFrame client={w.client} slug={artifact.slug} title={artifact.title} rev={rev} />
        </div>
      )}
    </section>
  );
}

export function ChatSurfaces({
  surfaces,
  artifactRev,
  onOpenToday,
}: {
  surfaces: TurnSurfaces;
  artifactRev: number;
  onOpenToday: () => void;
}) {
  const w = useWorkspace();
  const notes = surfaces.notes
    .map((id) => w.notes.find((n) => n.id === id && inChat(n) && n.tasks.length > 0))
    .filter((n): n is Note => Boolean(n));
  const dashboards = surfaces.dashboards
    .map((slug) => w.state?.artifacts.find((a) => a.slug === slug))
    .filter((a): a is ArtifactMeta => Boolean(a));

  if (!surfaces.briefing && !notes.length && !dashboards.length) return null;
  return (
    <div className="space-y-3">
      {surfaces.briefing && <InlineTodayCard onOpenToday={onOpenToday} />}
      {notes.map((n) => (
        <InlineChecklistCard key={n.id} note={n} />
      ))}
      {dashboards.map((a) => (
        <InlineDashboardCard key={a.slug} artifact={a} rev={artifactRev} />
      ))}
    </div>
  );
}
