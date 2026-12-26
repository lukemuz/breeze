import { useEffect, useState } from 'react';
import { ChevronDown, Repeat } from 'lucide-react';
import type { ChatFollow } from '../lib/api';
import { followStatus } from '../lib/follow';
import { FollowDetails } from './Follow';

export function ChatHeader({ chat, follow, asking }: { chat: string; follow?: ChatFollow; asking: boolean }) {
  const [open, setOpen] = useState(false);
  useEffect(() => setOpen(false), [chat]);
  if (!follow) return null;
  return (
    <section aria-label="What Breeze keeps doing here" className="shrink-0 border-b border-line text-sm">
      <div className="mx-auto max-w-3xl px-4">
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
  );
}
