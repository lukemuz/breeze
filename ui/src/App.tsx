import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import {
  ChevronRight,
  ChevronDown,
  FolderPlus,
  Menu as Bars,
  MessageSquare,
  SquarePen,
  ArrowLeft,
  PanelRight,
  FileText,
} from 'lucide-react';
import { BackgroundWork } from './components/BackgroundWork';
import { createReply } from './lib/reply';
import { coalesceRefresh } from './lib/refresh';
import { QuickNote } from './components/QuickNote';
import { ConversationSearch } from './components/ConversationSearch';
import { ChatHeader } from './components/ChatHeader';
import { ChatDrawer, ChatList } from './components/ChatList';
import { Agenda } from './components/Agenda';
import { NotifyPrompt } from './components/Notifications';
import { BreezeClient, MAIN_SESSION, type ArtifactMeta, type AttachmentInput, type BreezeState, type WireEvent } from './lib/api';
import type { Connection } from './lib/connection';
import { errorMessage } from './lib/format';
import { openedPath, renewPush } from './lib/push';
import { chatTitle } from './lib/notes';
import { ChatView } from './views/ChatView';
import { TodayView } from './views/TodayView';
import { OngoingView } from './views/OngoingView';
import { ArtifactPanel } from './components/ArtifactPanel';
import { isWide, useWide } from './lib/screen';
import { ArtifactsView } from './views/ArtifactsView';
import { FirstRun } from './components/FirstRun';
import { SettingsView } from './views/SettingsView';

import { NotesView } from './views/NotesView';
import { WorkspaceContext, useNotebook } from './lib/workspace';

import { FolderIcon } from './components/FolderIcon';
import { FolderForm, FolderPage, folderTrail, type FolderNav, type FileView, type FolderAction } from './components/Folders';
import { Document, FilePreview } from './components/Document';
import { Using, useWork } from './components/Using';
import { useDraft } from './lib/useDraft';
import { prefix } from './lib/drafts';
import { inChat, ownChats } from './lib/notes';
import type { Lasting, Project, Work } from './lib/api';
type Tab = 'tasks' | 'folder' | 'notes' | 'chat' | 'today' | 'ongoing' | 'artifacts' | 'settings';

const ACTIVITY = ['pointerdown', 'pointermove', 'keydown', 'wheel', 'touchmove', 'focus'] as const;

