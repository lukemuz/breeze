import { ChevronDown } from 'lucide-react';
import { NeedsUserCard, Proposal } from '../components/Proposal';
import { Briefing } from '../components/Briefing';
import type { BreezeState } from '../lib/api';
import { ApprovalCard } from '../components/Cards';

export interface TodayActions {
  resolveApproval: (id: string, approved: boolean, edit?: string) => void;
  answerGoal: (id: string, answer: string) => Promise<boolean>;
  cancelJob: (id: string) => void;
  openGoal: (id: string) => void;
}

function Decision({ title, label, children }: { title: string; label: string; children: React.ReactNode }) {
  return (
    <details className="group/decision py-1">
      <summary className="flex cursor-pointer list-none items-center gap-3 py-3">
        <span className="min-w-0 flex-1 text-sm font-medium break-words group-open/decision:text-zinc-400">{title}</span>
        <span className="shrink-0 text-xs text-amber-300">{label}</span>
        <ChevronDown className="size-4 shrink-0 text-zinc-400 group-open/decision:rotate-180" />
      </summary>
      <div className="pb-3">{children}</div>
    </details>
  );
}

export function TodayView({ state, actions, approvalBusy, offline }: {
  state: BreezeState | null;
  actions: TodayActions;
  approvalBusy: boolean;
  offline: boolean;
}) {
  const goals = state?.goals ?? [];
  const approvals = (state?.approvals ?? []).filter((a) => a.status === 'pending');
  const questions = goals.filter((g) => g.status === 'needs_user');
  const proposals = goals.filter((g) => g.status === 'waiting_approval');
  const decisions = proposals.length + approvals.length + questions.length;
  return (
    <div className="min-h-0 flex-1 overflow-y-auto px-5 pb-safe sm:px-8">
      <div className="mx-auto max-w-2xl pt-8 pb-16 sm:pt-14">
        <Briefing decisions={decisions} offline={offline}>
          {proposals.map((g) => (
            <Decision key={g.action?.id ?? g.id} title={g.title} label="Review proposal">
              <Proposal goal={g} />
            </Decision>
          ))}
          {approvals.map((a) => (
            <Decision key={a.id} title={a.title} label="Review request">
              <ApprovalCard item={a} busy={approvalBusy} onResolve={actions.resolveApproval} />
            </Decision>
          ))}
          {questions.map((g) => (
            <Decision key={g.id} title={g.question || g.title} label="Answer">
              <NeedsUserCard goal={g} onAnswer={actions.answerGoal} onOpen={() => actions.openGoal(g.id)} />
            </Decision>
          ))}
        </Briefing>
      </div>
    </div>
  );
}
