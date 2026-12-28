import { useEffect } from 'react';
import { Briefing } from '../components/Briefing';
import type { BreezeState, Lasting } from '../lib/api';
import { ApprovalCard } from '../components/Cards';
import { chatTitle } from '../lib/notes';
import { useWorkspace } from '../lib/workspace';

export function TodayView({
  state,
  focusApproval,
  onResolve,
  onOpenOngoing,
  approvalBusy,
  offline,
}: {
  state: BreezeState | null;
  focusApproval?: string;
  onResolve: (id: string, approved: boolean, edit?: string, lasting?: Lasting) => void;
  onOpenOngoing?: () => void;
  approvalBusy: boolean;
  offline: boolean;
}) {
  const w = useWorkspace();
  const approvals = (state?.approvals ?? []).filter((a) => a.status === 'pending');
  const threads = state?.threads ?? [];
  useEffect(() => {
    if (!focusApproval) return;
    document.getElementById('approval-' + focusApproval)?.scrollIntoView({ behavior: 'smooth', block: 'center' });
  }, [focusApproval, approvals.length]);
  return (
    <div className="min-h-0 flex-1 overflow-y-auto px-5 pb-safe sm:px-8">
      <div className="mx-auto max-w-2xl pt-6 pb-16 sm:pt-10">
        <Briefing decisions={approvals.length} offline={offline} onOpenOngoing={onOpenOngoing}>
          {approvals.map((a) => {
            const thread = a.session_id ? threads.find((t) => t.id === a.session_id) : undefined;
            const place = thread?.place || thread?.folder || '';
            return (
              <div key={a.id} className="space-y-2">
                {thread && (
                  <div className="flex items-center gap-2 text-xs text-dim">
                    <span className="min-w-0 truncate font-medium text-soft">{chatTitle(thread)}</span>
                    {place && <span className="shrink-0 rounded-md bg-well px-1.5 py-0.5 text-faint">{w.folderTitle(place)}</span>}
                    <button type="button" className="ml-auto shrink-0 link" onClick={() => w.openChat(thread.id)}>
                      Open chat
                    </button>
                  </div>
                )}
                <ApprovalCard item={a} busy={approvalBusy} onResolve={onResolve} />
              </div>
            );
          })}
        </Briefing>
      </div>
    </div>
  );
}
