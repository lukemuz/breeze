import { useEffect, useRef, useState } from 'react';
import {
  ChevronRight,
  PanelLeftClose,
  Repeat,
  Search,
  Settings,
  SquarePen,
  Sunrise,
  Wind,
  X,
} from 'lucide-react';
import type { ChatThread } from '../lib/api';
import { ChatArchives } from '../components/ChatArchives';
import { ChatRow, type ChatListProps } from '../components/ChatList';
import type { FileView, FolderNav } from '../components/Folders';
import { ongoing } from '../lib/follow';
import type { Source } from '../lib/start';
import { useWorkspace } from '../lib/workspace';
import { Explorer } from './Explorer';
import { StatusDot, type Status } from './Icons';

const mac = typeof navigator !== 'undefined' && navigator.platform.includes('Mac');
const navRow =
  'flex min-h-10 lg:min-h-8 w-full min-w-0 items-center gap-2.5 rounded-lg px-2.5 text-sm text-soft transition-colors hover:bg-hover hover:text-strong';
const footerBtn =
  'flex items-center gap-2 rounded-lg px-2.5 py-2 text-xs text-dim transition-colors hover:bg-hover hover:text-ink';
const CHAT_GROUPS_KEY = 'breeze.chatGroups';

type ChatBucket = 'waiting' | 'working' | 'recurring' | 'idle' | 'completed';

interface BucketSpec {
  id: ChatBucket;
  label: string;
  items: ChatThread[];
  dot?: Status;
  defaultOpen: boolean;
  limit: number;
}

function categorizeChats(all: ChatThread[], hasDraft: (id: string) => boolean): BucketSpec[] {
  const waiting: ChatThread[] = [];
  const working: ChatThread[] = [];
  const recurring: ChatThread[] = [];
  const idle: ChatThread[] = [];
  const completed: ChatThread[] = [];

  for (const t of all) {
    if (t.empty && !hasDraft(t.id)) continue;
    if (t.asking || t.copy) waiting.push(t);
    else if (t.busy || t.running || t.follow?.checking) working.push(t);
    else if (t.follow) recurring.push(t);
    else if (t.parent) completed.push(t);
    else idle.push(t);
  }

  return [
    { id: 'waiting', label: 'Waiting', items: waiting, dot: 'need', defaultOpen: true, limit: 15 },
    { id: 'working', label: 'Working', items: working, dot: 'work', defaultOpen: true, limit: 15 },
    { id: 'recurring', label: 'Recurring', items: recurring, dot: 'new', defaultOpen: true, limit: 15 },
    { id: 'idle', label: 'Idle', items: idle, defaultOpen: true, limit: 25 },
    { id: 'completed', label: 'Completed', items: completed, defaultOpen: false, limit: 15 },
  ];
}

