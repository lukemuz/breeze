import { useEffect, useRef, useState } from 'react';
import { Archive, MoreHorizontal, Pencil, Repeat, Search, SquarePen, X } from 'lucide-react';
import type { ChatThread } from '../lib/api';
import { relativeTime } from '../lib/format';
import { followStatus } from '../lib/follow';
import { chatTitle, visibleChats } from '../lib/notes';
import { ChatArchives } from './ChatArchives';
import { Menu } from './Menu';

export interface ChatListProps {
  threads: ChatThread[];
  active: string;
  onOpen: (id: string) => void;
  onNew: () => void;
  onRename: (id: string, title: string) => Promise<boolean>;
  onArchive: (id: string) => void;
  onOngoing: () => void;
}

function Row({
  thread,
  active,
  onOpen,
  onRename,
  onArchive,
}: { thread: ChatThread; active: boolean } & Omit<ChatListProps, 'threads' | 'active' | 'onNew' | 'onOngoing'>) {
  const [name, setName] = useState<string>();
  const title = chatTitle(thread);
  if (name !== undefined)
    return (
      <form
        onSubmit={async (e) => {
          e.preventDefault();
          if (name.trim() && (await onRename(thread.id, name))) setName(undefined);
        }}
      >
        <input
          autoFocus
          aria-label="Chat name"
          maxLength={80}
          className="w-full rounded-lg border border-amber-500/50 bg-black/30 px-3 py-2 text-base outline-none sm:text-sm"
          value={name}
          onFocus={(e) => e.target.select()}
          onChange={(e) => setName(e.target.value)}
          onBlur={() => setName(undefined)}
          onKeyDown={(e) => {
            if (e.key !== 'Escape') return;
            e.preventDefault();
            setName(undefined);
          }}
        />
      </form>
    );
  return (
    <div className={'group flex items-center rounded-lg ' + (active ? 'bg-white/[.08]' : 'hover:bg-white/5')}>
      <button
        type="button"
        aria-current={active ? 'page' : undefined}
        className="flex min-h-11 min-w-0 flex-1 items-center gap-2 pl-3 text-left text-sm lg:min-h-9"
        onClick={() => onOpen(thread.id)}
      >
        {thread.busy && <span role="img" aria-label="Working" className="size-1.5 shrink-0 animate-pulse rounded-full bg-amber-400" />}
        {!thread.busy && thread.unread && !active && <span role="img" aria-label="Unread" className="size-2 shrink-0 rounded-full bg-sky-400" />}
        <span
          className={
            'min-w-0 flex-1 truncate ' + (active ? 'text-zinc-50' : thread.unread ? 'font-semibold text-zinc-50' : 'text-zinc-300')
          }
        >
          {title}
        </span>
        {thread.asking && <span className="shrink-0 text-xs text-amber-300">Needs you</span>}
        {thread.follow && (
          <span title={followStatus(thread.follow)} className="shrink-0">
            <Repeat
              size={13}
              role="img"
              aria-label={'Keeps going. ' + followStatus(thread.follow)}
              className={thread.follow.paused ? 'text-zinc-600' : 'text-amber-300/80'}
            />
          </span>
        )}
        {!thread.empty && <span className="shrink-0 text-xs text-zinc-500">{relativeTime(thread.updated_at).replace(/^just | ago$/, '')}</span>}
      </button>
      {!thread.empty ? (
        <Menu
          label={'Options for ' + title}
          className="rounded-lg p-2.5 text-zinc-500 hover:text-zinc-100 lg:p-2"
          items={[
            { label: 'Rename', icon: Pencil, onSelect: () => setName(title) },
            { label: 'Archive', icon: Archive, disabled: thread.busy, onSelect: () => onArchive(thread.id) },
          ]}
        >
          <MoreHorizontal size={16} />
        </Menu>
      ) : (
        <span className="w-9" />
      )}
    </div>
  );
}

export function ChatList(props: ChatListProps) {
  const following = props.threads.filter((t) => t.follow).length;
  const link = 'flex min-h-11 w-full items-center gap-2.5 rounded-lg px-3 text-sm text-zinc-300 hover:bg-white/5 lg:min-h-9';
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-1 p-2">
      <button type="button" className={link} onClick={props.onNew}>
        <SquarePen size={16} className="text-amber-300" /> New chat
      </button>
      <a href="#search" className={link} title="Search chats (Ctrl or ⌘ + K)">
        <Search size={16} className="text-zinc-500" /> Search
      </a>
      {following > 0 && (
        <button type="button" className={link} onClick={props.onOngoing}>
          <Repeat size={16} className="text-zinc-500" /> Ongoing <span className="ml-auto text-xs text-zinc-500">{following}</span>
        </button>
      )}
      <nav aria-label="Chats" className="mt-2 min-h-0 flex-1 space-y-0.5 overflow-y-auto border-t border-white/5 pt-2">
        {visibleChats(props.threads, props.active).map((t) => (
          <Row
            key={t.id}
            thread={t}
            active={t.id === props.active}
            onOpen={props.onOpen}
            onRename={props.onRename}
            onArchive={props.onArchive}
          />
        ))}
      </nav>
      <ChatArchives className={link} onRestored={props.onOpen} />
    </div>
  );
}

/** The chat list on narrow screens. */
export function ChatDrawer({ open, onClose, ...props }: ChatListProps & { open: boolean; onClose: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    if (open) dialog.current?.showModal();
    else dialog.current?.close();
  }, [open]);
  const then =
    <A extends unknown[]>(fn: (...args: A) => void) =>
    (...args: A) => {
      onClose();
      fn(...args);
    };
  return (
    <dialog
      ref={dialog}
      aria-label="Chats"
      onClose={(e) => e.target === e.currentTarget && onClose()}
      onClick={(e) => {
        if (e.target === e.currentTarget || (e.target as HTMLElement).closest('a[href="#search"]')) onClose();
      }}
      className="m-0 h-dvh max-h-none w-[min(20rem,85vw)] max-w-none border-r border-zinc-800 bg-[#111318] text-zinc-100 backdrop:bg-black/60 lg:hidden"
    >
      {open && (
        <div className="flex h-full flex-col pt-safe pb-safe">
          <div className="flex items-center justify-between px-4 pt-3">
            <h2 className="font-semibold">Chats</h2>
            <button type="button" aria-label="Close chats" className="rounded-lg p-2 hover:bg-white/5" onClick={onClose}>
              <X size={18} />
            </button>
          </div>
          <ChatList {...props} onOpen={then(props.onOpen)} onNew={then(props.onNew)} onOngoing={then(props.onOngoing)} />
        </div>
      )}
    </dialog>
  );
}