export default function App({ connection, setConnection }: { connection: Connection; setConnection: (c: Connection) => void }) {
  const client = useMemo(() => new BreezeClient(connection.url, connection.token), [connection]);

  const wide = useWide();
  const [tab, setTab] = useState<Tab>('chat');
  const storage = prefix(connection.url);
  const LAST_CHAT = storage + 'chat';
  const [folders, setFolders] = useState<Project[]>([]);
  const [browsing, browse] = useState('');
  const [form, setForm] = useState<{ kind: FolderAction; initial?: string; source?: string }>();
  const [target, setTarget] = useState(
    () => localStorage.getItem(storage + 'target.' + (localStorage.getItem(LAST_CHAT) || MAIN_SESSION)) || '',
  );
  const [file, setFile] = useState<FileView>();
  const [shown, show] = useState(() => isWide() && !!target);
  const [alongside, split] = useState(false);
  const [selection, setSelection] = useState({ id: '' });

  const [session, setSession] = useState(() => localStorage.getItem(LAST_CHAT) || MAIN_SESSION);
  const [drawer, setDrawer] = useState(false);
  const activeSession = useRef(session);
  const dirty = useRef(false);
  const snapshot = useRef(0);
  const [state, setState] = useState<BreezeState | null>(null);

  const [offline, setOffline] = useState(!navigator.onLine);
  const unavailable = useRef(offline);
  unavailable.current = offline;
  const [toast, setToast] = useState('');
  // When someone last did something here, to the nearest few seconds.
  const [here, setHereAt] = useState(() => Date.now());
  const setHere = useCallback((at: number) => setHereAt((old) => (at - old > 5000 ? at : old)), []);

  const reply = useMemo(createReply, [client, session]);
  const messageBox = useRef<HTMLTextAreaElement>(null);
  const [composing, compose] = useState(0);
  useEffect(() => {
    if (composing) messageBox.current?.focus();
  }, [composing]);
  const [activity, setActivity] = useState('');
  const [liveOutput, setLiveOutput] = useState('');
  const [busy, setBusy] = useState(false);
  const [busySince, setBusySince] = useState<number | null>(null);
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
  const [switching, setSwitching] = useState(false);
  const folderTitle = (name: string) => folderTrail(folders, name).map((p) => p.title).join(' / ') || name;
  const [folderRevision, refreshFolders] = useState(0);
  useEffect(() => {
    let current = true;
    client.projects().then(
      (list) => {
        if (current) setFolders(list.sort((a, b) => Number(!!b.pinned) - Number(!!a.pinned) || a.title.localeCompare(b.title)));
      },
      () => {},
    );
    return () => {
      current = false;
    };
  }, [client, folderRevision, book.notes.map((n) => n.project).join('\n')]);
  // Opening a note can switch to its folder's chat. Going back undoes that.
  const cameFrom = useRef('');
  const openChat = useCallback(
    (id: string) => {
      cameFrom.current = '';
      setDrawer(false);
      setPanel(null);
      setFile(undefined);
      setTarget(localStorage.getItem(storage + 'target.' + id) || '');
      show(false);
      setSession(id);
      setTab('chat');
    },
    [storage],
  );
  useEffect(() => localStorage.setItem(LAST_CHAT, session), [session]);
  // The remembered chat may be gone, or archived from another device.
  useEffect(() => {
    if (state?.session_id === session && state.threads && !state.threads.some((t) => t.id === session)) openChat(MAIN_SESSION);
  }, [state, session]);
  const schedule = useRef<() => void>(() => {});
  const refreshState = useCallback(() => schedule.current(), []);
  const drafts = useDraft(client, session, refreshState, showToast);
  // Clearing the external store before React commits the saved reply can
  // briefly shrink the transcript and pull the reader away from their spot.
  useLayoutEffect(() => {
    if (state?.session_id === session && !state.chat_busy) reply.set('');
  }, [state, session, reply]);
  const loadState = useCallback(async () => {
    const seq = ++snapshot.current;
    const before = reply.get();
    try {
      const s = await client.getState(session);
      if (seq !== snapshot.current) return;
      setState(s);
      setOffline(false);
      setBusy(s.chat_busy);
      if (s.chat_busy) {
        setBusySince((prev) => prev ?? Date.now());
        // The socket may have delivered more of the same reply during the read.
        const draft = s.live_draft || '';
        if (reply.get() === before || !reply.get().startsWith(draft)) reply.set(draft);
        setActivity(s.live_activity || '');
        setLiveOutput(s.live_output || '');
      } else {
        setBusySince(null);
        setActivity('');
        setLiveOutput('');
      }
    } catch (err) {
      if (seq !== snapshot.current) return;
      const status = (err as { status?: number }).status;
      if (status === 401) {
        setConnection({ ...connection, token: '' });
        return;
      }
      setOffline(true);
    }
  }, [client, session, setConnection, connection, reply]);

  useEffect(() => {
    activeSession.current = session;
    const queue = coalesceRefresh(loadState);
    schedule.current = queue.request;
    setBusy(false);
    setBusySince(null);
    reply.set('');
    setActivity('');
    setLiveOutput('');
    let closed = false;
    let ws: WebSocket | null = null;
    let retry: ReturnType<typeof setTimeout> | null = null;

    const endTurn = (keepDraft = false) => {
      setBusy(false);
      setBusySince(null);
      if (!keepDraft) reply.set('');
      setActivity('');
      setLiveOutput('');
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
      const isChatEvent = ['token', 'tool_start', 'tool_output', 'tool_end', 'turn_done', 'turn_error', 'delivered'].includes(msg.type);
      if (isChatEvent && msg.session_id !== session) return;
      switch (msg.type) {
        case 'connected':
          // The server has subscribed us. Read immediately and cancel the fallback timer.
          void queue.flush();
          break;
        case 'notes_changed':
          void book.reload();
          refreshState(); // One of them may be About me.
          break;
        case 'token':
          setBusy(true);
          setBusySince((p) => p ?? Date.now());
          setActivity('');
          setLiveOutput('');
          reply.append(msg.text ?? '', msg.position);
          break;
        case 'tool_start':
          setBusy(true);
          setBusySince((p) => p ?? Date.now());
          setActivity(msg.text || 'Working…');
          setLiveOutput('');
          break;
        case 'tool_output':
          setBusy(true);
          setLiveOutput(msg.text || '');
          break;
        case 'tool_end':
          setActivity('');
          setLiveOutput('');
          if (msg.tool_name === 'start_task') refreshState();
          break;
        case 'delivered':
          refreshState();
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
          refreshFolders((v) => v + 1);
          break;
        case 'approval':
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
        refreshFolders((v) => v + 1);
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
    const offline = () => {
      setOffline(true);
      ws?.close();
    };
    const online = () => {
      refreshState();
      onVisibility();
    };
    window.addEventListener('offline', offline);
    window.addEventListener('online', online);
    document.addEventListener('visibilitychange', onVisibility);

    refreshState();
    connect();
    const poll = setInterval(() => {
      if (!document.hidden && (ws?.readyState !== WebSocket.OPEN || unavailable.current)) {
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
      window.removeEventListener('offline', offline);
      window.removeEventListener('online', online);
      document.removeEventListener('visibilitychange', onVisibility);
      ws?.close();
    };
  }, [client, loadState, refreshState, showToast, session, book.reload, artifactChanged, reply]);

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

  const [focusApproval, setFocusApproval] = useState('');
  // Notifications lead to /?chat=<id>, /?chat=<id>&approval=<id>, or /?view=today.
  const openPath = useCallback(
    (path: string) => {
      const params = new URL(path, window.location.origin).searchParams;
      const approval = params.get('approval') || '';
      const chat = params.get('chat');
      setFocusApproval(approval);
      if (params.get('view') === 'today') setTab('today');
      else if (chat) openChat(chat);
      else if (approval) setTab('today');
    },
    [openChat],
  );
  useEffect(() => {
    if (!focusApproval || tab !== 'chat') return;
    document.getElementById('approval-' + focusApproval)?.scrollIntoView({ behavior: 'smooth', block: 'center' });
  }, [focusApproval, tab, state?.approvals?.length]);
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
    async (text: string, target = session, tools: string[] = [], attachments: AttachmentInput[] = [], artifact?: string, work?: Work) => {
      const id = drafts.begin(
        text,
        attachments.map((a) => a.name),
      );
      if (!id) return false;
      // While Breeze works, a message only joins what is already on screen.
      if (!busy) {
        setBusy(true);
        setBusySince(Date.now());
        reply.set('');
        setActivity('Thinking…');
      }
      try {
        await client.sendChat(text, target, tools, attachments, artifact, id, work);
        drafts.finish(id, 'received');
        refreshState();
        return true;
      } catch (err) {
        const status = (err as { status?: number }).status;
        const rejected = !!status && status >= 400 && status < 500;
        drafts.finish(id, rejected ? 'unsent' : 'unknown');
        if (rejected) showToast(errorMessage(err, 'Send failed'));
        if (activeSession.current === target && !busy) {
          setBusy(false);
          setBusySince(null);
          setActivity('');
        }
        if (!rejected) setOffline(!navigator.onLine);
        refreshState();
        return !rejected;
      }
    },
    [client, refreshState, showToast, session, drafts, reply, busy],
  );

  // Retrying and editing both answer again from a message already in the chat.
  const redo = async (action: () => Promise<unknown>) => {
    setBusy(true);
    setBusySince(Date.now());
    reply.set('');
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
  const thread = threads.find((t) => t.id === session);
  const folder = thread?.folder || '';
  const current = tab === 'folder' ? browsing : tab === 'chat' ? folder : '';
  const project = folders.find((p) => p.name === current);
  const worksIn = thread?.place || (folders.some((p) => p.name === folder && p.linked) ? folder : '');
  const note = book.notes.find((n) => n.id === target && n.project === folder);
  const focus = note && inChat(note) ? note : undefined;
  const liveFile = file && (file.folder === folder || file.folder === worksIn) ? file : undefined;
  const workShown = shown && !!(note || liveFile);
  // A note that covers the chat is a screen of its own.
  const beside = wide && alongside;
  const screen = tab !== 'chat' ? tab : workShown && !beside ? 'note' : 'chat';
  const goTo = (to: Tab | 'note') => {
    if (to === 'chat' && cameFrom.current && cameFrom.current !== session) return openChat(cameFrom.current);
    setTab(to === 'note' ? 'chat' : to);
    if (!beside) show(to === 'note');
  };
  // The browser's Back button returns to the chat. One history entry on top of
  // the chat's own is reused for every other screen.
  useEffect(() => {
    const record = () => {
      if (history.state?.screen) history.replaceState({ screen }, '');
      else if (screen !== 'chat') history.pushState({ screen }, '');
    };
    record();
    const move = () => {
      if (window.location.hash) return; // ConversationSearch opens these links.
      // An open dialog may hold unsaved text, so stay on this screen.
      if (document.querySelector('dialog[open]')) record();
      else goTo(history.state?.screen ?? 'chat');
    };
    window.addEventListener('popstate', move);
    return () => window.removeEventListener('popstate', move);
  }, [screen, beside, session, openChat]);
  const work = useWork(state, book.notes, folder, worksIn, focus, liveFile);
  // A task's report arrives in the chat that started it, so that one counts.
  const unread = ownChats(threads, session).filter((t) => t.unread).length;
  // A chat counts as read once it is on screen and someone is there.
  const reading = tab === 'chat' && state?.session_id === session && !!threads.find((t) => t.id === session)?.unread;
  useEffect(() => {
    if (!reading || document.hidden || Date.now() - here > 120000) return;
    client.follow(session, 'read').then(refreshState, () => {});
  }, [reading, here, client, session, refreshState]);
  useEffect(() => {
    if (state) void navigator.setAppBadge?.(unread).catch(() => {});
  }, [unread, !state]);
  const newChat = async (where = '') => {
    const unused = threads.find(
      (t) => t.empty && (t.folder || '') === where && !drafts.has(t.id) && !localStorage.getItem(storage + 'target.' + t.id),
    );
    if (unused) {
      openChat(unused.id);
      return unused.id;
    }
    try {
      const { thread } = await client.createThread('', [], where);
      openChat(thread.id);
      return thread.id;
    } catch (err) {
      showToast(errorMessage(err, 'Could not start a new chat'));
    }
  };

  /** What every New chat button does. It starts in the folder on screen. */
  const startChat = async (where = current) => {
    if (await newChat(where)) compose((n) => n + 1);
  };
  useEffect(() => {
    const shortcut = (e: KeyboardEvent) => {
      const key = e.key.toLowerCase();
      // On a Mac, Ctrl+N moves the cursor down a line.
      const held = /Mac|iP/.test(navigator.platform) ? e.metaKey : e.ctrlKey;
      if (!held || e.altKey || key !== (e.shiftKey ? 'o' : 'n') || document.querySelector('dialog[open]')) return;
      e.preventDefault();
      if (!e.repeat) void startChat();
    };
    window.addEventListener('keydown', shortcut);
    return () => window.removeEventListener('keydown', shortcut);
  });

  const removeChat = async (id: string, deletion?: { head: string; title: string }) => {
    if (deletion) {
      if (!window.confirm(`Permanently delete “${deletion.title}”? This removes the conversation, attachments and scheduled checks from Breeze. Saved notes and artifacts stay in Library. This cannot be undone.`)) return false;
      if (!(await attempt(() => client.deleteThread(id, deletion.head), 'Chat deleted'))) return false;
    } else {
      if (drafts.has(id) && !window.confirm('Archive this chat and discard its unsent draft?')) return false;
      if (!(await attempt(() => client.archiveThread(id), 'Chat archived'))) return false;
    }
    drafts.clear(id);
    localStorage.removeItem(storage + 'target.' + id);
    if (id === session) {
      setTarget('');
      setFile(undefined);
      show(false);
    }
    const parent = threads.find((t) => t.id === id)?.folder;
    if (parent) {
      const last = storage + 'folder.' + parent;
      if (localStorage.getItem(last) === id) localStorage.removeItem(last);
    }
    if (panel?.chat === id) setPanel(null);
    if (id === session && id !== MAIN_SESSION) await newChat();
    return true;
  };

  const discuss = async (n: { id: string; title: string }) => {
    try {
      const { thread } = await client.createThread(n.title, [n.id], book.notes.find((x) => x.id === n.id)?.project);
      openChat(thread.id);
    } catch (err) {
      showToast(errorMessage(err, 'Could not start a chat about this note'));
    }
  };

  const resolveApproval = async (id: string, approved: boolean, edit?: string, lasting?: Lasting) => {
    setApprovalBusy(true);
    await attempt(
      () => client.resolveApproval(id, approved, edit, lasting),
      lasting === 'auto' ? 'Approve for me is on in this chat' : lasting ? 'Allowed in this chat' : approved ? 'Approved' : 'Declined',
    );
    setApprovalBusy(false);
  };

  const openArtifact = (slug: string) => {
    if (tab === 'chat') {
      clearTarget();
      return setPanel({ chat: session, slug, shown: true });
    }
    setLibraryArtifact(slug);
    setTab('artifacts');
  };
  // Back to the chat that made it, or a new one.
  const discussArtifact = async ({ slug, chat, folder }: ArtifactMeta) => {
    const known = threads.some((t) => t.id === chat) ? chat : undefined;
    if (known) openChat(known);
    const id = known ?? (await newChat(folder));
    if (id) setPanel({ chat: id, slug, shown: isWide() });
  };
  const artifactEdited = (slug: string) => {
    artifactChanged(slug);
    refreshState();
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
    if (!token.trim() && state?.device) void client.revoke('self').catch(() => {});
    setConnection({ url: clean, token: token.trim() });
  };

  const pendingApprovals = (state?.approvals ?? []).filter((a) => a.status === 'pending');
  const chatApprovals = pendingApprovals.filter((a) => !a.session_id || a.session_id === session);
  const artifacts = state?.artifacts ?? [];
  const inPanel = panel?.chat === session ? artifacts.find((a) => a.slug === panel.slug) : undefined;
  const panelShown = !!inPanel && !!panel?.shown;
  const attention = pendingApprovals.length;

  const clearTarget = () => {
    setTarget('');
    setFile(undefined);
    show(false);
    localStorage.removeItem(storage + 'target.' + session);
  };
  // An empty chat stays the same chat, so it keeps its draft, files and model.
  const unfile = async () => {
    setSwitching(true);
    if ((await attempt(() => client.fileChat(session, ''))) && activeSession.current === session) {
      if (target || file) clearTarget();
      await loadState();
      compose((n) => n + 1);
    }
    setSwitching(false);
  };
  const place = (id: string, noteID = '', nextFile?: FileView) => {
    openChat(id);
    setTarget(noteID);
    setFile(nextFile);
    show(true);
    if (noteID) localStorage.setItem(storage + 'target.' + id, noteID);
    else localStorage.removeItem(storage + 'target.' + id);
  };
  const workingChat = async (where: string) => {
    if ((folder === where || worksIn === where) && thread) return session;
    const last = localStorage.getItem(storage + 'folder.' + where);
    return (
      threads.find((t) => t.id === last && (t.folder || '') === where)?.id ??
      threads.find((t) => (t.folder || '') === where)?.id ??
      (await newChat(where))
    );
  };
  const visit = async (where: string, noteID = '', nextFile?: FileView) => {
    const from = cameFrom.current || session;
    const chat = await workingChat(where);
    if (!chat) return;
    place(chat, noteID, nextFile);
    cameFrom.current = from;
  };
  const openNote = async (id: string, where?: string) => {
    setDrawer(false);
    const n = book.notes.find((n) => n.id === id);
    if (!n && where === undefined) {
      setSelection({ id });
      setTab('notes');
      return;
    }
    await visit(n?.project ?? where ?? '', id);
  };
  const openFile = (f: FileView) => visit(f.folder, '', f);
  useEffect(() => {
    if (tab === 'chat' && thread?.folder) localStorage.setItem(storage + 'folder.' + thread.folder, session);
  }, [tab, session, thread?.folder, storage]);
  const nav: FolderNav = {
    folders,
    current,
    activeNote: workShown ? note?.id : undefined,
    section: (v) => {
      setDrawer(false);
      setTab(v);
      if (v === 'artifacts') setLibraryArtifact('');
    },
    folder: (name, resume = false) => {
      setDrawer(false);
      const last = localStorage.getItem(storage + 'folder.' + name);
      if (resume && last && threads.some((t) => t.id === last && t.folder === name)) {
        openChat(last);
        show(!!localStorage.getItem(storage + 'target.' + last) && isWide());
        return;
      }
      browse(name);
      setTab('folder');
    },
    workIn: async (folder, path) => {
      const { name } = await client.workInFolder(folder, path);
      setFolders(await client.projects());
      refreshFolders((v) => v + 1);
      nav.folder(name);
    },
    start: (name) => {
      setDrawer(false);
      void startChat(name);
    },
    action: (kind) => {
      setDrawer(false);
      setForm({ kind });
    },
  };
  const saveFolder = async (p: Project) => {
    await attempt(() => client.saveProject(p));
    refreshFolders((v) => v + 1);
  };
  const folderDone = async (p: Project, kind: FolderAction) => {
    setFolders((old) => [...old.filter((x) => x.id !== p.id), p]);
    if (kind === 'file') {
      await client.fileChat(session, p.name);
      await book.reload();
      refreshState();
    } else nav.folder(p.name);
  };
  const desktop = state?.desktop;
  const recent = threads.find((t) => t.id === desktop?.session);
  const recentNote = book.notes.find((n) => n.id === desktop?.note && n.project === (recent?.folder || ''));
  const suggest = recent && (recent.id !== session || (recentNote && recentNote.id !== target));
  useEffect(() => {
    if (tab !== 'chat' || !thread || state?.device || !state || (thread.empty && !note) || state.session_id !== session) return;
    const timer = setTimeout(() => void client.desktopView(session, note?.id).catch(() => {}), 300);
    return () => clearTimeout(timer);
  }, [tab, thread?.id, thread?.empty, state?.device, state?.session_id, session, note?.id, client]);
  const busyElsewhere = threads.some((t) => t.id !== session && (t.unread || t.asking));

  const ready = !switching && !offline && (!target || !!note) && state?.session_id === session && !!thread;
  const toggleWork = () => {
    setPanel(null);
    show(!workShown);
  };
  const activeTitle =
    tab === 'chat'
      ? workShown
        ? note?.title || liveFile?.path
        : chatTitle(thread)
      : tab === 'folder'
        ? project?.title || 'Library'
        : tab[0].toUpperCase() + tab.slice(1);
  const formFolder = tab === 'folder' ? browsing : folder;
  const targetView = workShown ? (
    <div className="h-full min-w-0 flex-1 overflow-auto">
      {note ? (
        <Document
          key={note.id}
          note={note}
          manage={() => {
            setSelection({ id: note.id });
            setTab('notes');
          }}
        />
      ) : (
        liveFile && <FilePreview file={liveFile} update={setFile} />
      )}
    </div>
  ) : undefined;
  const chats = {
    threads: ownChats(threads, session),
    hasDraft: drafts.has,
    active: tab === 'chat' && !workShown ? session : '',
    onOpen: openChat,
    onNew: () => void startChat(),
    onRename: (id: string, title: string) => attempt(() => client.renameThread(id, title)),
    onArchive: (id: string) => void removeChat(id),
    onDelete: (id: string, head: string, title: string) => removeChat(id, { head, title }),
    nav,
  };

  return (
    <WorkspaceContext.Provider
      value={{
        ...book,
        state,
        folders,
        folderTitle,
        openNote,
        openArtifact,
        decision: (text, source) => {
          if (folder) setForm({ kind: 'decision', initial: text, source });
          else setForm({ kind: 'note', initial: text, source });
        },
        openChat,
        refresh: refreshState,
        settings: () => setTab('settings'),
        showVersion: (message) => void attempt(() => client.showVersion(session, message)),
        discuss: (n) => void discuss(n),
      }}
    >
      <FirstRun />
      <div className="flex h-full w-full bg-page text-ink">
        <div className="status-strip" />
        <aside className="hidden w-60 shrink-0 flex-col border-r border-line bg-bar pt-safe lg:flex xl:w-64">
          <ChatList {...chats} />
        </aside>
        <ChatDrawer open={drawer} onClose={() => setDrawer(false)} {...chats} />
        <div className="flex min-w-0 flex-1 flex-col pt-safe">
          <header className="flex min-h-14 shrink-0 items-center gap-1 border-b border-line px-2 text-sm lg:gap-3 lg:px-5">
            <button aria-label="Show chats" className="relative p-3 text-dim lg:hidden" onClick={() => setDrawer(true)}>
              <Bars size={18} />
              {(attention > 0 || busyElsewhere) && <span className="absolute top-2 right-2 size-2 rounded-full bg-primary" />}
            </button>
            {screen !== 'chat' && (
              <button
                onClick={() => goTo('chat')}
                className="flex min-h-11 shrink-0 items-center gap-1 rounded-lg px-2 text-xs whitespace-nowrap text-dim hover:bg-hover hover:text-ink lg:min-h-9"
              >
                <ArrowLeft size={16} />
                Back to chat
              </button>
            )}
            <button className="hidden text-dim hover:text-ink lg:block" onClick={() => nav.folder('')}>
              Library
            </button>
            {project && tab === 'chat' && (
              <>
                <ChevronRight className="hidden shrink-0 text-faint lg:block" size={14} />
                <button className="hidden max-w-52 items-center gap-2 text-dim hover:text-ink lg:flex" onClick={() => nav.folder(folder)}>
                  <FolderIcon size={18} color={project.color} />
                  <span className="truncate">{folderTitle(project.name)}</span>
                </button>
              </>
            )}
            {activeTitle !== 'Library' && <ChevronRight size={14} className="hidden shrink-0 text-faint lg:block" />}
            <span className="hidden min-w-0 flex-1 truncate font-medium lg:block">{activeTitle === 'Library' ? '' : activeTitle}</span>
            <button className="min-w-0 flex-1 text-center lg:hidden" onClick={() => setDrawer(true)}>
              <span className="flex items-center justify-center gap-1 font-medium">
                <span className="truncate">{activeTitle}</span>
                <ChevronDown size={14} />
              </span>
              {project && tab === 'chat' && (
                <span className="flex items-center justify-center gap-1 text-xs text-faint">
                  <FolderIcon color={project.color} size={14} />
                  <span className="truncate">{folderTitle(project.name)}</span>
                </span>
              )}
            </button>
            {tab === 'chat' && !folder && !thread?.empty && thread && (
              <button
                aria-label="Keep together"
                className="flex shrink-0 items-center gap-1.5 p-2 text-xs text-dim hover:text-ink"
                disabled={busy}
                onClick={() => nav.action('file')}
              >
                <FolderPlus size={16} />
                <span className="hidden sm:inline">Keep together</span>
              </button>
            )}
            {tab === 'chat' && (note || liveFile) && (
              <>
                {workShown && wide && (
                  <button
                    className="rounded-lg p-2 text-dim hover:bg-hover"
                    aria-label="Show conversation alongside"
                    aria-pressed={alongside}
                    onClick={() => split(!alongside)}
                  >
                    <PanelRight size={17} />
                  </button>
                )}
                {screen !== 'note' && (
                  <button
                    aria-label={workShown ? 'Back to chat' : note ? 'Open note' : 'Open file'}
                    onClick={toggleWork}
                    className="flex items-center gap-1.5 rounded-lg p-2 text-xs text-soft hover:bg-hover"
                  >
                    {workShown ? <MessageSquare size={17} /> : <FileText size={17} />}
                    <span className="hidden sm:inline">{workShown ? 'Chat' : note ? 'Note' : 'File'}</span>
                  </button>
                )}
              </>
            )}
            <div className="hidden items-center gap-2 lg:flex">
              <QuickNote />
              <BackgroundWork threads={threads} />
            </div>
            <button aria-label="New chat" title="New chat" className="p-3 text-dim lg:hidden" onClick={() => void startChat()}>
              <SquarePen size={18} />
            </button>
          </header>
          <ConversationSearch
            openThread={openChat}
            folders={folders}
            openFolder={nav.folder}
            activeFolder={worksIn || (tab === 'folder' && project?.linked ? project.name : '')}
            openFile={async (f, p) => {
              try {
                openFile({ folder: f, path: p, data: await client.preview(f, p) });
              } catch (e) {
                showToast(errorMessage(e, 'Cannot open file'));
              }
            }}
          />
          {form && (
            <FolderForm
              key={form.kind}
              {...form}
              nav={nav}
              current={folders.find((p) => p.name === formFolder)}
              close={() => setForm(undefined)}
              done={folderDone}
            />
          )}
          {offline && (
            <div role="status" className="flex items-center justify-center gap-3 border-b border-line bg-bar px-3 py-2 text-xs text-dim">
              {drafts.checking
                ? 'Desktop unavailable · Checking delivery…'
                : drafts.failed
                  ? 'Desktop unavailable · Draft could not be saved'
                  : drafts.draft.text
                    ? 'Desktop unavailable · Draft saved on this device'
                    : 'Desktop unavailable · Reconnecting…'}
            </div>
          )}
          <NotifyPrompt client={client} />

          {toast && (
            <div className="pointer-events-none fixed right-5 top-[calc(env(safe-area-inset-top)+1.25rem)] z-50 max-w-sm rounded-xl border border-edge bg-raised px-3.5 py-2 text-xs font-medium text-ink shadow-xl shadow-shade">
              {toast}
            </div>
          )}

          <div className={tab === 'notes' ? 'flex min-h-0 flex-1' : 'hidden'}>
            <NotesView selection={selection} dirty={dirty} />
          </div>
          {tab === 'chat' && (
            <div className="flex min-h-0 flex-1">
              <div className="flex min-w-0 flex-1 flex-col" inert={panelShown && !wide}>
                <ChatHeader
                  chat={session}
                  parent={threads.find((t) => t.id === thread?.parent)}
                  follow={state?.session_id === session ? state.chat_follow : undefined}
                  asking={chatApprovals.length > 0}
                />
                {!wide && suggest && recent && (
                  <button
                    className="truncate border-b border-line px-4 py-2 text-left text-xs text-dim"
                    onClick={() => (recentNote ? place(recent.id, recentNote.id) : openChat(recent.id))}
                  >
                    Continue · {recent.folder && folderTitle(recent.folder) + ' / '}
                    {recentNote?.title || chatTitle(recent)}
                  </button>
                )}
                <ChatView
                  key={session}
                  drafts={drafts}
                  ready={ready}
                  folder={folder}
                  composerRef={messageBox}
                  workView={targetView}
                  hasTarget={!!target || !!liveFile}
                  alongside={beside}
                  place={worksIn}
                  pickedUp={!!thread?.place}
                  contextBar={
                    <>
                      {target && !focus && (
                        <div className="flex justify-between text-xs text-dim">
                          <span>{note ? 'Private preview · Chat excludes this note' : 'The selected note is unavailable.'}</span>
                          <button className="link" onClick={clearTarget}>
                            Close
                          </button>
                        </div>
                      )}
                      <Using
                        fresh={async () => {
                          const id = await newChat(folder);
                          if (id && (focus || liveFile)) place(id, focus?.id, liveFile);
                        }}
                        folder={folder}
                        place={worksIn}
                        live={work.live}
                        target={focus}
                        file={liveFile?.path}
                        show={() => show(true)}
                        clear={clearTarget}
                        artifact={inPanel?.title}
                      />
                    </>
                  }
                  messages={state?.session_id === session ? state.messages : []}
                  waiting={state?.session_id === session ? (state.waiting ?? []) : []}
                  onSendWaiting={() => void redo(() => client.sendWaiting(session))}
                  onTakeBack={async (m) => {
                    if (!(await attempt(() => client.takeBack(session, m.id)))) return;
                    drafts.update({ text: [m.body, drafts.text.get()].filter(Boolean).join('\n') });
                    if (m.attachments?.length) showToast('Attach the files again before sending.');
                  }}
                  busy={busy}
                  reply={reply}
                  activity={state?.session_id === session ? activity : ''}
                  liveOutput={state?.session_id === session ? liveOutput : ''}
                  busySince={busySince}
                  approvals={chatApprovals}
                  approvalBusy={approvalBusy}
                  artifact={inPanel?.title}
                  openArtifact={panelShown ? inPanel.slug : undefined}
                  notes={state?.session_id === session ? (state.chat_notes ?? []) : []}
                  onNotes={(ids) => void attempt(() => client.setChatNotes(session, ids))}
                  onSend={async (text, tools, attachments) => {
                    const now = work.workFor();
                    if (!now) return false;
                    const ok = await sendChat(text, session, tools, attachments, inPanel?.slug, now);
                    if (ok && activeSession.current === session) {
                      cameFrom.current = '';
                      if (!wide) show(false);
                      else if (workShown) split(true);
                    }
                    return ok;
                  }}
                  onRetry={async (tools, model) => {
                    void redo(() => client.retryChat(session, tools, model, inPanel?.slug, work.workFor(model)));
                  }}
                  onEdit={async (id, text, tools) => {
                    return redo(() => client.editChat(session, id, text, tools, inPanel?.slug, work.workFor()));
                  }}
                  switching={switching}
                  onModel={async (model) => {
                    setSwitching(true);
                    try {
                      await client.setChatModel(session, model);
                      if (activeSession.current === session) await loadState();
                    } catch (err) {
                      showToast(errorMessage(err, 'Could not change models'));
                    } finally {
                      setSwitching(false);
                    }
                  }}
                  onStop={() => void attempt(() => client.cancelChat(session), 'Stopped')}
                  onResolveApproval={resolveApproval}
                  onNewChat={() => void startChat()}
                  onUnfile={() => void unfile()}
                  onLibrary={() => nav.folder('')}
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

          {tab === 'folder' && <FolderPage nav={nav} open={openFile} save={saveFolder} />}
          {tab === 'today' && (
            <TodayView offline={offline} state={state} focusApproval={focusApproval} onResolve={resolveApproval} approvalBusy={approvalBusy} />
          )}

          {tab === 'ongoing' && (
            <OngoingView />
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