/** Persistent desktop workspace sidebar & mobile drawer. */
export function Side({
  screen,
  fresh,
  onFresh,
  sources,
  current,
  openFile,
  chats,
  over,
  close,
}: {
  /** The home start screen is showing. */
  fresh: boolean;
  screen: string;
  onFresh: () => void;
  sources: Source[];
  /** The file that fills the screen, if any. */
  current?: string;
  openFile: (file: FileView) => void;
  chats: ChatListProps;
  /** Covers the page on narrow screens. */
  over: boolean;
  close: () => void;
}) {
  const w = useWorkspace();
  const nav: FolderNav = chats.nav;
  const top = useRef<HTMLButtonElement>(null);
  const [groupOpen, setGroupOpen] = useState<Partial<Record<ChatBucket, boolean>>>(() => {
    try {
      return JSON.parse(localStorage.getItem(CHAT_GROUPS_KEY) || '{}') ?? {};
    } catch {
      return {};
    }
  });
  useEffect(() => {
    if (over) top.current?.focus({ preventScroll: true });
  }, [over]);
  const go = (act: () => void) => () => {
    if (over) close();
    act();
  };
  const toggleGroup = (id: ChatBucket, currentOpen: boolean) => {
    setGroupOpen((old) => {
      const next = { ...old, [id]: !currentOpen };
      localStorage.setItem(CHAT_GROUPS_KEY, JSON.stringify(next));
      return next;
    });
  };

  const threads = w.state?.threads ?? [];
  const pendingCount = (w.state?.approvals ?? []).filter((a) => a.status === 'pending').length;
  const activeOngoing = ongoing(threads).filter((t) => !t.follow?.paused).length;
  const activeTasks = threads.filter((t) => t.parent && (t.running || t.busy || t.copy)).length;
  const ongoingTotal = activeOngoing + activeTasks;

  const buckets = categorizeChats(threads, chats.hasDraft);
  const nonEmpty = buckets.filter((b) => b.items.length > 0);
  const hasCategories = nonEmpty.some((b) => b.id !== 'idle');

  const renderRow = (t: ChatThread) => (
    <ChatRow
      key={t.id}
      thread={t}
      draft={chats.hasDraft(t.id)}
      active={t.id === chats.active}
      onOpen={(id) => go(() => chats.onOpen(id))()}
      onRename={chats.onRename}
      onArchive={chats.onArchive}
      onDelete={chats.onDelete}
    />
  );

  return (
    <>
      {over && <button type="button" aria-label="Close sidebar" className="fixed inset-0 z-30 bg-scrim" onClick={close} />}
      <aside
        id="side"
        aria-label="Workspace navigation"
        className={
          over
            ? 'fixed inset-y-0 left-0 z-40 flex w-[min(19.5rem,86vw)] flex-col border-r border-line bg-bar pt-safe pb-safe shadow-2xl shadow-shade'
            : 'flex w-64 shrink-0 flex-col border-r border-line bg-bar pt-safe'
        }
        onKeyDown={(e) => {
          if (e.key === 'Escape' && over) close();
        }}
      >
        {/* Brand bar */}
        <div className="flex h-13 shrink-0 items-center gap-2 px-3">
          <button
            type="button"
            className="flex min-w-0 flex-1 items-center gap-2 rounded-lg px-1 py-1 text-left font-semibold tracking-tight text-strong hover:text-ink"
            onClick={go(onFresh)}
          >
            <Wind size={18} className="shrink-0 text-primary" />
            <span className="truncate">{w.state?.companion_name || 'Breeze'}</span>
          </button>
          <button
            type="button"
            aria-label="Search chats, notes and files"
            title={mac ? 'Search (⌘K)' : 'Search (Ctrl K)'}
            className="grid size-8 shrink-0 place-items-center rounded-lg text-dim hover:bg-hover hover:text-ink"
            onClick={go(() => {
              window.location.hash = 'search';
            })}
          >
            <Search size={15} />
          </button>
          <button
            type="button"
            aria-label={over ? 'Close sidebar' : 'Hide sidebar'}
            title={over ? 'Close' : mac ? 'Hide sidebar (⌘B)' : 'Hide sidebar (Ctrl B)'}
            className="grid size-8 shrink-0 place-items-center rounded-lg text-dim hover:bg-hover hover:text-ink"
            onClick={close}
          >
            {over ? <X size={16} /> : <PanelLeftClose size={15} />}
          </button>
        </div>

        {/* Scrollable body */}
        <nav aria-label="Folders and chats" className="min-h-0 flex-1 space-y-4 overflow-y-auto px-2.5 pb-3">
          <div className="space-y-1">
            <button
              ref={top}
              type="button"
              aria-current={fresh ? 'page' : undefined}
              className={
                'flex min-h-10 w-full items-center gap-2.5 rounded-xl border px-3 text-sm font-medium transition-colors lg:min-h-9 ' +
                (fresh
                  ? 'border-edge bg-surface text-strong shadow-xs'
                  : 'border-line bg-surface/60 text-ink hover:border-edge hover:bg-surface')
              }
              onClick={go(onFresh)}
            >
              <SquarePen size={15} className="shrink-0 text-primary" />
              <span className="flex-1 text-left">New chat</span>
              <span className="hidden rounded border border-line px-1.5 py-0.5 text-[10px] font-normal text-faint lg:inline">
                {mac ? '⌘⇧O' : 'Ctrl⇧O'}
              </span>
            </button>

            <div className="space-y-0.5 pt-1">
              <button
                type="button"
                aria-current={screen === 'today' ? 'page' : undefined}
                className={navRow + (screen === 'today' ? ' bg-active font-medium text-strong' : '')}
                onClick={go(() => nav.section('today'))}
              >
                <Sunrise size={15} className="shrink-0 text-dim" />
                <span className="flex-1 text-left">Today</span>
                {pendingCount > 0 && (
                  <span className="rounded-full bg-primary/15 px-1.5 py-0.5 text-[11px] font-semibold tabular-nums text-accent">
                    {pendingCount}
                  </span>
                )}
              </button>
              <button
                type="button"
                aria-current={screen === 'ongoing' ? 'page' : undefined}
                className={navRow + (screen === 'ongoing' ? ' bg-active font-medium text-strong' : '')}
                onClick={go(() => nav.section('ongoing'))}
              >
                <Repeat size={15} className="shrink-0 text-dim" />
                <span className="flex-1 text-left">Ongoing</span>
                {ongoingTotal > 0 && (
                  <span className="flex items-center gap-1.5 text-xs tabular-nums text-dim">
                    <StatusDot is={activeTasks > 0 ? 'work' : 'new'} />
                    {ongoingTotal}
                  </span>
                )}
              </button>
            </div>
          </div>

          <Explorer nav={nav} sources={sources} current={current} openFile={openFile} go={go} />

          {nonEmpty.length > 0 && (
            <section aria-label="Chats">
              <div className="mb-1 px-2.5 text-[11px] font-semibold tracking-wider text-faint uppercase">Chats</div>
              {!hasCategories ? (
                <div className="space-y-0.5">{nonEmpty[0].items.slice(0, 25).map(renderRow)}</div>
              ) : (
                <div className="space-y-1.5">
                  {nonEmpty.map((bucket) => {
                    const containsActive = bucket.items.some((t) => t.id === chats.active);
                    const open = groupOpen[bucket.id] ?? (bucket.defaultOpen || containsActive);
                    return (
                      <div key={bucket.id}>
                        <button
                          type="button"
                          aria-expanded={open}
                          className="flex h-7 w-full items-center gap-1.5 rounded-md px-2 text-xs font-medium text-dim transition-colors hover:bg-hover hover:text-ink"
                          onClick={() => toggleGroup(bucket.id, open)}
                        >
                          <ChevronRight
                            size={12}
                            className={'shrink-0 text-faint transition-transform ' + (open ? 'rotate-90' : '')}
                          />
                          {bucket.dot && <i className="status" data-is={bucket.dot} aria-hidden="true" />}
                          <span className="min-w-0 flex-1 truncate text-left">{bucket.label}</span>
                          <span className="shrink-0 text-[11px] tabular-nums text-faint">{bucket.items.length}</span>
                        </button>
                        {open && <div className="mt-0.5 space-y-0.5">{bucket.items.slice(0, bucket.limit).map(renderRow)}</div>}
                      </div>
                    );
                  })}
                </div>
              )}
            </section>
          )}
        </nav>

        {/* Pinned footer */}
        <div className="flex shrink-0 items-center justify-between border-t border-line px-2 py-2">
          <ChatArchives className={footerBtn} onRestored={(id) => go(() => chats.onOpen(id))()} onDelete={chats.onDelete} />
          <button
            type="button"
            aria-current={screen === 'settings' ? 'page' : undefined}
            className={footerBtn + (screen === 'settings' ? ' bg-active text-strong' : '')}
            onClick={go(() => nav.section('settings'))}
          >
            <Settings size={14} />
            Settings
          </button>
        </div>
      </aside>
    </>
  );
}
