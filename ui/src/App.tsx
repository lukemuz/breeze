import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Library, Sunrise, MessageSquare, Settings } from 'lucide-react';
import { BackgroundWork } from './components/BackgroundWork';
import { coalesceRefresh } from './lib/refresh';
import { QuickNote } from './components/QuickNote';
import { ConversationSearch } from './components/ConversationSearch';
import { ChatHeader } from './components/ChatHeader';
import { ChatDrawer, ChatList } from './components/ChatList';
import { Agenda } from './components/Agenda';
import { NotifyPrompt } from './components/Notifications';
import {
  BreezeClient,
  MAIN_SESSION,
  type ArtifactMeta,
  type AttachmentInput,
  type BreezeState,
  type ModelChoice,
  type WireEvent,
} from './lib/api';
import type { Connection } from './lib/connection';
import { errorMessage } from './lib/format';
import { openedPath, renewPush } from './lib/push';
import { chatTitle } from './lib/notes';
import { ChatView } from './views/ChatView';
import { TodayView, type TodayActions } from './views/TodayView';
import { OngoingView } from './views/OngoingView';
import { ArtifactPanel } from './components/ArtifactPanel';
import { isWide, useWide } from './lib/screen';
import { ArtifactsView } from './views/ArtifactsView';
import { SettingsView } from './views/SettingsView';

import { NotesView } from './views/NotesView';
import { WorkspaceContext, useNotebook } from './lib/workspace';

import { ProjectsView } from './views/ProjectsView';
type Tab = 'tasks' | 'projects' | 'notes' | 'chat' | 'today' | 'ongoing' | 'artifacts' | 'settings';

const LAST_CHAT = 'breeze.chat';
const ACTIVITY = ['pointerdown', 'pointermove', 'keydown', 'wheel', 'touchmove', 'focus'] as const;

