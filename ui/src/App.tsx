import { useCallback, useEffect, useMemo, useState } from 'react';
import { Bell, Eraser, LayoutGrid, Loader2, MessageSquare, Settings, Square, Target, Wifi, WifiOff, Wind } from 'lucide-react';
import { BreezeClient, MAIN_SESSION, type BreezeState, type GoalCreate, type WireEvent } from './lib/api';
import { type Connection, resolveConnection, saveConnection } from './lib/connection';
import { errorMessage } from './lib/format';
import { ChatView } from './views/ChatView';
import { TodayView, type TodayActions } from './views/TodayView';
import { GoalsView } from './views/GoalsView';
import { ArtifactsView } from './views/ArtifactsView';
import { SettingsView } from './views/SettingsView';

type Tab = 'chat' | 'today' | 'goals' | 'artifacts' | 'settings';

export default function App() {
  const [connection, setConnection] = useState<Connection>(resolveConnection);
  const client = useMemo(() => new BreezeClient(connection.url, connection.token), [connection]);

  const [tab, setTab] = useState<Tab>('chat');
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

  const refreshState = useCallback(async () => {
    try {
      const s = await client.getState();
      setState(s);
      setConnError(null);
      setBusy(s.chat_busy);
      if (s.chat_busy) {
        setBusySince((prev) => prev ?? Date.now());
        if (s.live_draft) setDraft(s.live_draft);
        if (s.live_activity) setActivity(s.live_activity);
      } else {
        setBusySince(null);
        setDraft('');
        setActivity('');
      }
      setSelectedSlug((cur) => (s.artifacts.some((a) => a.slug === cur) ? cur : (s.artifacts[0]?.slug ?? '')));
    } catch (err) {
      const status = (err as { status?: number }).status;
      setConnError({ message: errorMessage(err, 'Unable to reach breezed'), unauthorized: status === 401 });
    }
  }, [client]);

  useEffect(() => {
    let closed = false;
    let ws: WebSocket | null = null;
    let retry: ReturnType<typeof setTimeout> | null = null;

    const endTurn = () => {
      setBusy(false);
      setBusySince(null);
      setDraft('');
      setActivity('');
    };

    const onEvent = (msg: WireEvent) => {
      // Streaming events belong to a chat session. Goal runs never emit them,
      // and events for other sessions are not ours to render.
      const isChatEvent = ['token', 'tool_start', 'tool_end', 'turn_done', 'turn_error'].includes(msg.type);
      if (isChatEvent && msg.session_id !== MAIN_SESSION) return;
      switch (msg.type) {
        case 'token':
          setBusy(true);
          setBusySince((p) => p ?? Date.now());
          setActivity('');
          setDraft((p) => p + (msg.text ?? ''));
          break;
        case 'tool_start':
          setBusy(true);
          setBusySince((p) => p ?? Date.now());
          setActivity(`Using ${msg.tool_name ?? 'a tool'}…`);
          break;
        case 'tool_end':
          setActivity('');
          break;
        case 'turn_done':
          endTurn();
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
        setWsConnected(true);
        refreshState();
      };
      ws.onmessage = (ev) => {
        try {
          onEvent(JSON.parse(String(ev.data)) as WireEvent);
        } catch {
          // ignore malformed frames
        }
      };
      ws.onclose = () => {
        setWsConnected(false);
        if (!closed) retry = setTimeout(connect, 2500);
      };
      ws.onerror = () => ws?.close();
    };

    refreshState();
    connect();
    const poll = setInterval(() => {
      if (!ws || ws.readyState !== WebSocket.OPEN) refreshState();
    }, 5000);
    return () => {
      closed = true;
      clearInterval(poll);
      if (retry) clearTimeout(retry);
      ws?.close();
    };
  }, [client, refreshState, showToast]);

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

  const sendChat = useCallback(
    async (text: string) => {
      setBusy(true);
      setBusySince(Date.now());
      setDraft('');
      setActivity('Thinking…');
      try {
        await client.sendChat(text);
        refreshState();
        return true;
      } catch (err) {
        showToast(errorMessage(err, 'Send failed'));
        setBusy(false);
        setBusySince(null);
        setActivity('');
        return false;
      }
    },
    [client, refreshState, showToast],
  );

  const resolveApproval = async (id: string, approved: boolean) => {
    setApprovalBusy(true);
    await attempt(() => client.resolveApproval(id, approved), approved ? 'Approved' : 'Denied');
    setApprovalBusy(false);
  };

  const openGoal = (id: string) => {
    setSelectedGoalId(id);
    setTab('goals');
  };
  const openArtifact = (slug?: string) => {
    if (slug) setSelectedSlug(slug);
    setTab('artifacts');
  };

  const todayActions: TodayActions = {
    resolveApproval,
    answerGoal: (id, answer) => attempt(() => client.answerGoal(id, answer), 'Thanks, picking it back up'),
    runGoal: (id) => void attempt(() => client.runGoal(id), 'Checking now'),
    dismissInbox: (id) => void attempt(() => client.dismissInbox(id)),
    cancelJob: (id) => void attempt(() => client.cancelJob(id), 'Job canceled'),
    openGoal,
    openArtifact,
    startExample: (text) => {
      setTab('chat');
      void sendChat(text);
    },
  };

  const createGoal = async (g: GoalCreate): Promise<string | null> => {
    try {
      const res = await client.createGoal(g);
      showToast('Goal started; first check is running');
      refreshState();
      return res.goal.id;
    } catch (err) {
      showToast(errorMessage(err, 'Could not create goal'));
      return null;
    }
  };

  const refreshArtifact = (slug: string) => void attempt(() => client.refreshArtifact(slug), 'Asked Breeze to refresh it', () => setTab('chat'));

  const applyConnection = (url: string, token: string) => {
    const clean = url.trim().replace(/\/+$/, '') || 'http://127.0.0.1:8787';
    saveConnection(clean, token);
    setConnection({ url: clean, token: token.trim(), managed: false });
    showToast(`Connecting to ${clean}`);
  };

  const pendingApprovals = (state?.approvals ?? []).filter((a) => a.status === 'pending');
  const needsUser = (state?.goals ?? []).filter((g) => g.status === 'needs_user');
  const runningJobs = (state?.jobs ?? []).filter((j) => j.status === 'running');
  const artifacts = state?.artifacts ?? [];
  const pinned = artifacts.filter((a) => a.pinned);
  const activeGoals = (state?.goals ?? []).filter((g) => g.status === 'active').length;
  const attention = pendingApprovals.length + needsUser.length;

  const navItems: { id: Tab; label: string; icon: typeof MessageSquare; badge?: number; urgent?: boolean }[] = [
    { id: 'chat', label: 'Chat', icon: MessageSquare },
    { id: 'today', label: 'Today', icon: Bell, badge: attention || undefined, urgent: true },
    { id: 'goals', label: 'Goals', icon: Target, badge: activeGoals || undefined },
    { id: 'artifacts', label: 'Artifacts', icon: LayoutGrid },
    { id: 'settings', label: 'Settings', icon: Settings },
  ];

  const providerLabel =
    state?.settings.provider === 'local'
      ? state.settings.local_model || 'local'
      : state?.settings.provider === 'openrouter'
        ? state.settings.openrouter_model.split('/').pop() || 'openrouter'
        : state?.settings.provider === 'mock'
          ? 'demo mode'
          : 'connecting';

  return (
    <div className="flex h-full w-full bg-[#0d0e11] text-zinc-100">
      <aside className="hidden w-60 shrink-0 flex-col border-r border-zinc-800/80 bg-[#111318] md:flex">
        <div className="flex items-center gap-2.5 px-4 py-4">
          <div className="flex h-8 w-8 items-center justify-center rounded-xl bg-gradient-to-br from-amber-500 to-orange-600 text-zinc-950 shadow-sm shadow-amber-500/20">
            <Wind className="h-4 w-4 stroke-[2.4]" />
          </div>
          <div>
            <div className="text-sm font-semibold tracking-tight text-zinc-100">{state?.companion_name ?? 'Breeze'}</div>
            <div className="flex items-center gap-1.5 text-[11px] text-zinc-500">
              <span className={`h-1.5 w-1.5 rounded-full ${wsConnected ? 'bg-emerald-400' : 'bg-amber-400'}`} />
              <span className="max-w-[130px] truncate">{providerLabel}</span>
            </div>
          </div>
        </div>

        <nav className="space-y-1 px-2.5">
          {navItems.map((item) => {
            const Icon = item.icon;
            const active = tab === item.id;
            return (
              <button
                key={item.id}
                type="button"
                onClick={() => setTab(item.id)}
                className={`flex w-full items-center justify-between rounded-xl px-3 py-2 text-sm font-medium transition ${
                  active ? 'bg-zinc-800/90 text-zinc-50' : 'text-zinc-400 hover:bg-zinc-800/40 hover:text-zinc-200'
                }`}
              >
                <span className="flex items-center gap-2.5">
                  <Icon className={`h-4 w-4 ${active ? 'text-amber-400' : 'text-zinc-500'}`} />
                  {item.label}
                </span>
                {item.badge !== undefined && (
                  <span
                    className={`rounded-full px-2 py-0.5 text-[11px] font-semibold ${
                      item.urgent ? 'bg-amber-500/20 text-amber-300' : 'bg-zinc-800 text-zinc-400'
                    }`}
                  >
                    {item.badge}
                  </span>
                )}
              </button>
            );
          })}
        </nav>

        <div className="mt-5 flex-1 overflow-y-auto px-3">
          {pinned.length > 0 && (
            <div className="mb-1.5 px-1.5 text-[10px] font-semibold uppercase tracking-wider text-zinc-500">Pinned</div>
          )}
          <div className="space-y-0.5">
            {pinned.map((art) => (
              <button
                key={art.slug}
                type="button"
                onClick={() => openArtifact(art.slug)}
                className={`flex w-full items-center gap-2 rounded-lg px-2 py-1.5 text-left text-xs transition ${
                  tab === 'artifacts' && selectedSlug === art.slug ? 'bg-amber-500/15 text-amber-200' : 'text-zinc-400 hover:bg-zinc-800/40 hover:text-zinc-200'
                }`}
              >
                <LayoutGrid className="h-3.5 w-3.5 shrink-0 text-amber-400/70" />
                <span className="truncate">{art.title}</span>
              </button>
            ))}
          </div>
        </div>

        <div className="px-3 pb-2">
          <button
            type="button"
            disabled={busy || !state?.messages.length}
            onClick={() => {
              if (window.confirm('Clear the chat? The conversation is archived on disk, and memory and goals are kept.')) {
                void attempt(() => client.clearChat(), 'Chat cleared', () => setTab('chat'));
              }
            }}
            className="flex w-full items-center justify-center gap-2 rounded-xl border border-zinc-800 px-3 py-1.5 text-xs text-zinc-400 transition hover:border-zinc-700 hover:text-zinc-200 disabled:opacity-40"
          >
            <Eraser className="h-3.5 w-3.5" />
            Clear chat
          </button>
        </div>

        <div className="border-t border-zinc-800/80 px-4 py-3 text-[11px] text-zinc-500">
          <span className="inline-flex items-center gap-1.5">
            {wsConnected ? <Wifi className="h-3 w-3 text-emerald-400" /> : <WifiOff className="h-3 w-3 text-rose-400" />}
            {wsConnected ? 'Connected' : 'Reconnecting'}
          </span>
          <div className="mt-1 truncate font-mono text-[10px] text-zinc-600">{connection.url}</div>
        </div>
      </aside>

      <div className="flex min-w-0 flex-1 flex-col pt-safe">
        <header className="flex items-center justify-between border-b border-zinc-800/70 bg-[#0d0e11]/90 px-4 py-3 backdrop-blur md:hidden">
          <div className="flex items-center gap-2">
            <div className="flex h-7 w-7 items-center justify-center rounded-lg bg-gradient-to-br from-amber-500 to-orange-600 text-zinc-950">
              <Wind className="h-3.5 w-3.5 stroke-[2.4]" />
            </div>
            <span className="text-sm font-semibold">{state?.companion_name ?? 'Breeze'}</span>
          </div>
          <span className="inline-flex items-center gap-1.5 rounded-full border border-zinc-800 bg-zinc-900 px-2.5 py-0.5 text-[11px] text-zinc-400">
            <span className={`h-1.5 w-1.5 rounded-full ${wsConnected ? 'bg-emerald-400' : 'bg-amber-400'}`} />
            {providerLabel}
          </span>
        </header>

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

        {runningJobs.length > 0 && (
          <div className="flex items-center justify-between gap-3 border-b border-sky-500/25 bg-sky-500/[0.08] px-4 py-2 text-xs text-sky-200">
            <div className="flex min-w-0 items-center gap-2">
              <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin text-sky-400" />
              <span className="shrink-0 font-mono font-semibold">{runningJobs[0].worker}</span>
              <span className="truncate text-sky-200/80">{runningJobs[0].last_log || 'working…'}</span>
            </div>
            <button
              type="button"
              onClick={() => todayActions.cancelJob(runningJobs[0].id)}
              className="inline-flex shrink-0 items-center gap-1 rounded-lg border border-sky-400/30 bg-sky-500/10 px-2 py-0.5 text-[11px] font-medium hover:bg-sky-500/20"
            >
              <Square className="h-2.5 w-2.5 fill-current" />
              Cancel
            </button>
          </div>
        )}

        {toast && (
          <div className="pointer-events-none fixed right-5 top-5 z-50 max-w-sm rounded-xl border border-zinc-700/80 bg-zinc-900/95 px-3.5 py-2 text-xs font-medium text-zinc-100 shadow-xl backdrop-blur">
            {toast}
          </div>
        )}

        {tab === 'chat' && (
          <ChatView
            client={client}
            messages={state?.messages ?? []}
            busy={busy}
            draft={draft}
            activity={activity}
            elapsedSec={elapsedSec}
            approvals={pendingApprovals.filter((a) => !a.session_id || a.session_id === MAIN_SESSION)}
            approvalBusy={approvalBusy}
            pinned={pinned}
            artifacts={artifacts}
            artifactRev={artifactRev}
            onSend={sendChat}
            onStop={() => void attempt(() => client.cancelChat(), 'Stopped')}
            onResolveApproval={resolveApproval}
            onRefreshArtifact={refreshArtifact}
            onOpenArtifact={openArtifact}
            onOpenGoals={() => setTab('goals')}
          />
        )}

        {tab === 'today' && <TodayView state={state} pinned={pinned} actions={todayActions} approvalBusy={approvalBusy} />}

        {tab === 'goals' && (
          <GoalsView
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

        {tab === 'artifacts' && (
          <ArtifactsView
            client={client}
            artifacts={artifacts}
            selectedSlug={selectedSlug}
            onSelect={setSelectedSlug}
            rev={artifactRev}
            chatBusy={busy}
            notify={showToast}
            refresh={() => {
              setArtifactRev((n) => n + 1);
              refreshState();
            }}
            onCreateWithBreeze={(idea) => {
              setTab('chat');
              void sendChat(`Create an HTML artifact for this: ${idea}`);
            }}
            onRefreshArtifact={refreshArtifact}
          />
        )}

        {tab === 'settings' && (
          <SettingsView
            state={state}
            connection={connection}
            save={(payload, message = 'Saved') => attempt(() => client.updateSettings(payload), message)}
            saveMemory={(key, content) => attempt(() => client.saveMemory(key, content), `Saved ${key}.md`)}
            testNotify={() => void attempt(() => client.testNotify(), 'Test notification sent')}
            applyConnection={applyConnection}
          />
        )}

        <nav className="flex items-center justify-around border-t border-zinc-800/80 bg-[#111318]/95 px-1 pt-2 pb-safe backdrop-blur md:hidden">
          {navItems.map((item) => {
            const Icon = item.icon;
            const active = tab === item.id;
            return (
              <button
                key={item.id}
                type="button"
                onClick={() => setTab(item.id)}
                className={`relative flex flex-1 flex-col items-center gap-0.5 py-1 text-[10px] font-medium ${active ? 'text-amber-400' : 'text-zinc-500'}`}
              >
                <Icon className="h-5 w-5" />
                <span>{item.label}</span>
                {item.badge !== undefined && item.urgent && (
                  <span className="absolute right-3 top-0 rounded-full bg-amber-500 px-1.5 text-[9px] font-bold text-zinc-950">{item.badge}</span>
                )}
              </button>
            );
          })}
        </nav>
      </div>
    </div>
  );
}
