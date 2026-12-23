import { ChevronLeft, ChevronRight } from 'lucide-react';
import type { MessageVersions } from '../lib/api';
import { useWorkspace } from '../lib/workspace';

/** Moves between the versions of an edited message or a retried reply. */
export function VersionSwitch({ versions, what, busy }: { versions?: MessageVersions; what: 'message' | 'answer'; busy: boolean }) {
  const w = useWorkspace();
  if (!versions || versions.ids.length < 2) return null;
  const { ids, current } = versions;
  const step = (by: number, label: string, Icon: typeof ChevronLeft) => (
    <button
      type="button"
      aria-label={label}
      className="grid size-8 place-items-center rounded-lg hover:text-amber-300 disabled:opacity-30"
      disabled={busy || !ids[current + by]}
      onClick={() => w.showVersion(ids[current + by])}
    >
      <Icon size={15} />
    </button>
  );
  return (
    <span role="group" aria-label={`Versions of this ${what}`} className="inline-flex items-center text-zinc-400">
      {step(-1, `Previous version of this ${what}`, ChevronLeft)}
      <span className="tabular-nums">
        {current + 1}/{ids.length}
      </span>
      {step(1, `Next version of this ${what}`, ChevronRight)}
    </span>
  );
}
