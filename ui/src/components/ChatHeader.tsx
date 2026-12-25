import { useEffect, useState } from 'react';
import { ChevronDown, PanelLeft, Repeat, SquarePen } from 'lucide-react';
import type { ChatFollow } from '../lib/api';
import { followStatus } from '../lib/follow';
import { FollowDetails } from './Follow';

const icon = 'relative grid size-11 shrink-0 place-items-center rounded-lg text-dim hover:bg-hover hover:text-ink';

/**
 * The top of a chat. On a phone, one row holds the chat list, the title and
 * what Breeze keeps doing. Wider screens list chats at the side, so there it
 * only appears for a chat that keeps going.
 */
export function ChatHeader({
  chat,
  title,
  news,
  follow,
  asking,
  narrow,
  onChats,
  onNew,
}: {
  chat: string;
  title: string;
  /** Another chat has something to show. */
  news: boolean;
  follow?: ChatFollow;
  asking: boolean;
  /** An open artifact takes the place of the chat list until the screen is extra wide. */
  narrow: boolean;
  onChats: () => void;
  onNew: () => void;
}) {
  const [open, setOpen] = useState(false);
  useEffect(() => setOpen(false), [chat]);
  const status = follow && (
    <span className={'min-w-0 truncate text-xs ' + (follow.failing || asking ? 'text-accent' : 'text-dim')}>{followStatus(follow, asking)}</span>
  );
  const chevron = <ChevronDown size={14} className={'shrink-0 text-faint ' + (open ? 'rotate-180' : '')} />;
  const slim = narrow ? 'xl:hidden' : 'lg:hidden';
  const Section = follow ? 'section' : 'div';
  return (
    <Section
      aria-label={follow && 'What Breeze keeps doing here'}
      className={'shrink-0 border-b border-line text-sm ' + (follow ? '' : slim)}
    >
      <div className={'flex items-center px-1 ' + slim}>
        <button type="button" aria-label="Show chats" title="Chats" className={icon} onClick={onChats}>
          <PanelLeft size={18} />
          {news && (
            <span role="img" aria-label="Other chats have news" className="absolute top-2 right-2 size-2 rounded-full bg-news" />
          )}
        </button>
        {follow ? (
          <button
            type="button"
            aria-expanded={open}
            onClick={() => setOpen(!open)}
            className="min-h-11 min-w-0 flex-1 rounded-lg px-1 text-left leading-tight hover:bg-hover"
          >
            <span className="block truncate font-medium text-ink">{title}</span>
            <span className="flex items-center gap-1.5">
              <Repeat size={12} className="shrink-0 text-faint" />
              {status}
              {chevron}
            </span>
          </button>
        ) : (
          <button type="button" onClick={onChats} className="min-h-11 min-w-0 flex-1 truncate rounded-lg px-1 text-left font-medium text-ink">
            {title}
          </button>
        )}
        <button type="button" aria-label="New chat" title="New chat" className={icon} onClick={onNew}>
          <SquarePen size={18} />
        </button>
      </div>
      {follow && (
        <div className="mx-auto max-w-3xl px-4">
          <button
            type="button"
            aria-expanded={open}
            onClick={() => setOpen(!open)}
            className={'hidden min-h-10 w-full items-center gap-2.5 text-left ' + (narrow ? 'xl:flex' : 'lg:flex')}
          >
            <Repeat size={14} className="shrink-0 text-faint" />
            <span className="min-w-0 flex-1 truncate text-soft">{open ? 'Ongoing' : follow.what}</span>
            {status}
            {chevron}
          </button>
          {open && <FollowDetails chat={chat} follow={follow} />}
        </div>
      )}
    </Section>
  );
}
