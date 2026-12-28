import { useEffect, useRef, useState } from 'react';
import { Check, Copy, FileText, Pencil } from 'lucide-react';
import type { ChatMessage } from '../lib/api';
import { useWorkspace } from '../lib/workspace';
import { primaryButton, secondaryButton } from './Cards';
import { Remembered } from './Remembered';
import { iconAction } from './ReplyActions';
import { VersionSwitch } from './VersionSwitch';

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
  const [tapped, tap] = useState(false);
  // Notes that every chat reads go without saying.
  const sources = Object.entries(message.sources ?? {}).map(([key, rev]) => ({ key, rev, note: w.notes.find((n) => key === 'note:' + n.id) }));
  const named = sources.filter((s) => s.note?.access !== 'always');
  const save = async () => {
    const next = text?.trim();
    if (busy || (!next && !message.attachments?.length)) return;
    if (next === message.body) return setText(undefined);
    if (await onEdit(next ?? '')) setText(undefined);
  };
  if (text !== undefined)
    return (
      <div className="ml-auto w-full max-w-[92%] space-y-2 rounded-2xl border border-primary/40 bg-active p-3">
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
            if (e.key === 'Enter' && !e.shiftKey && !window.matchMedia('(pointer: coarse)').matches) {
              e.preventDefault();
              void save();
            }
          }}
        />
        <div className="flex flex-wrap items-center justify-end gap-2">
          {!latest && <span className="mr-auto text-xs text-dim">The chat continues from here. You can switch back to this version.</span>}
          <button type="button" className={secondaryButton} onClick={() => setText(undefined)}>
            Cancel
          </button>
          <button type="button" className={primaryButton} disabled={busy} onClick={() => void save()}>
            Send
          </button>
        </div>
      </div>
    );
  // Without a mouse, a tap on your words brings up what you can do with them.
  return (
    <div className="said-by-you group mb-2 flex flex-col items-end sm:-mb-1" data-tapped={tapped || undefined} onClick={() => tap(!tapped)}>
      <div className="bubble max-w-[82%] space-y-2 rounded-2xl rounded-br-md bg-bubble px-4 py-2.5 text-[15px] leading-relaxed break-words whitespace-pre-wrap text-ink">
        {!!message.attachments?.length && (
          <div className="flex flex-wrap gap-2">
            {message.attachments.map((att, i) =>
              att.image_block !== undefined ? (
                <ChatImage key={i} message={message.id} block={att.image_block} name={att.name} />
              ) : (
                <span
                  key={i}
                  className="inline-flex items-center gap-1.5 rounded-lg border border-line bg-hover px-2.5 py-1 text-xs text-ink"
                >
                  <FileText className="h-3.5 w-3.5 text-dim" />
                  {att.name}
                </span>
              ),
            )}
          </div>
        )}
        {message.brief && <p className="text-xs text-dim">Brief from the chat that started this task</p>}
        {message.body && <div>{message.body}</div>}
        {named.length > 0 && (
          <details className="text-xs text-dim">
            <summary>Sources used</summary>
            {named.map(({ key, rev, note }) => (
              <div key={key} className="mt-1">
                {note?.title ?? (key.startsWith('file:') ? key.slice(5) : 'Note')}
                {note && note.revision !== rev ? ' · Updated since' : ''}
              </div>
            ))}
          </details>
        )}
      </div>
      <div className="said-actions mt-0.5 flex items-center text-xs text-faint">
        <div className="flex focus-within:opacity-100 group-hover:opacity-100 [@media(hover:hover)]:opacity-0">
          <button
            type="button"
            className={iconAction}
            aria-label="Copy message"
            title="Copy"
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
            {copied ? <Check size={15} className="text-good" /> : <Copy size={15} />}
          </button>
          <button type="button" className={iconAction} aria-label="Edit" title="Edit" disabled={busy} onClick={() => setText(message.body)}>
            <Pencil size={15} />
          </button>
        </div>
        <VersionSwitch versions={message.versions} what="message" busy={busy} />
      </div>
      {message.remembered && <Remembered changes={message.remembered} />}
    </div>
  );
}

// Keep the blob URL across state refreshes, but release it on chat switch
// or sign-out. Only request previews close to the visible transcript.
function ChatImage({ message, block, name }: { message: string; block: number; name: string }) {
  const { client } = useWorkspace();
  const button = useRef<HTMLButtonElement>(null);
  const [url, setURL] = useState('');
  const [failed, setFailed] = useState(false);
  const [original, setOriginal] = useState(false);
  const [attempt, retry] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    let objectURL = '';
    const load = async () => {
      try {
        const blob = await client.chatImage(message, block, !original, controller.signal);
        if (!controller.signal.aborted) {
          objectURL = URL.createObjectURL(blob);
          setURL(objectURL);
        }
      } catch {
        if (!controller.signal.aborted) setFailed(true);
      }
    };
    const observer = new IntersectionObserver(([entry]) => {
      if (entry.isIntersecting) {
        observer.disconnect();
        void load();
      }
    });
    observer.observe(button.current!);
    return () => {
      observer.disconnect();
      controller.abort();
      if (objectURL) URL.revokeObjectURL(objectURL);
    };
  }, [client, message, block, original, attempt]);

  return (
    <button
      ref={button}
      disabled={!url && !failed}
      type="button"
      className="min-h-12 min-w-12 rounded-xl text-xs text-dim"
      aria-label={failed ? 'Retry image' : original ? 'Show thumbnail' : 'Show original image'}
      onClick={() => {
        setURL('');
        if (failed) {
          setFailed(false);
          retry((n) => n + 1);
        } else setOriginal(!original);
      }}
    >
      {failed ? 'Image unavailable · Retry' : url ? (
        <img
          src={url}
          onError={() => setFailed(true)}
          alt={name}
          className={'max-w-full rounded-xl border border-line object-contain ' + (original ? '' : 'max-h-56')}
        />
      ) : 'Loading image…'}
    </button>
  );
}
