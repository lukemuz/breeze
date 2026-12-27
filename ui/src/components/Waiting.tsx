import { Clock, FileText } from 'lucide-react';
import type { ChatMessage } from '../lib/api';

/** Messages sent while Breeze works, until the model reads them. */
export function Waiting({
  messages, busy, laterOnly, onTakeBack, onSend,
}: {
  messages: ChatMessage[];
  busy: boolean;
  /** This agent only reads messages between replies. */
  laterOnly: boolean;
  onTakeBack: (message: ChatMessage) => void;
  onSend: () => void;
}) {
  if (!messages.length) return null;
  return (
    <div aria-label="Waiting messages" className="flex flex-col items-end gap-2">
      {messages.map((m) => (
        <div key={m.id} className="flex max-w-[82%] flex-col items-end">
          <div className="rounded-2xl rounded-br-md border border-dashed border-edge px-4 py-2.5 text-[15px] leading-relaxed break-words whitespace-pre-wrap text-soft">
            {m.attachments?.map((a, i) => (
              <span key={i} className="mr-2 inline-flex items-center gap-1.5 text-xs text-dim">
                <FileText size={14} /> {a.name}
              </span>
            ))}
            {m.body}
          </div>
          <button type="button" className="mt-1 text-xs text-dim hover:text-ink" onClick={() => onTakeBack(m)}>
            Take back
          </button>
        </div>
      ))}
      <p className="flex items-center gap-1.5 text-xs text-dim">
        {busy ? (
          <>
            <Clock size={13} /> {laterOnly ? 'Breeze reads this after its reply' : 'Breeze reads this after the current step'}
          </>
        ) : (
          <>
            Not sent, because the reply stopped.
            <button type="button" className="link" onClick={onSend}>
              Send now
            </button>
          </>
        )}
      </p>
    </div>
  );
}
