import { fromCalendar, toCalendar } from '../lib/calendar';
import { useState } from 'react';
import { ArrowRight, ChevronLeft, ChevronRight, Plus } from 'lucide-react';
import { dayKey, useWorkspace } from '../lib/workspace';
import { cardClass, inputClass, primaryButton, secondaryButton, SectionTitle } from './Cards';

function Capture() {
  const w = useWorkspace();
  const [value, setValue] = useState('');
  const [due, setDue] = useState('');
  const [busy, setBusy] = useState(false);
  const capture = async () => {
    if (busy || !value.trim()) return;
    setBusy(true);
    const n = w.daily?.title === dayKey() ? w.daily : undefined;
    const entry = '- [ ] ' + value.trim() + (due ? ' @' + due : '');
    const result = await w.save({
      ...n,
      title: dayKey(),
      project: 'Daily',
      access: n?.access || 'private',
      body: (n?.body ? n.body.trimEnd() + '\n' : '') + entry + '\n',
    });
    if (result) {
      setValue('');
      setDue('');
      w.notify('Saved to your daily note');
    }
    setBusy(false);
  };
  return (
    <form
      className="space-y-3"
      onSubmit={(e) => {
        e.preventDefault();
        void capture();
      }}
    >
      <div className="flex flex-wrap items-center gap-2">
        <input
          disabled={busy}
          className={inputClass + ' min-w-36 flex-1'}
          placeholder="Add a task…"
          value={value}
          onChange={(e) => setValue(e.target.value)}
        />
        <input
          type="date"
          disabled={busy}
          aria-label="Due date"
          className={inputClass + ' max-w-36'}
          value={due}
          onChange={(e) => setDue(e.target.value)}
        />
        <button disabled={!value.trim() || busy} className={primaryButton}>
          <Plus size={15} />
          Add
        </button>
      </div>
      <div className="flex items-center justify-between text-xs text-zinc-400">
        <span>Daily note · {w.daily?.access || 'private'}</span>
        {w.daily && (
          <button type="button" className="inline-flex items-center gap-1 text-amber-300" onClick={() => w.openNote(w.daily!.id)}>
            Open note <ArrowRight size={13} />
          </button>
        )}
      </div>
    </form>
  );
}

function CalendarFiles({ week }: { week: { due: string; text: string }[] }) {
  const w = useWorkspace();
  const [preview, setPreview] = useState<{ title: string; body: string; skipped: number } | null>(null);
  const [saving, setSaving] = useState(false);
  const rows = w.notes.flatMap((n) => n.tasks);
  const load = async (f: File) => {
    if (f.size > 1024 * 1024) return w.notify('Choose a calendar under 1 MiB');
    try {
      const parsed = fromCalendar(await f.text());
      let skipped = parsed.skipped;
      const seen = new Set(rows.map((t) => t.due + ' ' + t.text));
      const lines: string[] = [];
      for (const { due, text } of parsed.deadlines) {
        const key = due + ' ' + text;
        if (seen.has(key)) {
          skipped++;
          continue;
        }
        seen.add(key);
        lines.push('- [ ] @' + due + ' ' + text);
      }
      if (!lines.length) {
        setPreview(null);
        return w.notify('No new one-off events found. Skipped ' + skipped + '.');
      }
      setPreview({ title: f.name.replace(/\.ics$/i, '') || 'Calendar', body: lines.join('\n'), skipped });
    } catch {
      w.notify('Could not read this calendar file');
    }
  };
  return (
    <details className="space-y-3 text-xs text-zinc-400">
      <summary className="cursor-pointer text-amber-300">Calendar files · import or export</summary>
      <p>
        Import one-off events as private tasks on their start dates, as written in the file. Times and recurrence are omitted. Export
        includes visible dated tasks as all-day events. These files are snapshots.
      </p>
      <div className="flex flex-wrap gap-2">
        <label className={secondaryButton + ' cursor-pointer'}>
          Import .ics
          <input
            type="file"
            className="hidden"
            accept=".ics,text/calendar"
            onChange={(e) => {
              const f = e.target.files?.[0];
              e.target.value = '';
              if (f) void load(f);
            }}
          />
        </label>
        <button
          className={secondaryButton}
          onClick={() => {
            const tasks = week;
            if (!tasks.length) return w.notify('No dated tasks in this week');
            if (!window.confirm('Export ' + tasks.length + ' visible tasks, including any private titles, to a calendar file?')) return;
            const a = document.createElement('a');
            a.download = 'breeze-week.ics';
            a.href = URL.createObjectURL(new Blob([toCalendar(tasks)], { type: 'text/calendar' }));
            a.click();
            setTimeout(() => URL.revokeObjectURL(a.href), 10000);
          }}
        >
          Export visible week
        </button>
      </div>
      {preview && (
        <div className="space-y-2">
          <p>Review the entire file before saving. Skipped {preview.skipped} duplicate, cancelled or unsupported events.</p>
          <textarea
            disabled={saving}
            value={preview.body}
            onChange={(e) => setPreview({ ...preview, body: e.target.value })}
            className={inputClass + ' min-h-40'}
          />
          <div className="flex gap-2">
            <button className={secondaryButton} disabled={saving} onClick={() => setPreview(null)}>
              Cancel
            </button>
            <button
              className={primaryButton}
              disabled={saving || !preview.body.trim()}
              onClick={async () => {
                setSaving(true);
                const n = await w.save({ title: preview.title, body: preview.body, access: 'private', project: 'Calendar' });
                setSaving(false);
                if (n) {
                  setPreview(null);
                  w.notify('Saved to a private Calendar note');
                }
              }}
            >
              Save private note
            </button>
          </div>
        </div>
      )}
    </details>
  );
}

