import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Library, Sunrise, MessageSquare, PanelLeft, Settings, SquarePen } from 'lucide-react';
import { BackgroundWork } from './components/BackgroundWork';
import { coalesceRefresh } from './lib/refresh';
import { QuickNote } from './components/QuickNote';
import { ConversationSearch } from './components/ConversationSearch';
import { ChatDrawer, ChatList } from './components/ChatList';
import { Agenda } from './components/Agenda';
import { NotifyPrompt } from './components/Notifications';
import {
  BreezeClient,
  MAIN_SESSION,
  type AttachmentInput,
  type BreezeState,
  type GoalCreate,
  type ModelChoice,
  type WireEvent,
} from './lib/api';
import type { Connection } from './lib/connection';
import { errorMessage } from './lib/format';
import { openedPath, renewPush } from './lib/push';
import { chatTitle } from './lib/notes';
import { ChatView } from './views/ChatView';
import { TodayView, type TodayActions } from './views/TodayView';
import { GoalsView } from './views/GoalsView';
import { ArtifactsView } from './views/ArtifactsView';
import { SettingsView } from './views/SettingsView';

import { NotesView } from './views/NotesView';
import { WorkspaceContext, useNotebook } from './lib/workspace';

import { ProjectsView } from './views/ProjectsView';
type Tab = 'tasks' | 'projects' | 'notes' | 'chat' | 'today' | 'goals' | 'artifacts' | 'settings';

const LAST_CHAT = 'breeze.chat';

