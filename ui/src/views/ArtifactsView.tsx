import { AppWindow, ArrowLeft, MessageSquare, Pin } from 'lucide-react';
import type { ArtifactMeta } from '../lib/api';
import { relativeTime } from '../lib/format';
import { ArtifactPane, paneIcon } from '../components/ArtifactPane';
import { secondaryButton } from '../components/Cards';

/** Every artifact, and the one that is open. */
export function ArtifactsView({
  artifacts,
  open,
  rev,
  onOpen,
  onDiscuss,
  onRefresh,
  onChanged,
}: {
  artifacts: ArtifactMeta[];
  open: string;
  rev: number;
  onOpen: (slug: string) => void;
  /** Opens a chat to change it. */
  onDiscuss: (artifact: ArtifactMeta) => void;
  onRefresh: (slug: string) => void;
  onChanged: (slug: string) => void;
}) {
  const active = artifacts.find((a) => a.slug === open);
  if (active)
    return (
      <div className="flex min-h-0 flex-1 flex-col">
        <ArtifactPane
          key={active.slug}
          artifact={active}
          rev={rev}
          onRefresh={() => onRefresh(active.slug)}
          onChanged={() => onChanged(active.slug)}
          before={
            <button type="button" aria-label="All artifacts" title="All artifacts" className={paneIcon} onClick={() => onOpen('')}>
              <ArrowLeft size={18} />
            </button>
          }
          after={
            <button type="button" className={secondaryButton + ' mr-1 shrink-0'} onClick={() => onDiscuss(active)}>
              <MessageSquare size={14} /> Change
            </button>
          }
        />
      </div>
    );
  return (
    <div className="min-h-0 flex-1 overflow-y-auto">
      <div className="mx-auto max-w-3xl px-4 py-5">
        <ul className="divide-y divide-line">
          {artifacts.map((a) => (
            <li key={a.slug}>
              <button
                type="button"
                onClick={() => onOpen(a.slug)}
                className="flex min-h-16 w-full items-center gap-3 rounded-lg px-2 py-3 text-left hover:bg-hover"
              >
                <span className="grid size-10 shrink-0 place-items-center rounded-xl bg-well text-dim">
                  <AppWindow size={18} />
                </span>
                <span className="min-w-0 flex-1">
                  <span className="flex items-center gap-1.5 text-sm font-medium text-ink">
                    <span className="truncate">{a.title}</span>
                    {a.pinned && <Pin size={12} role="img" aria-label="Pinned" className="shrink-0 text-faint" />}
                  </span>
                  <span className="block truncate text-xs text-dim">{a.description}</span>
                </span>
                <span className="hidden shrink-0 text-xs text-faint sm:block">{relativeTime(a.updated_at)}</span>
              </button>
            </li>
          ))}
        </ul>
        <p className="px-2 py-5 text-xs text-faint">
          Ask Breeze in Chat for a planner, a calculator, a chart or a small game. Each one is an ordinary HTML file on your computer.
        </p>
      </div>
    </div>
  );
}
