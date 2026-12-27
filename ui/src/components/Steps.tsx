import { useState } from 'react';
import { ChevronRight } from 'lucide-react';
import type { ChatMessage, StepDetail } from '../lib/api';
import { activityTargets } from '../lib/chat';
import { errorMessage } from '../lib/format';
import { inChat } from '../lib/notes';
import { useWorkspace } from '../lib/workspace';
import { Diff } from './Diff';

/** One thing the model did. Changes and commands open to show the diff or output. */
function Step({ call }: { call: ChatMessage }) {
  const w = useWorkspace();
  const [open, setOpen] = useState(false);
  const [detail, setDetail] = useState<StepDetail>();
  const [problem, setProblem] = useState('');
  const tone = call.tool_error ? 'text-accent' : '';
  if (!call.detail) return <span className={'break-words ' + tone}>{call.body}</span>;
  const toggle = async () => {
    setOpen(!open);
    if (open || detail) return;
    setProblem('');
    try {
      setDetail(await w.client.stepDetail(w.state?.session_id ?? '', call.id));
    } catch (err) {
      setProblem(errorMessage(err, 'Could not open this step'));
    }
  };
  const text = detail?.diff || detail?.output;
  return (
    <div className="min-w-0">
      <button type="button" aria-expanded={open} className={'flex max-w-full items-start gap-1 text-left hover:text-ink ' + tone} onClick={() => void toggle()}>
        <ChevronRight size={13} className={'mt-0.5 shrink-0 text-faint transition-transform ' + (open ? 'rotate-90' : '')} />
        <span className="min-w-0 break-words">{call.body}</span>
      </button>
      {open && (
        <div className="mt-1.5 mb-1">
          {text ? <Diff text={text} className="max-h-96" /> : <p>{problem || (detail ? 'Nothing to show.' : 'Loading…')}</p>}
        </div>
      )}
    </div>
  );
}

/** The steps between two messages, folded into one line once there are several. */
export function Steps({ calls, open }: { calls: ChatMessage[]; /** Lists every step. */ open?: boolean }) {
  const w = useWorkspace();
  const { notes, artifacts } = activityTargets(calls);
  const failed = calls.filter((c) => c.tool_error).length;
  const last = calls[calls.length - 1];
  const list = (className: string) => (
    <ol className={className}>
      {calls.map((c) => (
        <li key={c.id}>
          <Step call={c} />
        </li>
      ))}
    </ol>
  );
  if (open) return list('space-y-1.5 text-sm text-dim');
  return (
    <div className="flex flex-wrap items-start gap-x-3 gap-y-1 text-xs text-dim">
      {calls.length === 1 ? (
        <Step call={calls[0]} />
      ) : (
        <details className="group/steps w-full min-w-0">
          <summary className="flex cursor-pointer list-none items-start gap-1 hover:text-ink">
            <ChevronRight size={13} className="mt-0.5 shrink-0 text-faint transition-transform group-open/steps:rotate-90" />
            <span className="min-w-0 truncate">
              {calls.length} steps
              {failed > 0 && <span className="text-accent"> · {failed} declined or failed</span>}
              <span className="text-faint group-open/steps:hidden"> · {last.body}</span>
            </span>
          </summary>
          {list('mt-2 ml-1.5 space-y-1.5 border-l border-line pl-3')}
        </details>
      )}
      {w.notes
        .filter((n) => inChat(n) && notes.has(n.id))
        .map((n) => (
          <button type="button" key={n.id} className="text-left link" onClick={() => w.openNote(n.id)}>
            {n.title} →
          </button>
        ))}
      {w.state?.artifacts
        .filter((a) => artifacts.has(a.slug))
        .map((a) => (
          <button type="button" key={a.slug} className="text-left link" onClick={() => w.openArtifact(a.slug)}>
            {a.title} →
          </button>
        ))}
    </div>
  );
}