export default function App({ connection, setConnection }: { connection: Connection; setConnection: (c: Connection) => void }) {
  const client = useMemo(() => new BreezeClient(connection.url, connection.token), [connection]);

  const [tab, setTab] = useState<Tab>('chat');
  const [shelf, setShelf] = useState<Tab>('notes');
  const inLibrary = tab !== 'chat' && tab !== 'today' && tab !== 'settings';
  useEffect(() => {
    if (inLibrary) setShelf(tab);
  }, [tab, inLibrary]);
  const [seed, setSeed] = useState<GoalCreate | null>(null);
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

  const [draft, setDraft] = useState('');
  const [activity, setActivity] = useState('');
  const [busy, setBusy] = useState(false);
  const [busySince, setBusySince] = useState<number | null>(null);
  const [elapsedSec, setElapsedSec] = useState(0);
  const [approvalBusy, setApprovalBusy] = useState(false);

  const [selectedSlug, setSelectedSlug] = useState('');
  const [artifactRev, setArtifactRev] = useState(1);
  const [selectedGoalId, setSelectedGoalId] = useState<string | null>(null);
  const [goalsVersion, setGoalsVersion] = useState(0);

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
      setSelectedSlug((cur) =>
        s.artifacts.some((a) => a.slug === cur) ? cur : (s.artifacts.find((a) => a.pinned)?.slug ?? s.artifacts[0]?.slug ?? ''),
      );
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
        setGoalsVersion((n) => n + 1);
      }
      if (msg.seq) lastSeq = msg.seq;
      // Streaming events belong to a chat session. Goal runs never emit them,
      // and events for other sessions are not ours to render.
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
          setArtifactRev((n) => n + 1);
          if (msg.detail) setSelectedSlug(msg.detail);
          if (msg.text) showToast(`Updated ${msg.text}`);
          refreshState();
          break;
        case 'goal_run':
          setGoalsVersion((n) => n + 1);
          refreshState();
          break;
        case 'state_changed':
          if (msg.goal_id) setGoalsVersion((n) => n + 1);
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
        setGoalsVersion((n) => n + 1);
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
    const onVisibility = () => {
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
        setGoalsVersion((n) => n + 1);
      }
    }, 5000);
    return () => {
      closed = true;
      queue.close();
      snapshot.current++;
      clearInterval(poll);
      if (retry) clearTimeout(retry);
      document.removeEventListener('visibilitychange', onVisibility);
      ws?.close();
    };
  }, [client, loadState, refreshState, showToast, session, book.reload]);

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

  // Notifications lead to /?chat=<id>, /?goal=<id> or /?view=today.
  const openPath = useCallback(
    (path: string) => {
      const params = new URL(path, window.location.origin).searchParams;
      const chat = params.get('chat');
      const goal = params.get('goal');
      if (chat) openChat(chat);
      else if (goal) {
        setSelectedGoalId(goal);
        setTab('goals');
      } else if (params.get('view') === 'today') setTab('today');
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
    async (text: string, target = session, tools: string[] = [], attachments: AttachmentInput[] = []) => {
      setBusy(true);
      setBusySince(Date.now());
      setDraft('');
      setActivity('Thinking…');
      try {
        await client.sendChat(text, target, tools, attachments);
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
  const newChat = async () => {
    const unused = threads.find((t) => t.empty && !composers[t.id]);
    if (unused) return openChat(unused.id);
    try {
      const { thread } = await client.createThread();
      openChat(thread.id);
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

  const resolveApproval = async (id: string, approved: boolean, edit?: string) => {
    setApprovalBusy(true);
    await attempt(() => client.resolveApproval(id, approved, edit), approved ? 'Approved' : 'Denied');
    setApprovalBusy(false);
  };

  const openGoal = (id: string) => {
    setSeed(null);
    setSelectedGoalId(id);
    setTab('goals');
  };
  const openArtifact = (slug?: string) => {
    if (slug) {
      setSelectedSlug(slug);
      setArtifactRev((n) => n + 1);
    }
    setTab('artifacts');
  };

  const todayActions: TodayActions = {
    resolveApproval,
    answerGoal: (id, answer) => attempt(() => client.answerGoal(id, answer), 'Thanks, picking it back up'),
    cancelJob: (id) => void attempt(() => client.cancelJob(id), 'Job canceled'),
    openGoal,
  };

  const createGoal = async (g: GoalCreate): Promise<string | null> => {
    try {
      const res = await client.createGoal(g);
      showToast(g.daily_at ? 'Scheduled daily at ' + g.daily_at : 'Goal started. First check is running.');
      refreshState();
      return res.goal.id;
    } catch (err) {
      showToast(errorMessage(err, 'Could not create goal'));
      return null;
    }
  };

  const refreshArtifact = (slug: string) =>
    void attempt(
      () => client.refreshArtifact(slug),
      'Asked Breeze to refresh it',
      () => {
        openChat(MAIN_SESSION);
      },
    );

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
    setSelectedGoalId(null);
    setSeed(null);
    setDraft('');
    setActivity('');
    setSelectedSlug('');
    setConnection({ url: clean, token: token.trim() });
    showToast(`Connecting to ${clean}`);
  };

  const pendingApprovals = (state?.approvals ?? []).filter((a) => a.status === 'pending');
  const needsUser = (state?.goals ?? []).filter((g) => g.status === 'needs_user');
  const artifacts = state?.artifacts ?? [];
  const attention = pendingApprovals.length + needsUser.length + (state?.goals.filter((g) => g.status === 'waiting_approval').length || 0);

  const libraryTabs: { id: Tab; label: string }[] = [
    { id: 'notes', label: 'Notes' },
    { id: 'tasks', label: 'Tasks' },
    { id: 'goals', label: 'Goals' },
    { id: 'projects', label: 'Projects' },
  ];
  if (artifacts.length || tab === 'artifacts') libraryTabs.push({ id: 'artifacts', label: 'Dashboards' });
  const chats = {
    threads,
    active: session,
    onOpen: openChat,
    onNew: () => void newChat(),
    onRename: (id: string, title: string) => attempt(() => client.renameThread(id, title)),
    onArchive: (id: string) => void archiveChat(id),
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
        openGoal,
        refresh: refreshState,
        settings: () => setTab('settings'),
        showVersion: (message) => void attempt(() => client.showVersion(session, message)),
        discuss: (n) => void discuss(n),
        newGoal: (g) => {
          setSeed(g);
          setSelectedGoalId(null);
          setTab('goals');
        },
      }}
    >
      <div className="flex h-full w-full bg-[#0d0e11] text-zinc-100">
        <div className="flex min-w-0 flex-1 flex-col pt-safe">
          <header className="grid grid-cols-[1fr_auto_1fr] items-center gap-1 border-b border-white/[.065] bg-[#101216] px-3 py-3 sm:px-6">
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
                      (active ? 'bg-white/[.075] text-zinc-50' : 'text-zinc-400 hover:bg-white/5 hover:text-zinc-100')
                    }
                  >
                    <Icon className={'hidden size-4 sm:block ' + (active ? 'text-amber-300' : '')} />
                    {label}
                    {id === 'today' && attention > 0 && (
                      <span className="size-1.5 rounded-full bg-amber-400" title={`${attention} pending decisions`}>
                        <span className="sr-only">{attention} pending decisions</span>
                      </span>
                    )}
                  </button>
                );
              })}
            </nav>
            <div className="flex min-w-0 items-center justify-end sm:gap-2">
              <span className="hidden truncate text-xs text-zinc-500 md:inline">
                {!wsConnected ? 'Reconnecting…' : state?.settings.provider === 'mock' ? 'Demo mode' : ''}
              </span>
              <QuickNote key={connectionRevision} />
              <button
                aria-label="Settings"
                title="Settings"
                onClick={() => setTab('settings')}
                className={'relative rounded-lg p-2 hover:bg-white/5 ' + (tab === 'settings' ? 'text-amber-300' : 'text-zinc-400')}
              >
                <Settings size={17} />
                {!wsConnected && <span className="absolute right-1 top-1 size-2 rounded-full bg-amber-400" />}
              </button>
            </div>
          </header>
          <ConversationSearch key={connectionRevision} openThread={openChat} />
          {inLibrary && (
            <nav
              aria-label="Library"
              className="flex shrink-0 justify-start gap-1 overflow-x-auto border-b border-white/5 px-2 py-2 sm:justify-center"
            >
              {libraryTabs.map(({ id, label }) => (
                <button
                  key={id}
                  onClick={() => setTab(id)}
                  aria-current={tab === id ? 'page' : undefined}
                  className={
                    'rounded-lg px-3 py-1.5 text-xs font-medium transition ' +
                    (tab === id ? 'bg-amber-400/10 text-amber-200' : 'text-zinc-400 hover:bg-white/5')
                  }
                >
                  {label}
                </button>
              ))}
            </nav>
          )}
          {connError && (
            <div className="flex items-center justify-between gap-3 border-b border-rose-500/30 bg-rose-500/10 px-4 py-2 text-xs text-rose-200">
              <span>
                {connError.unauthorized
                  ? 'This device is signed out.'
                  : `Can't reach ${connection.url}: ${connError.message}`}
              </span>
              <button
                type="button"
                onClick={() => (connError.unauthorized ? setConnection({ ...connection, token: '' }) : setTab('settings'))}
                className="shrink-0 rounded-lg border border-rose-400/30 px-2.5 py-1 text-[11px] font-medium hover:bg-rose-500/20"
              >
                {connError.unauthorized ? 'Sign in' : 'Connection'}
              </button>
            </div>
          )}

          <NotifyPrompt client={client} />

          {toast && (
            <div className="pointer-events-none fixed right-5 top-5 z-50 max-w-sm rounded-xl border border-zinc-700/80 bg-zinc-900/95 px-3.5 py-2 text-xs font-medium text-zinc-100 shadow-xl backdrop-blur">
              {toast}
            </div>
          )}

          <div className={tab === 'notes' ? 'flex min-h-0 flex-1' : 'hidden'}>
            <NotesView key={connectionRevision} selection={selection} dirty={dirty} />
          </div>
          {tab === 'chat' && (
            <div className="flex min-h-0 flex-1">
              <aside className="hidden w-64 shrink-0 flex-col border-r border-white/[.065] bg-[#101216] lg:flex">
                <ChatList key={connectionRevision} {...chats} />
              </aside>
              <div className="flex min-w-0 flex-1 flex-col">
                <div className="flex items-center gap-1 px-2 pt-2 text-sm text-zinc-300 lg:hidden">
                  <button
                    type="button"
                    aria-label="Show chats"
                    className="flex min-h-10 min-w-0 items-center gap-2.5 rounded-lg px-2 hover:bg-white/5"
                    onClick={() => setDrawer(true)}
                  >
                    <PanelLeft size={18} className="shrink-0 text-zinc-400" />
                    <span className="truncate">{chatTitle(threads.find((t) => t.id === session))}</span>
                  </button>
                  <button
                    type="button"
                    aria-label="New chat"
                    title="New chat"
                    className="ml-auto rounded-lg p-2.5 text-zinc-400 hover:bg-white/5 hover:text-amber-300"
                    onClick={() => void newChat()}
                  >
                    <SquarePen size={18} />
                  </button>
                </div>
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
                  approvals={pendingApprovals.filter((a) => !a.session_id || a.session_id === session)}
                  approvalBusy={approvalBusy}
                  artifactRev={artifactRev}
                  notes={state?.session_id === session ? (state.chat_notes ?? []) : []}
                  onNotes={(ids) => void attempt(() => client.setChatNotes(session, ids))}
                  onSend={(text, tools, attachments) => sendChat(text, session, tools, attachments)}
                  onRetry={(tools, model) => void redo(() => client.retryChat(session, tools, model))}
                  onEdit={(id, text, tools) => redo(() => client.editChat(session, id, text, tools))}
                  onModel={(model) => void attempt(() => client.setChatModel(session, model))}
                  onStop={() => void attempt(() => client.cancelChat(session), 'Stopped')}
                  onCancelJob={todayActions.cancelJob}
                  onResolveApproval={resolveApproval}
                  onAnswerGoal={todayActions.answerGoal}
                  onOpenToday={() => setTab('today')}
                />
              </div>
            </div>
          )}

          <div className={tab === 'projects' ? 'flex min-h-0 flex-1' : 'hidden'}>
            <ProjectsView key={connectionRevision} active={tab === 'projects'} decision={decision} clear={() => setDecision(null)} />
          </div>
          {tab === 'today' && <TodayView offline={!!connError} state={state} actions={todayActions} approvalBusy={approvalBusy} />}

          {tab === 'goals' && (
            <GoalsView
              seed={seed}
              clearSeed={() => setSeed(null)}
              client={client}
              goals={state?.goals ?? []}
              workers={state?.workers ?? []}
              jobs={state?.jobs ?? []}
              workspaceRoot={state?.settings.workspace_root ?? ''}
              selectedId={selectedGoalId}
              onSelect={setSelectedGoalId}
              goalsVersion={goalsVersion}
              notify={showToast}
              onCreate={createGoal}
              onRunWorker={(worker, prompt, workDir) => attempt(() => client.runWorker(worker, prompt, workDir), `Started ${worker}`)}
              onCancelJob={todayActions.cancelJob}
            />
          )}

          {tab === 'tasks' && <Agenda />}
          {tab === 'artifacts' && (
            <ArtifactsView
              key={artifactRev}
              client={client}
              artifacts={artifacts}
              selectedSlug={selectedSlug}
              onSelect={setSelectedSlug}
              rev={artifactRev}
              chatBusy={session === MAIN_SESSION && busy}
              notify={showToast}
              refresh={() => {
                setArtifactRev((n) => n + 1);
                refreshState();
              }}
              onRefreshArtifact={refreshArtifact}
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