export default function App({ connection, setConnection }: { connection: Connection; setConnection: (c: Connection) => void }) {
  const client = useMemo(() => new BreezeClient(connection.url, connection.token), [connection]);

  const wide = useWide();
  const [tab, setTab] = useState<Tab>('chat');
  const [shelf, setShelf] = useState<Tab>('notes');
  const inLibrary = tab !== 'chat' && tab !== 'today' && tab !== 'settings';
  useEffect(() => {
    if (inLibrary) setShelf(tab);
  }, [tab, inLibrary]);
  const [decision, setDecision] = useState<{ text: string; project?: string } | null>(null);
  const [selection, setSelection] = useState({ id: '' });
  const [connectionRevision, setConnectionRevision] = useState(0);
  const [composers, setComposers] = useState<Record<string, string>>({});
  const [session, setSession] = useState(() => localStorage.getItem(LAST_CHAT) || MAIN_SESSION);
  const [drawer, setDrawer] = useState(false);
  const activeSession = useRef(session);
  const dirty = useRef(false);
  const snapshot = useRef(0);
  const [state, setState] = useState<BreezeState | null>(null);
  const [wsConnected, setWsConnected] = useState(false);
  const [connError, setConnError] = useState<{ message: string; unauthorized: boolean } | null>(null);
  const [toast, setToast] = useState('');
  // When someone last did something here, to the nearest few seconds.
  const [here, setHereAt] = useState(() => Date.now());
  const setHere = useCallback((at: number) => setHereAt((old) => (at - old > 5000 ? at : old)), []);

  const [draft, setDraft] = useState('');
  const [activity, setActivity] = useState('');
  const [busy, setBusy] = useState(false);
  const [busySince, setBusySince] = useState<number | null>(null);
  const [elapsedSec, setElapsedSec] = useState(0);
  const [approvalBusy, setApprovalBusy] = useState(false);

  // Counts the changes to each artifact, so that an open one shows them.
  const [artifactRevs, setArtifactRevs] = useState<Record<string, number>>({});
  const artifactChanged = useCallback((slug: string) => setArtifactRevs((all) => ({ ...all, [slug]: (all[slug] ?? 0) + 1 })), []);
  const [libraryArtifact, setLibraryArtifact] = useState('');
  // The artifact last opened in a chat. On a phone, going back to the chat
  // hides it, and the next message can still be about it.
  const [panel, setPanel] = useState<{ chat: string; slug: string; shown: boolean } | null>(null);

  const showToast = useCallback((msg: string) => {
    setToast(msg);
    setTimeout(() => setToast((cur) => (cur === msg ? '' : cur)), 3500);
  }, []);

  const book = useNotebook(client, showToast);
  const openNote = (id: string) => {
    if (dirty.current && !window.confirm('Discard unsaved changes in the current note?')) return;
    setSelection({ id });
    setTab('notes');
  };
  const openChat = useCallback((id: string) => {
    setSession(id);
    setTab('chat');
  }, []);
  useEffect(() => localStorage.setItem(LAST_CHAT, session), [session]);
  // The remembered chat may be gone, or archived from another device.
  useEffect(() => {
    if (state?.session_id === session && state.threads && !state.threads.some((t) => t.id === session)) setSession(MAIN_SESSION);
  }, [state, session]);
  const schedule = useRef<() => void>(() => {});
  const refreshState = useCallback(() => schedule.current(), []);
  const loadState = useCallback(async () => {
    const seq = ++snapshot.current;
    try {
      const s = await client.getState(session);
      if (seq !== snapshot.current) return;
      setState(s);
      setConnError(null);
      setBusy(s.chat_busy);
      if (s.chat_busy) {
        setBusySince((prev) => prev ?? Date.now());
        setDraft(s.live_draft || '');
        setActivity(s.live_activity || '');
      } else {
        setBusySince(null);
        setDraft('');
        setActivity('');
      }
    } catch (err) {
      if (seq !== snapshot.current) return;
      const status = (err as { status?: number }).status;
      setConnError({ message: errorMessage(err, 'Unable to reach breezed'), unauthorized: status === 401 });
    }
  }, [client, session]);

  useEffect(() => {
    activeSession.current = session;
    const queue = coalesceRefresh(loadState);
    schedule.current = queue.request;
    setBusy(false);
    setBusySince(null);
    setDraft('');
    setActivity('');
    let closed = false;
    let ws: WebSocket | null = null;
    let retry: ReturnType<typeof setTimeout> | null = null;

    const endTurn = (keepDraft = false) => {
      setBusy(false);
      setBusySince(null);
      if (!keepDraft) setDraft('');
      setActivity('');
    };

    let lastSeq = 0;
    const onEvent = (msg: WireEvent) => {
      if (closed) return;
      if (msg.seq && lastSeq && msg.seq !== lastSeq + 1) {
        refreshState();
        void book.reload();
      }
      if (msg.seq) lastSeq = msg.seq;
      // Streaming events belong to a chat session. Events for
      // other sessions are not ours to render.
      const isChatEvent = ['token', 'tool_start', 'tool_end', 'turn_done', 'turn_error'].includes(msg.type);
      if (isChatEvent && msg.session_id !== session) return;
      switch (msg.type) {
        case 'notes_changed':
          void book.reload();
          break;
        case 'token':
          setBusy(true);
          setBusySince((p) => p ?? Date.now());
          setActivity('');
          setDraft((p) => p + (msg.text ?? ''));
          break;
        case 'tool_start':
          setBusy(true);
          setBusySince((p) => p ?? Date.now());
          setActivity(msg.text || 'Working…');
          break;
        case 'tool_end':
          setActivity('');
          if (msg.tool_name?.startsWith('delegate_')) refreshState();
          break;
        case 'turn_done':
          // Keep the draft in place until the saved reply replaces it. Removing
          // a long stream first can clamp a reader's scroll position.
          endTurn(true);
          refreshState();
          break;
        case 'turn_error':
          endTurn();
          if (msg.text) showToast(msg.text);
          refreshState();
          break;
        case 'artifact_updated':
          if (msg.detail) artifactChanged(msg.detail);
          // It opens by itself only next to the chat that made it. A phone
          // shows a card instead of covering the reply.
          if (msg.detail && msg.session_id === session) {
            const slug = msg.detail;
            setPanel((p) => ({ chat: session, slug, shown: isWide() || (p?.shown === true && p.chat === session) }));
          } else if (msg.text) showToast(`Updated ${msg.text}`);
          refreshState();
          break;
        case 'state_changed':
          refreshState();
          break;
        case 'approval':
        case 'job':
          refreshState();
          break;
      }
    };

    // Stay connected only while on screen. Breeze sends notifications when
    // nobody is looking, and phones silently drop connections in the background.
    const connect = () => {
      if (closed || document.hidden) return;
      try {
        ws = new WebSocket(client.wsUrl());
      } catch {
        retry = setTimeout(connect, 2500);
        return;
      }
      const socket = ws;
      ws.onopen = () => {
        if (closed) return;
        lastSeq = 0;
        setWsConnected(true);
        refreshState();
        void book.reload();
      };
      ws.onmessage = (ev) => {
        try {
          onEvent(JSON.parse(String(ev.data)) as WireEvent);
        } catch {
          // ignore malformed frames
        }
      };
      ws.onclose = () => {
        if (closed || ws !== socket) return;
        setWsConnected(false);
        retry = setTimeout(connect, 2500);
      };
      ws.onerror = () => socket.close();
    };
    // Tells Breeze someone is here, so it does not also send a notification.
    let told = 0;
    const onActivity = () => {
      setHere(Date.now());
      if (Date.now() - told < 30000 || ws?.readyState !== WebSocket.OPEN) return;
      told = Date.now();
      ws.send('here');
    };
    for (const type of ACTIVITY) window.addEventListener(type, onActivity, { passive: true });
    const onVisibility = () => {
      if (!document.hidden) setHere(Date.now());
      if (retry) clearTimeout(retry);
      const old = ws;
      ws = null;
      old?.close();
      connect();
    };
    document.addEventListener('visibilitychange', onVisibility);

    refreshState();
    connect();
    const poll = setInterval(() => {
      if (!document.hidden && ws?.readyState !== WebSocket.OPEN) {
        refreshState();
        void book.reload();
      }
    }, 5000);
    return () => {
      closed = true;
      queue.close();
      snapshot.current++;
      clearInterval(poll);
      if (retry) clearTimeout(retry);
      for (const type of ACTIVITY) window.removeEventListener(type, onActivity);
      document.removeEventListener('visibilitychange', onVisibility);
      ws?.close();
    };
  }, [client, loadState, refreshState, showToast, session, book.reload, artifactChanged]);

  useEffect(() => {
    if (!busySince) {
      setElapsedSec(0);
      return;
    }
    const id = setInterval(() => setElapsedSec(Math.floor((Date.now() - busySince) / 1000)), 500);
    return () => clearInterval(id);
  }, [busySince]);

  const attempt = useCallback(
    async (fn: () => Promise<unknown>, success?: string, after?: () => void): Promise<boolean> => {
      try {
        await fn();
        if (success) showToast(success);
        after?.();
        refreshState();
        return true;
      } catch (err) {
        showToast(errorMessage(err, 'Something went wrong'));
        return false;
      }
    },
    [refreshState, showToast],
  );

  // Notifications lead to /?chat=<id> or /?view=today.
  const openPath = useCallback(
    (path: string) => {
      const params = new URL(path, window.location.origin).searchParams;
      const chat = params.get('chat');
      if (chat) openChat(chat);
      else if (params.get('view') === 'today') setTab('today');
    },
    [openChat],
  );
  useEffect(() => {
    if (window.location.search) {
      openPath(window.location.search);
      history.replaceState(null, '', window.location.pathname);
    }
    const look = async () => {
      if (document.hidden) return;
      const path = await openedPath();
      if (path) openPath(path);
    };
    void look();
    document.addEventListener('visibilitychange', look);
    navigator.serviceWorker?.addEventListener('message', look);
    return () => {
      document.removeEventListener('visibilitychange', look);
      navigator.serviceWorker?.removeEventListener('message', look);
    };
  }, [openPath]);
  useEffect(() => {
    renewPush(client).catch(() => {});
  }, [client]);

  const sendChat = useCallback(
    async (text: string, target = session, tools: string[] = [], attachments: AttachmentInput[] = [], artifact?: string) => {
      setBusy(true);
      setBusySince(Date.now());
      setDraft('');
      setActivity('Thinking…');
      try {
        await client.sendChat(text, target, tools, attachments, artifact);
        refreshState();
        return true;
      } catch (err) {
        showToast(errorMessage(err, 'Send failed'));
        if (activeSession.current === target) {
          setBusy(false);
          setBusySince(null);
          setActivity('');
        }
        refreshState();
        return false;
      }
    },
    [client, refreshState, showToast, session],
  );

  // Retrying and editing both answer again from a message already in the chat.
  const redo = async (action: () => Promise<unknown>) => {
    setBusy(true);
    setBusySince(Date.now());
    setDraft('');
    setActivity('Thinking…');
    const ok = await attempt(action);
    if (!ok && activeSession.current === session) {
      setBusy(false);
      setBusySince(null);
      setActivity('');
    }
    return ok;
  };

  const threads = state?.threads ?? [];
  const unread = threads.filter((t) => t.unread).length;
  // A chat counts as read once it is on screen and someone is there.
  const reading = tab === 'chat' && state?.session_id === session && !!threads.find((t) => t.id === session)?.unread;
  useEffect(() => {
    if (!reading || document.hidden || Date.now() - here > 120000) return;
    client.follow(session, 'read').then(refreshState, () => {});
  }, [reading, here, client, session, refreshState]);
  useEffect(() => {
    if (state) void navigator.setAppBadge?.(unread).catch(() => {});
  }, [unread, !state]);
  const newChat = async () => {
    const unused = threads.find((t) => t.empty && !composers[t.id]);
    if (unused) {
      openChat(unused.id);
      return unused.id;
    }
    try {
      const { thread } = await client.createThread();
      openChat(thread.id);
      return thread.id;
    } catch (err) {
      showToast(errorMessage(err, 'Could not start a new chat'));
    }
  };

  const archiveChat = async (id: string) => {
    if (!(await attempt(() => client.archiveThread(id), 'Chat archived'))) return;
    setComposers(({ [id]: _, ...rest }) => rest);
    if (id === session && id !== MAIN_SESSION) await newChat();
  };

  const discuss = async (n: { id: string; title: string }) => {
    try {
      const { thread } = await client.createThread(n.title, [n.id]);
      openChat(thread.id);
    } catch (err) {
      showToast(errorMessage(err, 'Could not start a chat about this note'));
    }
  };

  const resolveApproval = async (id: string, approved: boolean, edit?: string, always?: boolean) => {
    setApprovalBusy(true);
    await attempt(() => client.resolveApproval(id, approved, edit, always), always ? 'Allowed in this chat' : approved ? 'Approved' : 'Declined');
    setApprovalBusy(false);
  };

  const openArtifact = (slug: string) => {
    if (tab === 'chat') return setPanel({ chat: session, slug, shown: true });
    setLibraryArtifact(slug);
    setTab('artifacts');
  };
  // Back to the chat that made it, or a new one.
  const discussArtifact = async ({ slug, chat }: ArtifactMeta) => {
    const known = threads.some((t) => t.id === chat) ? chat : undefined;
    if (known) openChat(known);
    const id = known ?? (await newChat());
    if (id) setPanel({ chat: id, slug, shown: isWide() });
  };
  const artifactEdited = (slug: string) => {
    artifactChanged(slug);
    refreshState();
  };

  const todayActions: TodayActions = {
    resolveApproval,
    cancelJob: (id) => void attempt(() => client.cancelJob(id), 'Job canceled'),
  };

  const refreshArtifact = (slug: string) =>
    void attempt(async () => {
      const { session_id } = await client.refreshArtifact(slug);
      openChat(session_id);
      setPanel({ chat: session_id, slug, shown: isWide() });
    });

  const applyConnection = (url: string, token: string) => {
    const clean = url.trim().replace(/\/+$/, '') || 'http://127.0.0.1:8787';
    if (dirty.current && !window.confirm('Discard your unsaved note to switch connections?')) return;
    dirty.current = false;
    snapshot.current++;
    setState(null);
    setComposers({});
    setSession(MAIN_SESSION);
    setSelection({ id: '' });
    setDecision(null);
    setShelf('notes');
    setConnectionRevision((n) => n + 1);
    setDraft('');
    setActivity('');
    setLibraryArtifact('');
    setPanel(null);
    setConnection({ url: clean, token: token.trim() });
    showToast(`Connecting to ${clean}`);
  };

  const pendingApprovals = (state?.approvals ?? []).filter((a) => a.status === 'pending');
  const chatApprovals = pendingApprovals.filter((a) => !a.session_id || a.session_id === session);
  const artifacts = state?.artifacts ?? [];
  const inPanel = panel?.chat === session ? artifacts.find((a) => a.slug === panel.slug) : undefined;
  const panelShown = !!inPanel && !!panel?.shown;
  const attention = pendingApprovals.length;

  const libraryTabs: { id: Tab; label: string }[] = [
    { id: 'notes', label: 'Notes' },
    { id: 'tasks', label: 'Tasks' },
    { id: 'ongoing', label: 'Ongoing' },
    { id: 'projects', label: 'Projects' },
  ];
  if (artifacts.length || tab === 'artifacts') libraryTabs.push({ id: 'artifacts', label: 'Artifacts' });
  const chats = {
    threads,
    active: session,
    onOpen: openChat,
    onNew: () => void newChat(),
    onRename: (id: string, title: string) => attempt(() => client.renameThread(id, title)),
    onArchive: (id: string) => void archiveChat(id),
    onOngoing: () => setTab('ongoing'),
  };

  const navItems = [
    { id: 'chat', label: 'Chat', icon: MessageSquare },
    { id: 'today', label: 'Today', icon: Sunrise },
    { id: 'library', label: 'Library', icon: Library },
  ] as const;

  return (
    <WorkspaceContext.Provider
      value={{
        ...book,
        state,
        openNote,
        openArtifact,
        decision: (text) => {
          setDecision({ text });
          setTab('projects');
        },
        openChat,
        refresh: refreshState,
        settings: () => setTab('settings'),
        showVersion: (message) => void attempt(() => client.showVersion(session, message)),
        discuss: (n) => void discuss(n),
      }}
    >
      <div className="flex h-full w-full bg-page text-ink">
        <div className="status-strip" />
        <div className="flex min-w-0 flex-1 flex-col pt-safe">
          <header className="grid grid-cols-[1fr_auto_1fr] items-center gap-1 border-b border-line bg-bar px-3 py-1 sm:px-6 sm:py-2.5">
            <div className="flex items-center gap-2.5 overflow-hidden">
              <BackgroundWork state={state} cancelJob={todayActions.cancelJob} />
              <span className="hidden truncate font-semibold sm:inline">{state?.companion_name || 'Breeze'}</span>
            </div>
            <nav className="flex gap-1" aria-label="Main">
              {navItems.map(({ id, label, icon: Icon }) => {
                const active = id === 'library' ? inLibrary : tab === id;
                return (
                  <button
                    key={id}
                    aria-current={active ? 'page' : undefined}
                    onClick={() => setTab(id === 'library' ? shelf : id)}
                    className={
                      'inline-flex items-center gap-2 rounded-xl px-2 py-2 text-sm font-medium transition sm:px-4 ' +
                      (active ? 'bg-active text-strong' : 'text-dim hover:bg-hover hover:text-ink')
                    }
                  >
                    <Icon className={'hidden size-4 sm:block ' + (active ? 'text-strong' : '')} />
                    {label}
                    {id === 'chat' && !active && unread > 0 && (
                      <span className="size-1.5 rounded-full bg-news" title={`${unread} unread`}>
                        <span className="sr-only">{unread} unread</span>
                      </span>
                    )}
                    {id === 'today' && attention > 0 && (
                      <span className="size-1.5 rounded-full bg-primary" title={`${attention} pending decisions`}>
                        <span className="sr-only">{attention} pending decisions</span>
                      </span>
                    )}
                  </button>
                );
              })}
            </nav>
            <div className="flex min-w-0 items-center justify-end sm:gap-2">
              <span className="hidden truncate text-xs text-faint md:inline">
                {!wsConnected ? 'Reconnecting…' : state?.settings.provider === 'mock' ? 'Demo mode' : ''}
              </span>
              <QuickNote key={connectionRevision} />
              <button
                aria-label="Settings"
                title="Settings"
                onClick={() => setTab('settings')}
                className={'relative rounded-lg p-2 hover:bg-hover ' + (tab === 'settings' ? 'text-ink' : 'text-dim')}
              >
                <Settings size={17} />
                {!wsConnected && <span className="absolute right-1 top-1 size-2 rounded-full bg-primary" />}
              </button>
            </div>
          </header>
          <ConversationSearch key={connectionRevision} openThread={openChat} />
          {inLibrary && (
            <nav
              aria-label="Library"
              className="flex shrink-0 justify-start overflow-x-auto sm:gap-1 border-b border-line px-2 py-2 sm:justify-center"
            >
              {libraryTabs.map(({ id, label }) => (
                <button
                  key={id}
                  onClick={() => {
                    if (id === 'artifacts') setLibraryArtifact('');
                    setTab(id);
                  }}
                  aria-current={tab === id ? 'page' : undefined}
                  className={
                    'rounded-lg px-2.5 py-1.5 text-sm sm:px-3 font-medium transition ' +
                    (tab === id ? 'bg-active text-strong' : 'text-dim hover:bg-hover')
                  }
                >
                  {label}
                </button>
              ))}
            </nav>
          )}
          {connError && (
            <div className="flex items-center justify-between gap-3 border-b border-danger/30 bg-danger/10 px-4 py-2 text-xs text-danger">
              <span>
                {connError.unauthorized
                  ? 'This device is signed out.'
                  : `Can't reach ${connection.url}: ${connError.message}`}
              </span>
              <button
                type="button"
                onClick={() => (connError.unauthorized ? setConnection({ ...connection, token: '' }) : setTab('settings'))}
                className="shrink-0 rounded-lg border border-danger/30 px-2.5 py-1 text-xs font-medium hover:bg-danger/20"
              >
                {connError.unauthorized ? 'Sign in' : 'Connection'}
              </button>
            </div>
          )}

          <NotifyPrompt client={client} />

          {toast && (
            <div className="pointer-events-none fixed right-5 top-[calc(env(safe-area-inset-top)+1.25rem)] z-50 max-w-sm rounded-xl border border-edge bg-raised px-3.5 py-2 text-xs font-medium text-ink shadow-xl shadow-shade">
              {toast}
            </div>
          )}

          <div className={tab === 'notes' ? 'flex min-h-0 flex-1' : 'hidden'}>
            <NotesView key={connectionRevision} selection={selection} dirty={dirty} />
          </div>
          {tab === 'chat' && (
            <div className="flex min-h-0 flex-1">
              <aside className={'hidden w-64 shrink-0 flex-col border-r border-line bg-bar ' + (panelShown ? 'xl:flex' : 'lg:flex')}>
                <ChatList key={connectionRevision} {...chats} />
              </aside>
              <div className="flex min-w-0 flex-1 flex-col" inert={panelShown && !wide}>
                <ChatHeader
                  chat={session}
                  title={chatTitle(threads.find((t) => t.id === session))}
                  news={threads.some((t) => t.id !== session && (t.unread || t.asking))}
                  follow={state?.session_id === session ? state.chat_follow : undefined}
                  asking={chatApprovals.length > 0}
                  narrow={panelShown}
                  onChats={() => setDrawer(true)}
                  onNew={() => void newChat()}
                />
                <ChatDrawer key={connectionRevision} open={drawer} onClose={() => setDrawer(false)} {...chats} />
                <ChatView
                  key={[connectionRevision, session, state?.settings.provider].join('/')}
                  composer={composers[session] ?? ''}
                  setComposer={(text) => setComposers((all) => ({ ...all, [session]: text }))}
                  messages={state?.session_id === session ? state.messages : []}
                  busy={busy}
                  draft={state?.session_id === session ? draft : ''}
                  activity={state?.session_id === session ? activity : ''}
                  elapsedSec={elapsedSec}
                  approvals={chatApprovals}
                  approvalBusy={approvalBusy}
                  artifact={inPanel?.title}
                  openArtifact={panelShown ? inPanel.slug : undefined}
                  notes={state?.session_id === session ? (state.chat_notes ?? []) : []}
                  onNotes={(ids) => void attempt(() => client.setChatNotes(session, ids))}
                  onSend={(text, tools, attachments) => sendChat(text, session, tools, attachments, inPanel?.slug)}
                  onRetry={(tools, model) => void redo(() => client.retryChat(session, tools, model, inPanel?.slug))}
                  onEdit={(id, text, tools) => redo(() => client.editChat(session, id, text, tools, inPanel?.slug))}
                  onModel={(model) => void attempt(() => client.setChatModel(session, model))}
                  onStop={() => void attempt(() => client.cancelChat(session), 'Stopped')}
                  onCancelJob={todayActions.cancelJob}
                  onResolveApproval={resolveApproval}
                  onOpenToday={() => setTab('today')}
                />
              </div>
              {panelShown && (
                <ArtifactPanel
                  artifact={inPanel}
                  rev={artifactRevs[inPanel.slug] ?? 0}
                  onRefresh={() => refreshArtifact(inPanel.slug)}
                  onChanged={() => artifactEdited(inPanel.slug)}
                  onClose={() => setPanel(wide ? null : { ...panel, shown: false })}
                />
              )}
            </div>
          )}

          <div className={tab === 'projects' ? 'flex min-h-0 flex-1' : 'hidden'}>
            <ProjectsView key={connectionRevision} active={tab === 'projects'} decision={decision} clear={() => setDecision(null)} />
          </div>
          {tab === 'today' && <TodayView offline={!!connError} state={state} actions={todayActions} approvalBusy={approvalBusy} />}

          {tab === 'ongoing' && (
            <OngoingView
              onRunWorker={(worker, prompt, workDir) => attempt(() => client.runWorker(worker, prompt, workDir), `Started ${worker}`)}
              onCancelJob={todayActions.cancelJob}
            />
          )}

          {tab === 'tasks' && <Agenda />}
          {tab === 'artifacts' && (
            <ArtifactsView
              artifacts={artifacts}
              open={libraryArtifact}
              rev={artifactRevs[libraryArtifact] ?? 0}
              onOpen={setLibraryArtifact}
              onDiscuss={(a) => void discussArtifact(a)}
              onRefresh={refreshArtifact}
              onChanged={artifactEdited}
            />
          )}

          {tab === 'settings' && (
            <SettingsView
              state={state}
              connection={connection}
              save={(payload, message = 'Saved') => attempt(() => client.updateSettings(payload), message)}
              applyConnection={applyConnection}
            />
          )}
        </div>
      </div>
    </WorkspaceContext.Provider>
  );
}
