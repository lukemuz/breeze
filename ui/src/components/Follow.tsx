import { useState } from 'react';
import { Pause, Play, Repeat, Square } from 'lucide-react';
import type { ChatFollow, FollowAction } from '../lib/api';
import { modelName } from '../lib/models';
import { lookTime } from '../lib/follow';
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

/** What a chat keeps doing, how to change it and its recent checks. */
export function FollowDetails({ chat, follow }: { chat: string; follow: ChatFollow }) {
  return (
    <div className="max-h-[50dvh] space-y-3 overflow-y-auto pt-2 pb-4 lg:pt-0">
      <p className="break-words whitespace-pre-line text-ink">{follow.what}</p>
      {follow.model?.provider&&<p className="text-xs text-dim">Scheduled with {modelName(follow.model)}. Switching the chat model leaves this check in place.</p>}
      <FollowControls chat={chat} follow={follow} />
      <p className="text-xs text-dim">To change what it does or how often, just say so in the chat.</p>
      {!!follow.log?.length && (
        <div>
          <h3 className="text-xs font-medium text-dim">Recent checks</h3>
          <ol className="mt-1 divide-y divide-line text-xs leading-relaxed">
            {follow.log.map((c, i) => (
              <li key={c.at + i} className="py-2">
                <span className="text-faint">
                  {logTime(c.at)}
                  {c.told && ' · told you'}
                </span>
                {c.note && (
                  <div className="text-soft [&_*]:text-xs [&_*]:leading-5">
                    <Markdown content={c.note} />
                  </div>
                )}
                {c.trouble && <p className="break-words text-accent">{c.trouble}</p>}
              </li>
            ))}
          </ol>
        </div>
      )}
    </div>
  );
}

/** Separates a message Breeze started from the conversation before it. */
export function WakeDivider({ at }: { at?: string }) {
  return (
    <div className="flex items-center gap-3 text-xs text-faint">
      <span className="h-px flex-1 bg-active" />
      <span>Breeze looked again{at ? ' · ' + (Date.now() - Date.parse(at) > 6 * 86400000 ? logTime(at) : pastTime(at)) : ''}</span>
      <span className="h-px flex-1 bg-active" />
    </div>
  );
}

function pastTime(iso: string) {
  const at = new Date(iso);
  return at.toDateString() === new Date().toDateString()
    ? lookTime(iso)
    : at.toLocaleString(undefined, { weekday: 'long', hour: 'numeric', minute: '2-digit' });
}
