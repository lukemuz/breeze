import { ChevronDown } from 'lucide-react';
import { Briefing } from '../components/Briefing';
import type { BreezeState, Lasting } from '../lib/api';
import { ApprovalCard } from '../components/Cards';

function Decision({ title, label, children }: { title: string; label: string; children: React.ReactNode }) {
  return (
    <details className="group/decision py-1">
      <summary className="flex cursor-pointer list-none items-center gap-3 py-3">
        <span className="min-w-0 flex-1 text-sm font-medium break-words group-open/decision:text-dim">{title}</span>
        <span className="shrink-0 text-xs text-accent">{label}</span>
        <ChevronDown className="size-4 shrink-0 text-dim group-open/decision:rotate-180" />
      </summary>
      <div className="pb-3">{children}</div>
    </details>
  );
}

export function TodayView({ state, onResolve, approvalBusy, offline }: {
  state: BreezeState | null;
  onResolve: (id: string, approved: boolean, edit?: string, lasting?: Lasting) => void;
  approvalBusy: boolean;
  offline: boolean;
}) {
  const approvals = (state?.approvals ?? []).filter((a) => a.status === 'pending');
  return (
    <div className="min-h-0 flex-1 overflow-y-auto px-5 pb-safe sm:px-8">
      <div className="mx-auto max-w-2xl pt-8 pb-16 sm:pt-14">
        <Briefing decisions={approvals.length} offline={offline}>
          {approvals.map((a) => (
            <Decision key={a.id} title={a.title} label="Review request">
              <ApprovalCard item={a} busy={approvalBusy} onResolve={onResolve} />
            </Decision>
          ))}
        </Briefing>
      </div>
    </div>
  );
}
