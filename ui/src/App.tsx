import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Library, Sunrise, Eraser, MessageSquare, Plus, Search, Settings, Trash2 } from 'lucide-react';
import { BackgroundWork } from './components/BackgroundWork';
import { coalesceRefresh } from './lib/refresh';
import { QuickNote } from './components/QuickNote';
import { ConversationSearch } from './components/ConversationSearch';
import { ChatArchives } from './components/ChatArchives';
import { Agenda } from './components/Agenda';
import {
  BreezeClient,
  MAIN_SESSION,
  type AttachmentInput,
  type BreezeState,
  type GoalCreate,
  type ModelChoice,
  type WireEvent,
} from './lib/api';
import { type Connection, resolveConnection, saveConnection } from './lib/connection';
import { errorMessage } from './lib/format';
import { ChatView } from './views/ChatView';
import { TodayView, type TodayActions } from './views/TodayView';
import { GoalsView } from './views/GoalsView';
import { ArtifactsView } from './views/ArtifactsView';
import { SettingsView } from './views/SettingsView';

import { NotesView } from './views/NotesView';
import { WorkspaceContext, useNotebook } from './lib/workspace';

import { ProjectsView } from './views/ProjectsView';
type Tab = 'tasks' | 'projects' | 'notes' | 'chat' | 'today' | 'goals' | 'artifacts' | 'settings';

