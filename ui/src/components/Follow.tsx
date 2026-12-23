import { useEffect, useState } from 'react';
import { ChevronDown, Pause, Play, Repeat, Square } from 'lucide-react';
import type { ChatFollow, FollowAction } from '../lib/api';
import { followStatus, lookTime } from '../lib/follow';
import { errorMessage } from '../lib/format';
import { useWorkspace } from '../lib/workspace';
import { secondaryButton } from './Cards';
import { Markdown } from './Markdown';

/** Check now, pause and stop for one chat. */
export function FollowControls({ chat, follow }: { chat: string; follow: ChatFollow }) {
  const w = useWorkspace();
  const [busy, setBusy] = useState(false);
  const act = async (action: FollowAction, done: string) => {
    setBusy(true);
    try {
      await w.client.follow(chat, action);
      w.notify(done);
    } catch (err) {
      w.notify(errorMessage(err, 'Could not change this'));
    } finally {
      setBusy(false);
      w.refresh();
    }
  };
  const button = secondaryButton + ' min-h-10 sm:min-h-8';
  return (
    <div className="flex flex-wrap gap-2">
      <button type="button" className={button} disabled={busy || follow.checking} onClick={() => void act('check', 'Looking now')}>
        <Repeat size={13} /> Check now
      </button>
      {follow.paused ? (
        <button type="button" className={button} disabled={busy} onClick={() => void act('resume', 'Resumed')}>
          <Play size={13} /> Resume
        </button>
      ) : (
        <button type="button" className={button} disabled={busy} onClick={() => void act('pause', 'Paused')}>
          <Pause size={13} /> Pause
        </button>
      )}
      <button
        type="button"
        className={button}
        disabled={busy}
        onClick={() => void act('stop', 'Stopped. This chat won’t continue on its own.')}
      >
        <Square size={13} /> Stop
      </button>
    </div>
  );
}

function logTime(iso: string) {
  return new Date(iso).toLocaleString(undefined, { weekday: 'short', day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' });
}

/** Shows at the top of a chat that keeps going by itself. */
export function FollowBar({ chat, follow, asking }: { chat: string; follow: ChatFollow; asking: boolean }) {
  const [open, setOpen] = useState(false);
  useEffect(() => setOpen(false), [chat]);
  return (
    <section aria-label="What Breeze keeps doing here" className="shrink-0 border-b border-white/[.065] bg-[#101216] text-sm">
      <div className="mx-auto max-w-3xl px-4">
        <button
          type="button"
          aria-expanded={open}
          onClick={() => setOpen(!open)}
          className="flex min-h-11 w-full items-center gap-2.5 text-left lg:min-h-10"
        >
          <Repeat size={14} className={'shrink-0 ' + (follow.paused ? 'text-zinc-500' : 'text-amber-300')} />
          <span className="min-w-0 flex-1 truncate text-zinc-300">{open ? 'Ongoing' : follow.what}</span>
          <span className={'shrink-0 text-xs ' + (follow.failing || asking ? 'text-amber-200' : 'text-zinc-400')}>
            {followStatus(follow, asking)}
          </span>
          <ChevronDown size={15} className={'shrink-0 text-zinc-500 ' + (open ? 'rotate-180' : '')} />
        </button>
        {open && (
          <div className="max-h-[50dvh] space-y-3 overflow-y-auto pb-4">
            <p className="break-words whitespace-pre-line text-zinc-100">{follow.what}</p>
            <FollowControls chat={chat} follow={follow} />
            <p className="text-xs text-zinc-400">To change what it does or how often, just say so in the chat.</p>
            {!!follow.log?.length && (
              <div>
                <h3 className="text-xs font-medium text-zinc-400">Recent checks</h3>
                <ol className="mt-1 divide-y divide-white/5 text-xs leading-relaxed">
                  {follow.log.map((c, i) => (
                    <li key={c.at + i} className="py-2">
                      <span className="text-zinc-500">
                        {logTime(c.at)}
                        {c.told && ' · told you'}
                      </span>
                      {c.note && (
                        <div className="text-zinc-300 [&_*]:text-xs [&_*]:leading-5">
                          <Markdown content={c.note} />
                        </div>
                      )}
                      {c.trouble && <p className="break-words text-amber-200">{c.trouble}</p>}
                    </li>
                  ))}
                </ol>
              </div>
            )}
          </div>
        )}
      </div>
    </section>
  );
}

/** Separates a message Breeze started from the conversation before it. */
export function WakeDivider({ at }: { at?: string }) {
  return (
    <div className="flex items-center gap-3 text-xs text-zinc-500">
      <span className="h-px flex-1 bg-white/[.07]" />
      <span>Breeze looked again{at ? ' · ' + (Date.now() - Date.parse(at) > 6 * 86400000 ? logTime(at) : pastTime(at)) : ''}</span>
      <span className="h-px flex-1 bg-white/[.07]" />
    </div>
  );
}

function pastTime(iso: string) {
  const at = new Date(iso);
  return at.toDateString() === new Date().toDateString()
    ? lookTime(iso)
    : at.toLocaleString(undefined, { weekday: 'long', hour: 'numeric', minute: '2-digit' });
}
