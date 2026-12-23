import { useState } from 'react';
import { Check, Copy, FileText, Pencil } from 'lucide-react';
import type { ChatMessage } from '../lib/api';
import { useWorkspace } from '../lib/workspace';
import { primaryButton, secondaryButton } from './Cards';
import { Remembered } from './Remembered';
import { VersionSwitch } from './VersionSwitch';

const action = 'inline-flex min-h-8 items-center gap-1 rounded-lg px-1.5 hover:text-amber-300';

export function UserMessage({
  message,
  latest,
  busy,
  onEdit,
}: {
  message: ChatMessage;
  /** False when editing hides later messages. */
  latest: boolean;
  busy: boolean;
  onEdit: (text: string) => Promise<boolean>;
}) {
  const w = useWorkspace();
  const [text, setText] = useState<string>();
  const [copied, setCopied] = useState(false);
  const save = async () => {
    const next = text?.trim();
    if (busy || (!next && !message.attachments?.length)) return;
    if (next === message.body) return setText(undefined);
    if (await onEdit(next ?? '')) setText(undefined);
  };
  if (text !== undefined)
    return (
      <div className="ml-auto w-full max-w-[92%] space-y-2 rounded-2xl border border-amber-500/40 bg-zinc-800/60 p-3">
        <textarea
          autoFocus
          aria-label="Edit message"
          rows={Math.min(12, Math.max(2, text.split('\n').length))}
          className="block w-full resize-y bg-transparent text-base leading-relaxed outline-none sm:text-[15px]"
          value={text}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing) return;
            if (e.key === 'Escape') setText(undefined);
            if (e.key === 'Enter' && !e.shiftKey) {
              e.preventDefault();
              void save();
            }
          }}
        />
        <div className="flex flex-wrap items-center justify-end gap-2">
          {!latest && (
            <span className="mr-auto text-xs text-zinc-400">The chat continues from here. You can switch back to this version.</span>
          )}
          <button type="button" className={secondaryButton} onClick={() => setText(undefined)}>
            Cancel
          </button>
          <button type="button" className={primaryButton} disabled={busy} onClick={() => void save()}>
            Send
          </button>
        </div>
      </div>
    );
  return (
    <div className="group -mb-3 flex flex-col items-end">
      <div className="max-w-[82%] space-y-2 rounded-2xl rounded-br-md bg-zinc-800/90 px-4 py-2.5 text-[15px] leading-relaxed break-words whitespace-pre-wrap text-zinc-100">
        {!!message.attachments?.length && (
          <div className="flex flex-wrap gap-2">
            {message.attachments.map((att, i) =>
              att.data_url ? (
                <img
                  key={i}
                  src={att.data_url}
                  alt={att.name}
                  className="max-h-56 max-w-full rounded-xl border border-white/10 object-contain"
                />
              ) : (
                <span
                  key={i}
                  className="inline-flex items-center gap-1.5 rounded-lg border border-white/10 bg-black/25 px-2.5 py-1 text-xs text-zinc-200"
                >
                  <FileText className="h-3.5 w-3.5 text-amber-300" />
                  {att.name}
                </span>
              ),
            )}
          </div>
        )}
        {message.body && <div>{message.body}</div>}
      </div>
      <div className="mt-0.5 flex items-center gap-2 text-xs text-zinc-500">
        <div className="flex gap-2 focus-within:opacity-100 group-hover:opacity-100 [@media(hover:hover)]:opacity-0">
          <button
            type="button"
            className={action}
            aria-label="Copy message"
            onClick={async () => {
              try {
                await navigator.clipboard.writeText(message.body);
                setCopied(true);
                setTimeout(() => setCopied(false), 1500);
              } catch {
                w.notify('Copying needs HTTPS or this computer. Select the text instead.');
              }
            }}
          >
            {copied ? <Check size={13} /> : <Copy size={13} />}
          </button>
          <button type="button" className={action} disabled={busy} onClick={() => setText(message.body)}>
            <Pencil size={13} /> Edit
          </button>
        </div>
        <VersionSwitch versions={message.versions} what="message" busy={busy} />
      </div>
      {message.remembered && <Remembered changes={message.remembered} />}
    </div>
  );
}
