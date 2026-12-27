import type { ArtifactMeta, ChatThread, Lasting } from '../lib/api';
import { type ReactNode, useState } from 'react';
import { ArrowRight, Check, X } from 'lucide-react';
import { ArtifactFrame } from '../components/ArtifactFrame';
import { useBriefing } from '../components/Briefing';
import { dayLabel, errorMessage } from '../lib/format';
import { chatTitle, ownChats } from '../lib/notes';
import { startingPoints, waiting, type Start as Point } from '../lib/start';
import { briefingSections, greeting, preview } from '../lib/today';
import { useWorkspace } from '../lib/workspace';
import { StatusDot, type Status } from './Icons';

const MOST = 5;

/** Living Front Door: greeting, universal composer front-and-center, and an adaptive Pulse underneath. */
export function Start({
  folder,
  session,
  revs,
  hasDraft,
  unconfigured,
  resume,
  begin,
  today,
  onResolve,
  approvalBusy,
  composer,
}: {
  folder: string;
  session: string;
  revs: Record<string, number>;
  hasDraft: (id: string) => boolean;
  unconfigured: boolean;
  resume?: { title: string; open: () => void };
  begin: (point: Point) => void;
  today: () => void;
  onResolve?: (id: string, approved: boolean, edit?: string, lasting?: Lasting) => void;
  approvalBusy?: boolean;
  /** The universal composer rendered right beneath the greeting. */
  composer: ReactNode;
}) {
  const w = useWorkspace();
  const { report, problem, reload } = useBriefing();
  const [busy, setBusy] = useState('');
  const threads = w.state?.threads ?? [];
  const groups = briefingSections(report?.items ?? []);
  const asked = (w.state?.approvals ?? []).filter((a) => a.status === 'pending');
  const titleOf = (id?: string) => chatTitle(threads.find((t) => t.id === id));

  type Row = {
    key: string;
    is: Status;
    title: string;
    detail?: string;
    open: () => void;
    quickAllow?: { id: string; yesLabel: string };
    dismiss?: () => void;
  };
  const taken = new Set(asked.map((a) => a.session_id));
  const needs: Row[] = [
    ...(unconfigured
      ? [
          {
            key: 'model',
            is: 'need' as const,
            title: 'Choose a model to start chatting',
            detail: 'Use Claude Code, Codex, Antigravity, ChatGPT, OpenRouter, or a local model',
            open: w.settings,
          },
        ]
      : []),
    ...asked.map((a) => {
      const chat = a.session_id ? titleOf(a.session_id) : '';
      const firstLine = a.detail?.split('\n')[0]?.trim() || '';
      const quick = (a.tool === 'work_in' || a.tool === 'follow_up') && !!onResolve;
      return {
        key: a.id,
        is: 'need' as const,
        title: a.title,
        detail: [chat, quick && firstLine && firstLine !== chat ? firstLine : ''].filter(Boolean).join(' · ') || undefined,
        open: () => (a.session_id ? w.openChat(a.session_id) : today()),
        quickAllow: quick ? { id: a.id, yesLabel: a.tool === 'follow_up' ? 'Keep going' : 'Allow' } : undefined,
      };
    }),
    ...groups.needs
      .filter((it) => !it.chat || !taken.has(it.chat))
      .map((it) => ({
        key: it.id,
        is: 'need' as const,
        title: it.title,
        detail: it.kind === 'copy' ? 'Separate copy ready to review' + (it.detail ? ' · ' + preview(it.detail) : '') : it.detail && preview(it.detail),
        open: () => (it.chat ? w.openChat(it.chat) : today()),
        dismiss:
          it.kind === 'copy' && it.chat
            ? () => {
                if (!window.confirm(`Discard the separate copy for “${it.title}”?`)) return;
                void w.client.endCopy(it.chat!, 'discard').then(
                  () => {
                    w.notify('Copy discarded');
                    w.refresh();
                    reload();
                  },
                  (e) => w.notify(errorMessage(e, 'Could not discard copy')),
                );
              }
            : undefined,
      })),
  ];
  const hiddenChats = new Set(groups.hidden.map((it) => it.chat).filter(Boolean));
  const known = new Set([...taken, ...groups.needs.map((it) => it.chat), ...hiddenChats]);
  const unread = new Map(
    ownChats(threads, session)
      .filter((t) => t.unread && !known.has(t.id))
      .map((t) => [t.id, t]),
  );
  const fresh: Row[] = [...unread.values()].map((t: ChatThread) => {
    const newsItem = groups.news.find((it) => it.chat === t.id);
    return {
      key: t.id,
      is: 'new' as const,
      title: chatTitle(t),
      detail: preview(newsItem?.detail || t.preview || ''),
      open: () => w.openChat(t.id),
      dismiss: () => {
        const req = newsItem ? w.client.reviewItem(newsItem.id, 'review') : w.client.follow(t.id, 'read');
        void req.then(
          () => {
            w.refresh();
            reload();
          },
          (e) => w.notify(errorMessage(e, 'Could not dismiss')),
        );
      },
    };
  });
  const day = report?.day ?? '';
  const due = groups.agenda.filter((it) => it.due && it.due <= day && it.note);
  const others: Row[] = [
    ...(resume
      ? [
          {
            key: 'resume',
            is: 'new' as const,
            title: `Continue “${resume.title}”`,
            detail: 'Open on your computer',
            open: resume.open,
          },
        ]
      : []),
    ...threads
      .filter((t) => t.id !== session && hasDraft(t.id))
      .slice(0, 2)
      .map((t) => ({
        key: 'draft-' + t.id,
        is: 'new' as const,
        title: `Finish draft in “${chatTitle(t)}”`,
        open: () => w.openChat(t.id),
      })),
  ];
  const rows = [...needs, ...fresh, ...others];
  const room = Math.max(0, MOST - needs.length - fresh.length);
  const hidden = Math.max(0, needs.length + fresh.length - MOST) + Math.max(0, due.length - room);
  const quiet = !needs.length && !fresh.length && !due.length;
  const points = startingPoints({
    threads: ownChats(threads, session),
    notes: w.notes,
    folders: w.folders,
    artifacts: w.state?.artifacts ?? [],
    about: w.state?.about_me,
    folder,
  });
  const pinned = (w.state?.artifacts ?? []).filter((a) => a.pinned && (!folder || (a.folder || '') === folder)).slice(0, 4);
  const complete = async (it: (typeof due)[number]) => {
    setBusy(it.id);
    try {
      await w.client.toggleTask({ id: it.note!, revision: it.revision! }, it.line, true);
      await w.reload();
    } catch (err) {
      w.notify(errorMessage(err, 'Could not check this off'));
    } finally {
      setBusy('');
      reload();
    }
  };

  const heading = folder ? w.folderTitle(folder) : greeting(new Date());
  const summary =
    folder && quiet ? `What’s next in ${w.folderTitle(folder)}?` : waiting({ needs: needs.length, due: due.length, fresh: fresh.length });
  const hasPulse = rows.length > 0 || due.length > 0;

  return (
    <div className="mx-auto flex min-h-full w-full max-w-2xl flex-col justify-center gap-6 px-4 py-8 sm:px-6 sm:py-12">
      <div className="space-y-1.5">
        <h1 className="studio-title">{heading}</h1>
        {(report || problem) && <p className="text-sm text-dim">{summary}</p>}
      </div>

      <div>{composer}</div>

      {(report || problem) && hasPulse && (
        <section aria-label="Attention and tasks" className="overflow-hidden rounded-2xl border border-line bg-surface">
          <div className="divide-y divide-line">
            {rows.slice(0, MOST + others.length).map((r) =>
              r.quickAllow && onResolve ? (
                <div key={r.key} className="flex items-center gap-3 px-4 py-3">
                  <button type="button" className="flex min-w-0 flex-1 items-start gap-2.5 text-left" onClick={r.open}>
                    <span className="mt-1.5 shrink-0">
                      <StatusDot is={r.is} />
                    </span>
                    <span className="min-w-0 flex-1">
                      <span className="block truncate text-sm font-medium text-strong">{r.title}</span>
                      {r.detail && <span className="mt-0.5 block truncate text-xs text-dim">{r.detail}</span>}
                    </span>
                  </button>
                  <div className="flex shrink-0 items-center gap-1.5">
                    <button
                      type="button"
                      disabled={approvalBusy}
                      title="Approve without opening"
                      className="inline-flex h-8 items-center gap-1 rounded-lg bg-primary px-2.5 text-xs font-semibold text-on-primary transition hover:bg-primary-hover disabled:opacity-45"
                      onClick={() => onResolve(r.quickAllow!.id, true)}
                    >
                      <Check size={13} />
                      {r.quickAllow.yesLabel}
                    </button>
                    <button
                      type="button"
                      disabled={approvalBusy}
                      aria-label="Decline"
                      title="Decline"
                      className="grid size-8 place-items-center rounded-lg border border-edge bg-control text-dim transition hover:bg-hover hover:text-ink disabled:opacity-45"
                      onClick={() => onResolve(r.quickAllow!.id, false)}
                    >
                      <X size={13} />
                    </button>
                  </div>
                </div>
              ) : (
                <div key={r.key} className="flex items-center gap-2 pr-2 transition-colors hover:bg-hover">
                  <button
                    type="button"
                    className="flex min-w-0 flex-1 items-start gap-2.5 py-3 pl-4 text-left"
                    onClick={r.open}
                  >
                    <span className="mt-1.5 shrink-0">
                      <StatusDot is={r.is} />
                    </span>
                    <span className="min-w-0 flex-1">
                      <span className="block truncate text-sm font-medium text-ink">{r.title}</span>
                      {r.detail && <span className="mt-0.5 line-clamp-1 text-xs text-dim">{r.detail}</span>}
                    </span>
                  </button>
                  {r.dismiss && (
                    <button
                      type="button"
                      aria-label={'Dismiss ' + r.title}
                      title="Dismiss"
                      className="grid size-7 shrink-0 place-items-center rounded-lg text-faint hover:bg-active hover:text-ink"
                      onClick={r.dismiss}
                    >
                      <X size={14} />
                    </button>
                  )}
                </div>
              ),
            )}
            {due.slice(0, room).map((it) => (
              <div key={it.id} className="flex items-start gap-3 px-4 py-2.5 hover:bg-hover/50">
                <input
                  type="checkbox"
                  className="mt-0.5"
                  disabled={busy === it.id}
                  checked={busy === it.id}
                  aria-label={'Complete ' + it.title}
                  onChange={() => void complete(it)}
                />
                <button type="button" className="min-w-0 flex-1 text-left" onClick={() => w.openNote(it.note!)}>
                  <span className="block truncate text-sm text-ink">{it.title}</span>
                  <span className={'block text-xs ' + (it.due! < day ? 'text-accent' : 'text-faint')}>
                    {it.due! < day ? 'Overdue · ' + dayLabel(it.due!) : 'Due today'}
                  </span>
                </button>
              </div>
            ))}
          </div>
          {hidden > 0 && (
            <button
              type="button"
              className="flex w-full items-center justify-between border-t border-line bg-well/40 px-4 py-2 text-xs font-medium text-dim hover:bg-hover hover:text-ink"
              onClick={today}
            >
              <span>See {hidden} more in Today</span>
              <ArrowRight size={13} />
            </button>
          )}
        </section>
      )}

      {(report || problem) && quiet && points.length > 0 && (
        <section aria-label="Quick starts" className="grid gap-2 sm:grid-cols-3">
          {points.map((p) => (
            <button
              type="button"
              key={p.title}
              className="flex flex-col rounded-xl border border-line bg-surface px-3.5 py-2.5 text-left transition hover:border-edge hover:bg-hover"
              onClick={() => begin(p)}
            >
              <span className="line-clamp-2 text-xs font-medium text-ink">{p.title}</span>
              <span className="mt-1 line-clamp-1 text-[11px] text-faint">{p.why}</span>
            </button>
          ))}
        </section>
      )}

      {pinned.length > 0 && (
        <section aria-label="Pinned pages" className="space-y-2">
          <div className="text-[11px] font-semibold tracking-wider text-faint uppercase">Pinned</div>
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-3">
            {pinned.map((a) => (
              <Pin key={a.slug} page={a} rev={revs[a.slug] ?? 0} />
            ))}
          </div>
        </section>
      )}
    </div>
  );
}

function Pin({ page, rev }: { page: ArtifactMeta; rev: number }) {
  const w = useWorkspace();
  return (
    <button
      type="button"
      className="group flex flex-col overflow-hidden rounded-xl border border-line bg-surface p-2 text-left transition hover:border-edge"
      onClick={() => w.openArtifact(page.slug)}
    >
      <span className="pin-page" inert aria-hidden="true">
        <span>
          <ArtifactFrame client={w.client} artifact={page} rev={rev} still />
        </span>
      </span>
      <span className="mt-1.5 truncate px-0.5 text-xs font-medium text-ink group-hover:text-strong">{page.title}</span>
    </button>
  );
}