export default function App() {
  const [connection, setConnection] = useState<Connection>(resolveConnection);
  const client = useMemo(() => new BreezeClient(connection.url, connection.token), [connection]);

  const [tab, setTab] = useState<Tab>('chat');
  const [shelf, setShelf] = useState<Tab>('notes');
  const libraryTabs = [
    { id: 'notes', label: 'Notes' },
    { id: 'projects', label: 'Projects' },
    { id: 'goals', label: 'Goals' },
    { id: 'tasks', label: 'Tasks' },
    { id: 'artifacts', label: 'Dashboards' },
  ] as const;
  const inLibrary = libraryTabs.some((t) => t.id === tab);
  useEffect(() => {
    if (inLibrary) setShelf(tab);
  }, [tab, inLibrary]);
  const [seed, setSeed] = useState<GoalCreate | null>(null);
  const [decision, setDecision] = useState<{ text: string; project?: string } | null>(null);
  const [selection, setSelection] = useState({ id: '' });
  const [connectionRevision, setConnectionRevision] = useState(0);
  const [composers, setComposers] = useState<Record<string, string>>({});
  const [chatRevision, setChatRevision] = useState(0);
  const [chatThread, setChatThread] = useState(MAIN_SESSION);
  const [chatNote, setChatNote] = useState('');
  const session = chatNote ? 'note-' + chatNote : chatThread;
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
  useEffect(() => {
    if (chatNote && !book.problem && !book.notes.some((n) => n.id === chatNote && n.access === 'general')) setChatNote('');
  }, [book.notes, chatNote, book.problem]);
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
          setActivity(
            msg.tool_name?.startsWith('mcp_')
              ? 'Using an external tool…'
              : msg.tool_name === 'skill_read'
                ? 'Thinking…'
                : `Using ${msg.tool_name ?? 'a tool'}…`,
          );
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

    const connect = () => {
      if (closed) return;
      try {
        ws = new WebSocket(client.wsUrl());
      } catch {
        retry = setTimeout(connect, 2500);
        return;
      }
      ws.onopen = () => {
        if (closed) return;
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
        if (closed) return;
        setWsConnected(false);
        retry = setTimeout(connect, 2500);
      };
      ws.onerror = () => ws?.close();
    };

    refreshState();
    connect();
    const poll = setInterval(() => {
      if (!ws || ws.readyState !== WebSocket.OPEN) {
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

  // Support deep links from ntfy pushes (/?view=today or /?goal=<id>) and Tauri tray events.
  useEffect(() => {
    const params = new URLSearchParams(window.location.search);
    const goal = params.get('goal');
    const view = params.get('view');
    if (goal) {
      setSelectedGoalId(goal);
      setTab('goals');
    } else if (view === 'today') {
      setTab('today');
    }
    if (goal || view) {
      history.replaceState(null, '', window.location.pathname);
    }
    const tauri = (window as unknown as { __TAURI__?: { event?: { listen?: (ev: string, fn: (e: { payload: unknown }) => void) => Promise<() => void> } } }).__TAURI__;
    let unlisten: (() => void) | undefined;
    void tauri?.event?.listen?.('breeze:navigate', (e) => {
      if (e.payload === 'today') setTab('today');
      else if (e.payload === 'chat') setTab('chat');
    }).then((fn) => {
      unlisten = fn;
    });
    return () => {
      unlisten?.();
    };
  }, []);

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

  const retryChat = async (tools: string[], model?: ModelChoice) => {
    setBusy(true);
    setBusySince(Date.now());
    setDraft('');
    setActivity('Thinking…');
    if (!(await attempt(() => client.retryChat(session, tools, model))) && activeSession.current === session) {
      setBusy(false);
      setBusySince(null);
      setActivity('');
    }
  };

  const newThread = async () => {
    try {
      const res = await client.createThread();
      setChatNote('');
      setChatThread(res.thread.id);
      setTab('chat');
      refreshState();
    } catch (err) {
      showToast(errorMessage(err, 'Could not start a new chat'));
    }
  };

  const deleteThread = async (id: string) => {
    if (!window.confirm('Archive this thread to History and remove it from the switcher?')) return;
    if (await attempt(() => client.deleteThread(id), 'Thread archived')) {
      setComposers((all) => {
        const next = { ...all };
        delete next[id];
        return next;
      });
      if (chatThread === id) setChatThread(MAIN_SESSION);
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
        setChatNote('');
        setChatThread(MAIN_SESSION);
        setTab('chat');
      },
    );

  const applyConnection = (url: string, token: string) => {
    const clean = url.trim().replace(/\/+$/, '') || 'http://127.0.0.1:8787';
    if (dirty.current && !window.confirm('Discard your unsaved note to switch connections?')) return;
    dirty.current = false;
    snapshot.current++;
    setState(null);
    setComposers({});
    setChatNote('');
    setChatThread(MAIN_SESSION);
    setSelection({ id: '' });
    setDecision(null);
    setShelf('notes');
    setConnectionRevision((n) => n + 1);
    setSelectedGoalId(null);
    setSeed(null);
    setDraft('');
    setActivity('');
    setSelectedSlug('');
    saveConnection(clean, token);
    setConnection({ url: clean, token: token.trim(), managed: false });
    showToast(`Connecting to ${clean}`);
  };

  const pendingApprovals = (state?.approvals ?? []).filter((a) => a.status === 'pending');
  const needsUser = (state?.goals ?? []).filter((g) => g.status === 'needs_user');
  const artifacts = state?.artifacts ?? [];
  const attention = pendingApprovals.length + needsUser.length + (state?.goals.filter((g) => g.status === 'waiting_approval').length || 0);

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
          setDecision({ text, project: book.notes.find((n) => n.id === chatNote)?.project });
          setTab('projects');
        },
        openGoal,
        refresh: refreshState,
        settings: () => setTab('settings'),
        discuss: (n) => {
          setChatNote(n.id);
          setTab('chat');
        },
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
          <ConversationSearch key={connectionRevision} openThread={(id) => { setChatNote(''); setChatThread(id); setTab('chat'); }} />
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
                  ? 'Breeze needs its token. Open the link breezed printed at startup, or paste the token from ~/.breeze/token.'
                  : `Can't reach ${connection.url}: ${connError.message}`}
              </span>
              <button
                type="button"
                onClick={() => setTab('settings')}
                className="shrink-0 rounded-lg border border-rose-400/30 px-2.5 py-1 text-[11px] font-medium hover:bg-rose-500/20"
              >
                Connection
              </button>
            </div>
          )}

          {toast && (
            <div className="pointer-events-none fixed right-5 top-5 z-50 max-w-sm rounded-xl border border-zinc-700/80 bg-zinc-900/95 px-3.5 py-2 text-xs font-medium text-zinc-100 shadow-xl backdrop-blur">
              {toast}
            </div>
          )}

          <div className={tab === 'notes' ? 'flex min-h-0 flex-1' : 'hidden'}>
            <NotesView key={connectionRevision} selection={selection} dirty={dirty} />
          </div>
          {tab === 'chat' && (
            <div className="mx-auto flex w-full max-w-3xl flex-wrap items-center gap-2 px-4 pt-3 text-xs text-zinc-400">
              {chatNote ? (
                <>
                  <button type="button" className="text-amber-300" onClick={() => setChatNote('')}>
                    ← Back to chat
                  </button>
                  <button type="button" className="truncate" onClick={() => openNote(chatNote)}>
                    Discussing {book.notes.find((n) => n.id === chatNote)?.title}
                  </button>
                </>
              ) : (
                <>
                  <select
                    aria-label="Active chat thread"
                    value={chatThread}
                    onChange={(e) => setChatThread(e.target.value)}
                    className="max-w-[220px] truncate rounded-lg border border-zinc-800 bg-[#14161b] px-2.5 py-1.5 text-xs text-zinc-200 focus:border-amber-500/50 focus:outline-none"
                  >
                    {(state?.threads?.length ? state.threads : [{ id: MAIN_SESSION, title: 'Main chat' }]).map((t) => (
                      <option key={t.id} value={t.id}>
                        {t.busy ? '● ' : ''}
                        {t.title}
                      </option>
                    ))}
                  </select>
                  <button
                    type="button"
                    onClick={() => void newThread()}
                    className="inline-flex items-center gap-1 rounded-lg border border-zinc-800 bg-[#14161b] px-2.5 py-1.5 text-xs text-zinc-300 hover:border-amber-500/40 hover:text-amber-200"
                    title="Start a new chat thread"
                  >
                    <Plus size={13} />
                    New chat
                  </button>
                  {chatThread !== MAIN_SESSION && (
                    <button
                      type="button"
                      disabled={busy || state?.session_id !== session}
                      onClick={() => void deleteThread(chatThread)}
                      aria-label="Delete chat thread"
                      title="Archive and remove this thread"
                      className="rounded-lg p-1.5 text-zinc-500 hover:bg-white/5 hover:text-rose-300 disabled:opacity-40"
                    >
                      <Trash2 size={13} />
                    </button>
                  )}
                </>
              )}
              <a href="#search" aria-label="Search conversations" title="Search conversations (Ctrl or ⌘ + K)"
                className="ml-auto flex items-center gap-1 hover:text-amber-300">
                <Search size={14} /> Search
              </a>
              <ChatArchives
                key={[connectionRevision, session].join('/')}
                session={session}
                busy={busy || state?.session_id !== session}
                resume={(id) =>
                  attempt(
                    () => client.resumeArchive(session, id),
                    'Conversation resumed',
                    () => setChatRevision((n) => n + 1),
                  )
                }
              />
              <button
                type="button"
                className="rounded-lg p-2 hover:bg-white/5"
                aria-label="Clear chat"
                title="Clear chat"
                disabled={busy || state?.session_id !== session || !state?.messages.length}
                onClick={() => {
                  if (window.confirm('Archive this conversation and clear the chat?'))
                    void attempt(
                      () => client.clearChat(session),
                      'Chat cleared',
                      () => {
                        setComposers((all) => ({ ...all, [session]: '' }));
                        setChatRevision((n) => n + 1);
                      },
                    );
                }}
              >
                <Eraser size={14} />
              </button>
            </div>
          )}
          {tab === 'chat' && (
            <ChatView
              mainChat={!chatNote}
              key={[connectionRevision, session, chatRevision, state?.settings.provider].join('/')}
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
              onSend={(text, tools, attachments) => sendChat(text, session, tools, attachments)}
              onRetry={(tools, model) => void retryChat(tools, model)}
              onModel={(model) => void attempt(() => client.setChatModel(session, model))}
              onStop={() => void attempt(() => client.cancelChat(session), 'Stopped')}
              onCancelJob={todayActions.cancelJob}
              onResolveApproval={resolveApproval}
              onAnswerGoal={todayActions.answerGoal}
              onOpenToday={() => setTab('today')}
            />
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
              testNotify={() => void attempt(() => client.testNotify(), 'Test notification sent')}
              applyConnection={applyConnection}
            />
          )}
        </div>
      </div>
    </WorkspaceContext.Provider>
  );
}
