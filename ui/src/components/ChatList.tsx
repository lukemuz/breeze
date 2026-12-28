import { useEffect, useRef, useState } from 'react';
import { Archive, MoreHorizontal, Pencil, Repeat, Settings, Square, Trash2, X } from 'lucide-react';
import type { ChatThread } from '../lib/api';
import { errorMessage, relativeTime } from '../lib/format';
import { followShort, followStatus } from '../lib/follow';
import { chatTitle } from '../lib/notes';
import { useWorkspace } from '../lib/workspace';
import { FolderTree, type FolderNav } from './Folders';
import { ChatArchives } from './ChatArchives';
import { Menu } from './Menu';

export interface ChatListProps {
  threads: ChatThread[];
  active: string;
  onOpen: (id: string) => void;
  onNew: () => void;
  onRename: (id: string, title: string) => Promise<boolean>;
  onArchive: (id: string) => void;
  onDelete: (id: string, head: string, title: string) => Promise<boolean>;
  nav: FolderNav;
  hasDraft: (id: string) => boolean;
}

export function ChatRow({
  thread,
  draft,
  active,
  onOpen,
  onRename,
  onArchive,
  onDelete,
}: { thread: ChatThread; active: boolean; draft: boolean } & Omit<ChatListProps, 'threads' | 'active' | 'onNew' | 'nav' | 'hasDraft'>) {
  const w = useWorkspace();
  const [name, setName] = useState<string>();
  const title = chatTitle(thread);
  const activePlace = thread.place ? w.folderTitle(thread.place).split(' / ').at(-1) : '';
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
          className="w-full rounded-lg border border-primary/50 bg-well px-3 py-2 text-base outline-none sm:text-sm"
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
    <div className={'group flex items-center rounded-lg ' + (active ? 'bg-active' : 'hover:bg-hover')}>
      <button
        type="button"
        aria-current={active ? 'page' : undefined}
        className="flex min-h-11 min-w-0 flex-1 items-center gap-2 pl-3 text-left text-sm lg:min-h-9"
        onClick={() => onOpen(thread.id)}
      >
        {thread.busy && <span role="img" aria-label="Working" className="size-1.5 shrink-0 animate-pulse rounded-full bg-primary" />}
        {!thread.busy && thread.unread && !active && (
          <span role="img" aria-label="Unread" className="size-2 shrink-0 rounded-full bg-news" />
        )}
        <span className={'min-w-0 flex-1 truncate ' + (active ? 'text-strong' : thread.unread ? 'font-semibold text-strong' : 'text-soft')}>
          {draft && <span className="text-accent">Draft · </span>}
          {title}
        </span>
        {activePlace && !thread.asking && !thread.copy && (
          <span className="max-w-16 shrink-0 truncate rounded bg-hover px-1.5 py-0.5 text-[11px] text-dim" title={'Working in ' + w.folderTitle(thread.place!)}>
            {activePlace}
          </span>
        )}
        {thread.asking && <span className="shrink-0 text-xs text-accent">Needs you</span>}
        {!thread.asking && thread.copy && <span className="shrink-0 text-xs text-accent">Review</span>}
        {thread.follow && (
          <span title={followStatus(thread.follow)} className="shrink-0">
            <Repeat
              size={13}
              role="img"
              aria-label={'Keeps going. ' + followStatus(thread.follow)}
              className={thread.follow.paused ? 'text-faint' : 'text-dim'}
            />
          </span>
        )}
        {!thread.empty && !thread.asking && !thread.copy && (
          <span
            title={thread.follow && followStatus(thread.follow)}
            className={'chat-time shrink-0 text-xs ' + (thread.follow?.failing ? 'text-accent' : 'text-faint')}
          >
            {thread.follow ? followShort(thread.follow) : relativeTime(thread.updated_at).replace(/^just | ago$/, '')}
          </span>
        )}
      </button>
      {!thread.empty ? (
        <Menu
          label={'Options for ' + title}
          className="chat-more rounded-lg p-2.5 text-faint hover:text-ink lg:p-2"
          items={[
            { label: 'Rename', icon: Pencil, onSelect: () => setName(title) },
            !!thread.follow && {
              label: 'Stop checking',
              icon: Square,
              onSelect: () =>
                void w.client.follow(thread.id, 'stop').then(
                  () => {
                    w.notify('Stopped');
                    w.refresh();
                  },
                  (e) => w.notify(errorMessage(e, 'Could not stop')),
                ),
            },
            !!thread.copy && {
              label: 'Discard copy',
              icon: Trash2,
              onSelect: () => {
                if (!window.confirm(`Discard the separate copy for “${title}”?`)) return;
                void w.client.endCopy(thread.id, 'discard').then(
                  () => {
                    w.notify('Copy discarded');
                    w.refresh();
                  },
                  (e) => w.notify(errorMessage(e, 'Could not discard copy')),
                );
              },
            },
            { label: 'Archive', icon: Archive, disabled: thread.busy, onSelect: () => onArchive(thread.id) },
            {
              label: 'Delete chat',
              icon: Trash2,
              danger: true,
              disabled: thread.busy || !thread.head,
              onSelect: () => void onDelete(thread.id, thread.head, title),
            },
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
  const link = 'flex items-center gap-2 rounded-lg px-3 py-2 text-xs text-dim hover:bg-hover';
  return (
    <div className="flex min-h-0 flex-1 flex-col px-2 pb-2">
      <nav aria-label="Library and chats" className="min-h-0 flex-1 overflow-auto pt-1.5">
        <FolderTree nav={props.nav} onNew={props.onNew} />
        {props.threads
          .filter((t) => !t.empty || props.hasDraft(t.id))
          .map((t) => (
            <ChatRow
              key={t.id}
              thread={t}
              draft={props.hasDraft(t.id)}
              active={t.id === props.active}
              onOpen={props.onOpen}
              onRename={props.onRename}
              onArchive={props.onArchive}
              onDelete={props.onDelete}
            />
          ))}
      </nav>
      <div className="mt-2 flex items-center justify-between border-t border-line pt-2">
        <ChatArchives className={link} onRestored={props.onOpen} onDelete={props.onDelete} />
        <button className={link} onClick={() => props.nav.section('settings')}>
          <Settings size={15} />
          Settings
        </button>
      </div>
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
      className="m-0 h-dvh max-h-none w-[min(20rem,85vw)] max-w-none border-r border-line bg-bar text-ink backdrop:bg-scrim lg:hidden"
    >
      {open && (
        <div className="flex h-full flex-col pt-safe pb-safe">
          <div className="flex items-center justify-between px-4 pt-3">
            <h2 className="font-semibold">Breeze</h2>
            <button type="button" aria-label="Close chats" className="rounded-lg p-2 hover:bg-hover" onClick={onClose}>
              <X size={18} />
            </button>
          </div>
          <ChatList {...props} onOpen={then(props.onOpen)} onNew={then(props.onNew)} />
        </div>
      )}
    </dialog>
  );
}
