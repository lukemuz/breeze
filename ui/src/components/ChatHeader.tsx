import { useEffect, useState } from 'react';
import { ArrowLeft, ChevronDown, Repeat } from 'lucide-react';
import type { ChatFollow, ChatThread } from '../lib/api';
import { followStatus } from '../lib/follow';
import { chatTitle } from '../lib/notes';
import { useWorkspace } from '../lib/workspace';
import { FollowDetails } from './Follow';

export function ChatHeader({
  chat,
  parent,
  follow,
  asking,
}: {
  chat: string;
  parent?: ChatThread;
  follow?: ChatFollow;
  asking: boolean;
}) {
  const w = useWorkspace();
  const [open, setOpen] = useState(false);
  useEffect(() => setOpen(false), [chat]);
  const back = parent && (
    <button
      type="button"
      className="flex shrink-0 items-center gap-2 border-b border-line px-4 py-2 text-left text-xs text-dim hover:text-ink"
      onClick={() => w.openChat(parent.id)}
    >
      <ArrowLeft size={13} className="shrink-0" />
      <span className="truncate">Background task for {chatTitle(parent)}</span>
    </button>
  );
  if (!follow) return back;
  return (
    <>
    {back}
    <section aria-label="What Breeze keeps doing here" className="shrink-0 border-b border-line text-sm">
      <div className="follow-strip mx-auto max-w-3xl px-4">
        <button
          type="button"
          aria-expanded={open}
          onClick={() => setOpen(!open)}
          className="flex min-h-10 w-full items-center gap-2.5 text-left"
        >
          <Repeat size={14} className="shrink-0 text-faint" />
          <span className="min-w-0 flex-1 truncate text-soft">{open ? 'Ongoing' : follow.what}</span>
          <span className={'truncate text-xs ' + (follow.failing || asking ? 'text-accent' : 'text-dim')}>
            {followStatus(follow, asking)}
          </span>
          <ChevronDown size={14} />
        </button>
        {open && <FollowDetails chat={chat} follow={follow} />}
      </div>
    </section>
    </>
  );
}