export function Agenda() {
  const [week, setWeek] = useState(false);
  const w = useWorkspace();
  const [offset, setOffset] = useState(0);
  const [project, setProject] = useState('');
  const [showDone, setShowDone] = useState(false);
  const notes = w.notes.filter((n) => !project || n.project === project);
  const dates = Array.from({ length: 7 }, (_, i) => {
    const day = new Date();
    day.setHours(12, 0, 0, 0);
    day.setDate(day.getDate() - ((day.getDay() + 6) % 7) + offset * 7 + i);
    return day;
  });
  const projects = [...new Set(w.notes.map((n) => n.project).filter(Boolean))].sort();
  const tasks = notes.flatMap((n) => n.tasks.filter((t) => showDone || !t.done).map((t) => ({ n, t })));
  const groups = week
    ? dates.map((day) => ({
        key: dayKey(day),
        name: day.toLocaleDateString(undefined, { weekday: 'short', month: 'short', day: 'numeric' }),
      }))
    : [
        { key: 'late', name: 'Overdue' },
        { key: dayKey(), name: 'Today' },
        { key: 'later', name: 'Upcoming' },
        { key: '', name: 'Unscheduled' },
      ];
  return (
    <div className="flex-1 overflow-y-auto p-5">
      <div className="mx-auto max-w-5xl space-y-5">
        <div className="flex flex-wrap items-center gap-3">
          <h1 className="mr-auto text-xl font-semibold">Tasks</h1>
          <button className={secondaryButton} onClick={() => setWeek(!week)}>
            {week ? 'List view' : 'Week view'}
          </button>
          <select value={project} className={inputClass + ' max-w-40'} onChange={(e) => setProject(e.target.value)} aria-label="Project">
            <option value="">All projects</option>
            {projects.map((p) => (
              <option key={p}>{p}</option>
            ))}
          </select>
          <label className="flex items-center gap-2 text-xs text-zinc-400">
            <input type="checkbox" checked={showDone} onChange={(e) => setShowDone(e.target.checked)} />
            Completed
          </label>
          {week && (
            <div className="flex gap-1">
              <button className={secondaryButton} aria-label="Previous week" onClick={() => setOffset(offset - 1)}>
                <ChevronLeft size={15} />
              </button>
              <button className={secondaryButton} onClick={() => setOffset(0)}>
                This week
              </button>
              <button className={secondaryButton} aria-label="Next week" onClick={() => setOffset(offset + 1)}>
                <ChevronRight size={15} />
              </button>
            </div>
          )}
        </div>
        {week && (
          <CalendarFiles
            week={tasks.filter(({ t }) => dates.some((d) => dayKey(d) === t.due)).map(({ t }) => ({ due: t.due!, text: t.text }))}
          />
        )}
        <Capture />
        <div className="grid gap-3 lg:grid-cols-2">
          {groups.map(({ key, name }) => {
            const filtered = tasks.filter(({ t }) => {
              if (key === 'late') return t.due && t.due < dayKey();
              if (key === 'later') return t.due && t.due > dayKey();
              return (t.due || '') === key;
            });
            return (
              <section key={key} className={cardClass}>
                <SectionTitle tone={key === dayKey() ? 'amber' : 'muted'}>{name}</SectionTitle>
                {!filtered.length && <p className="mt-3 text-sm text-zinc-500">No tasks</p>}
                {filtered.map(({ t, n }) => (
                  <div className="mt-3 flex items-center gap-2" key={n.id + t.line}>
                    <input
                      type="checkbox"
                      checked={t.done}
                      aria-label={t.text}
                      className="size-4 accent-amber-500"
                      onChange={() => void w.toggle(n, t)}
                    />
                    <button
                      className={
                        'min-w-0 flex-1 text-left text-sm break-words hover:text-amber-300 ' + (t.done ? 'line-through text-zinc-500' : '')
                      }
                      onClick={() => w.openNote(n.id)}
                    >
                      {t.text}
                      <span className="block text-xs text-zinc-500">
                        {n.title}
                        {!week && t.due ? ' · ' + t.due : ''}
                      </span>
                    </button>
                  </div>
                ))}
              </section>
            );
          })}
        </div>
      </div>
    </div>
  );
}
