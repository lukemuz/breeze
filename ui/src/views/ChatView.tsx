import type { useDraft } from '../lib/useDraft';
import { useWorkspace } from '../lib/workspace';
import type { createReply } from '../lib/reply';
import { Fragment, useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore } from 'react';
import {
  ArrowDown,
  ArrowUp,
  Bookmark,
  ChevronDown,
  FileText,
  FolderOpen,
  Loader2,
  NotebookText,
  Paperclip,
  Plus,
  Scale,
  Square,
  X,
} from 'lucide-react';
import type { AgentCommand, ApprovalItem, AttachmentInput, ChatMessage, Lasting, ModelChoice, NoteRef } from '../lib/api';
import { Access } from '../components/Access';
import { ApprovalCard } from '../components/Cards';
import { Steps } from '../components/Steps';
import { Report, StartedTask } from '../components/Tasks';
import { PaperPlane, Starters } from '../components/Welcome';
import { Markdown } from '../components/Markdown';

import { chatDefaults } from '../lib/connections';
import { ManageUsage } from '../components/ChatGPT';
import { SaveSuggestion } from '../components/SaveSuggestion';
import { WakeDivider } from '../components/Follow';
import { ChatSurfaces } from '../components/ChatSurfaces';
import { ToolPicker } from '../components/ToolPicker';
import { ModelSheet } from '../components/ModelPicker';
import { iconAction, ReplyActions, RetryMenu } from '../components/ReplyActions';
import { AttachedNotes, NotePicker } from '../components/ChatNotes';
import { Menu } from '../components/Menu';
import { Remembered } from '../components/Remembered';
import { Saved } from '../components/Saved';
import { UserMessage } from '../components/UserMessage';
import { Waiting } from '../components/Waiting';
import { activeAgents, isAgent, modelKey, modelName } from '../lib/models';
import { shrinkPhoto } from '../lib/photo';
import { VoiceButton } from '../components/VoiceButton';
import { Work } from '../calm/Work';
import {
  answerVersions,
  conversationRows,
  hasReceipt,
  inlineSurfaces,
  nearLatest,
  savedTargets,
  startedTask,
  taskReports,
} from '../lib/chat';

type PendingAttachment = AttachmentInput & { previewUrl?: string };

const MAX_ATTACHMENTS = 4;

async function readFileAsAttachment(original: File): Promise<PendingAttachment> {
  const file = original.type.startsWith('image/') ? await shrinkPhoto(original) : original;
  return new Promise((resolve, reject) => {
    const isImage = file.type.startsWith('image/');
    const isPDF = file.type === 'application/pdf' || file.name.toLowerCase().endsWith('.pdf');
    if (isPDF && file.size > 6 * 1024 * 1024) {
      reject(new Error(`${file.name} exceeds the 6 MiB PDF limit`));
      return;
    }
    const reader = new FileReader();
    reader.onerror = () => reject(new Error(`Could not read ${file.name}`));
    if (isImage || isPDF) {
      reader.onload = () => {
        const dataUrl = String(reader.result || '');
        resolve({
          name: file.name || (isImage ? 'screenshot.png' : 'document.pdf'),
          media_type: file.type || (isPDF ? 'application/pdf' : 'image/png'),
          data: dataUrl,
          previewUrl: isImage ? dataUrl : undefined,
        });
      };
      reader.readAsDataURL(file);
    } else {
      if (file.size > 256 * 1024) {
        reject(new Error(`${file.name} is too large for a text attachment (max 256 KiB)`));
        return;
      }
      reader.onload = () => {
        resolve({
          name: file.name || 'file.txt',
          media_type: file.type || 'text/plain',
          data: String(reader.result || ''),
        });
      };
      reader.readAsText(file);
    }
  });
}

/** In the calm screens, a long answer starts at its question so it reads from the beginning, while shorter multi-turn follow-ups keep earlier context visible. */
const latestTurn = (view: HTMLElement) => view.querySelector<HTMLElement>('[data-latest]');
const latestTop = (view: HTMLElement) => {
  if (view.querySelector('[data-start]')) return 0;
  const turn = latestTurn(view);
  if (!turn) return view.scrollHeight;
  return turn.offsetHeight > view.clientHeight * 0.85 ? turn.offsetTop : Math.max(0, view.scrollHeight - view.clientHeight);
};

function ChatTranscript({ empty, sent, calm, children }: { empty: boolean; sent: number; calm: boolean; children: React.ReactNode }) {
  const transcript = useRef<HTMLDivElement>(null);
  const content = useRef<HTMLDivElement>(null);
  const following = useRef(true);
  const lastTop = useRef(0);
  // Where we last scrolled to. Any other place is one the reader chose.
  const placed = useRef(-1);
  const [showJump, setShowJump] = useState(false);

  useLayoutEffect(() => {
    const view = transcript.current!;
    // Remember proximity from before the layout changed. A single update
    // (history loading, a large token batch or an image) can exceed 80px.
    const follow = () => {
      if (!following.current) return;
      view.scrollTop = latestTop(view);
      placed.current = view.scrollTop;
    };
    follow();
    const observer = new ResizeObserver(follow);
    observer.observe(view);
    observer.observe(content.current!);
    return () => observer.disconnect();
  }, []);

  // Sending or retrying returns to the newest message.
  useLayoutEffect(() => {
    if (!sent) return;
    following.current = true;
    transcript.current!.scrollTop = latestTop(transcript.current!);
    placed.current = transcript.current!.scrollTop;
  }, [sent]);

  return (
    <div className="relative min-h-0 flex-1">
      <div
        ref={transcript}
        role="region"
        aria-label="Chat messages"
        tabIndex={0}
        onScroll={(event) => {
          // A reply can grow between our own scroll and its event. Only moving
          // up means the user wants to read something earlier.
          const view = event.currentTarget;
          const turn = latestTurn(view);
          if (turn) following.current = Math.abs(view.scrollTop - placed.current) <= 2 || Math.abs(view.scrollTop - latestTop(view)) <= 80;
          else if (nearLatest(view)) following.current = true;
          else if (view.scrollTop < lastTop.current) following.current = false;
          lastTop.current = view.scrollTop;
          setShowJump(turn ? view.scrollTop < latestTop(view) - 80 : !following.current);
        }}
        className={
          empty && !calm
            ? 'flex h-full flex-col justify-end overflow-auto px-5 pb-6'
            : 'h-full overflow-y-auto px-4 py-6 sm:px-6'
        }
      >
        <div ref={content} className={'mx-auto w-full max-w-3xl space-y-6 ' + (calm ? 'studio-chat' : '')}>
          {children}
        </div>
      </div>
      {showJump && !empty && (
        <button
          type="button"
          className="absolute bottom-3 left-1/2 inline-flex min-h-10 -translate-x-1/2 items-center gap-2 rounded-full border border-primary/40 bg-control px-4 text-sm font-medium whitespace-nowrap text-accent shadow-lg shadow-shade hover:bg-hover focus-visible:outline-2 focus-visible:outline-primary"
          onClick={() => {
            const view = transcript.current!;
            following.current = true;
            view.scrollTop = latestTop(view);
            view.focus({ preventScroll: true });
            setShowJump(false);
          }}
        >
          <ArrowDown aria-hidden="true" size={16} /> Jump to latest
        </button>
      )}
    </div>
  );
}

export function ChatView({
  session,
  messages,
  waiting,
  onSendWaiting,
  onTakeBack,
  folder,
  composerRef,
  ready,
  workView,
  hasTarget,
  alongside,
  place,
  onOpenChanges,
  onPickFolder,
  hasStudioContext,
  contextBar,
  folderPick,
  drafts,
  busy,
  reply,
  activity,
  liveOutput,
  busySince,
  approvals,
  approvalBusy,
  artifact,
  openArtifact,
  onSend,
  onRetry,
  onEdit,
  notes,
  onNotes,
  switching,
  onModel,
  onEffort,
  onStop,
  onResolveApproval,
  onOpenToday,
  onNewChat,
  onLibrary,
  calm,
  start,
  pickingModel,
  setPickingModel,
}: {
  session: string;
  messages: ChatMessage[];
  /** Sent while Breeze was working and not read yet. */
  waiting: ChatMessage[];
  onSendWaiting: () => void;
  onTakeBack: (message: ChatMessage) => void;
  folder: string;
  composerRef: React.RefObject<HTMLTextAreaElement | null>;
  ready: boolean;
  workView?: React.ReactNode;
  hasTarget: boolean;
  alongside: boolean;
  /** The linked folder it works in now, where the model can change files. */
  place: string;
  /** Opens changed files in the docked right pane on desktop. */
  onOpenChanges?: () => void;
  /** Proactively switch or attach a linked folder from the composer. */
  onPickFolder?: (folder: string) => void;
  /** Whether the studio workspace strip above the composer has active folder/file/note pills. */
  hasStudioContext?: boolean;
  /** The folder this chat is in, and the way to change it. */
  folderPick: React.ReactNode;
  contextBar: React.ReactNode;
  drafts: ReturnType<typeof useDraft>;
  busy: boolean;
  reply: ReturnType<typeof createReply>;
  activity: string;
  liveOutput?: string;
  busySince: number | null;
  approvals: ApprovalItem[];
  approvalBusy: boolean;
  /** The artifact last opened in this chat, by title. Messages may be about it. */
  artifact?: string;
  /** The artifact now shown beside the chat. */
  openArtifact?: string;
  onSend: (text: string, tools: string[], attachments: AttachmentInput[]) => Promise<boolean>;
  onRetry: (tools: string[], model?: ModelChoice) => void;
  onEdit: (id: string, text: string, tools: string[]) => Promise<boolean>;
  notes: NoteRef[];
  onNotes: (ids: string[]) => void;
  switching: boolean;
  onModel: (model?: ModelChoice) => void;
  onEffort: (level: string) => void;
  onStop: () => void;
  onResolveApproval: (id: string, approved: boolean, edit?: string, lasting?: Lasting) => void;
  onOpenToday: () => void;
  onNewChat: () => void;
  onLibrary: () => void;
  /** Uses the unified studio layout. */
  calm: boolean;
  /** Living Front Door rendered when the chat is empty in studio mode. */
  start?: (unconfigured: boolean, composer: React.ReactNode) => React.ReactNode;
  pickingModel: boolean;
  setPickingModel: (open: boolean) => void;
}) {
  const w = useWorkspace();
  const [sent, setSent] = useState(0);
  const model = w.state?.chat_model;
  const provider = model?.provider ?? w.state?.settings.provider;
  const agent = isAgent(provider);
  const available = activeAgents(w.state);
  const usingPlan = provider === 'chatgpt';
  const unconfigured =
    !provider ||
    (agent && !available.some((w) => w.id === provider)) ||
    (usingPlan && (!w.state?.chatgpt?.active || !model?.model)) ||
    (provider === 'openrouter' && !w.state?.settings.has_openrouter_api_key);
  const setComposer = (text: string) => drafts.update({ text });
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const [pickingNotes, setPickingNotes] = useState(false);
  const [attachments, setAttachments] = useState<PendingAttachment[]>([]);
  const [dragging, setDragging] = useState(false);

  const [chosen, setTools] = useState<string[]>();
  const tools = chosen ?? chatDefaults(w.state?.mcp);
  const addFiles = async (files: FileList | File[]) => {
    const list = Array.from(files);
    if (!list.length) return;
    const room = MAX_ATTACHMENTS - attachments.length;
    if (room <= 0) {
      w.notify(`Attach at most ${MAX_ATTACHMENTS} files per message.`);
      return;
    }
    const added: PendingAttachment[] = [];
    for (const file of list.slice(0, room)) {
      try {
        added.push(await readFileAsAttachment(file));
      } catch (err) {
        w.notify(err instanceof Error ? err.message : 'Unsupported attachment');
      }
    }
    if (added.length) {
      const next = [...attachments, ...added].slice(0, MAX_ATTACHMENTS);
      setAttachments(next);
      drafts.update({ files: next.map((a) => a.name) });
    }
  };
  // An agent has its own commands only where it works in a folder. They differ
  // between folders and can change, so ask again whenever one is typed.
  const slash = useSyncExternalStore(drafts.text.subscribe, () => drafts.text.get().startsWith('/'));
  const [offered, setOffered] = useState<{ where: string; commands: AgentCommand[]; efforts: string[] }>();
  const where = agent && model ? modelKey(model) + ':' + place : '';
  useEffect(() => {
    if (!slash || !where) return;
    let active = true;
    w.client
      .agentCommands(session)
      .then((r) => active && setOffered({ where, commands: r.commands, efforts: r.efforts ?? [] }))
      .catch(() => {}); // Breeze's own still work.
    return () => {
      active = false;
    };
  }, [slash, where, session, w.client]);
  // Some models have one level, which is part of their name.
  const effort = model?.effort && !model.model.endsWith('-' + model.effort) ? ' · ' + model.effort : '';
  const offer = where && offered?.where === where ? offered : undefined;
  const typeEffort = () => {
    setComposer('/effort ');
    composerRef.current?.focus();
  };
  const breezeCommands: SlashCommand[] = [
    { name: '/model', label: 'Switch model', run: () => setPickingModel(true) },
    ...(offer?.efforts.length
      ? [
          { name: '/effort', label: 'Choose how hard it thinks', run: typeEffort },
          ...offer.efforts.map((level) => ({
            name: '/effort ' + level,
            label: level === (model?.effort || 'auto') ? 'In use' : level === 'auto' ? 'Use its own setting' : '',
            run: () => onEffort(level),
          })),
        ]
      : []),
    { name: '/new', label: 'New chat' + (folder ? ' in this folder' : ''), run: onNewChat },
    { name: '/library', label: 'Browse folders and notes', run: onLibrary },
    { name: '/search', label: 'Find a chat or note', run: () => { window.location.hash = 'search'; } },
    { name: '/today', label: 'Open Today', run: onOpenToday },
    { name: '/settings', label: 'Open Settings', run: w.settings },
    { name: '/notes', label: 'Attach notes', run: () => setPickingNotes(true) },
    { name: '/attach', label: 'Choose a file', run: () => fileInputRef.current?.click() },
  ];
  const commands = [
    ...breezeCommands,
    ...(offer?.commands ?? [])
      .filter((c) => !breezeCommands.some((b) => b.name === '/' + c.name))
      .map((c): SlashCommand => ({ name: '/' + c.name, label: c.about, hint: c.hint, from: modelName({ provider: provider!, model: '' }) })),
  ];
  const runCommand = (command: SlashCommand, complete = false) => {
    if (drafts.draft.pending || drafts.draft.recovered || busy || !ready) return;
    if (command.run) {
      setComposer('');
      return command.run();
    }
    // The agent runs it as a message. Leave room to add to it first.
    if (!complete && drafts.text.get() === command.name) return void send();
    setComposer(command.name + ' ');
    composerRef.current?.focus();
  };
  const send = async (overrideText?: string) => {
    const t = (overrideText ?? drafts.text.get()).trim();
    const level = /^\/effort(?:\s+(\S+))?$/i.exec(t);
    if (level) {
      // Also before the levels are known, or while the model works.
      if (!level[1]) return typeEffort();
      setComposer('');
      return onEffort(level[1].toLowerCase());
    }
    const command = breezeCommands.find((c) => c.name === t.toLowerCase());
    if (command) return runCommand(command);
    if (t === '/') return composerRef.current?.focus();
    const pending = attachments;
    if (!ready || drafts.draft.pending || drafts.draft.recovered || (!t && !pending.length) || unconfigured) return;
    const payload = pending.map(({ name, media_type, data }) => ({ name, media_type, data }));
    setSent((n) => n + 1);
    if (await onSend(t, tools, payload)) setAttachments([]);
    composerRef.current?.focus();
  };
  const empty = !messages.length && !busy && !workView;
  const welcome = !calm && empty && !hasTarget && !artifact && !notes.length && !approvals.length && !attachments.length;
  const reports = taskReports(messages);
  const rows = conversationRows(messages);
  const surfaces = inlineSurfaces(rows);
  const receipts = savedTargets(messages);
  // Its receipt already names a page and opens it.
  if (calm) for (const s of surfaces.values()) s.artifacts = s.artifacts.filter((slug) => !receipts.has(slug));
  const answers = answerVersions(messages, new Set(reports.keys()));
  const retry = (m?: ModelChoice) => {
    setSent((n) => n + 1);
    onRetry(tools, m);
  };
  const edit = async (id: string, text: string) => {
    setSent((n) => n + 1);
    return onEdit(id, text, tools);
  };
  const saveNote = async (body: string, source_chat: string) => {
    const title = body
      .trim()
      .split('\n')[0]
      .replace(/^#+\s*/, '')
      .replace(/[*_`]/g, '')
      .slice(0, 60);
    const n = await w.save({ body, title: title || 'Chat note', origin: 'assistant', access: 'general', project: folder, source_chat });
    if (n) w.openNote(n.id, n.project);
  };
  const lastQuestion = messages.filter((m) => m.role === 'user').at(-1)?.id;
  const last = rows.at(-1);
  // There is no question to answer again after a message Breeze started.
  const woke = messages.filter((m) => m.role === 'user' || m.role === 'wake').at(-1)?.role === 'wake';
  const unanswered = !busy && !!last && !Array.isArray(last) && last.role === 'user';
  const latestAt = rows.reduce((at, m, i) => (!Array.isArray(m) && (m.role === 'user' || m.role === 'wake') ? i : at), -1);
  // Track the previous assistant reply's model so mid-chat model switches show a quiet handover divider.
  const switchedAt = new Map<number, ModelChoice>();
  let prevModelKey = '';
  rows.forEach((row, i) => {
    if (Array.isArray(row) || row.role !== 'assistant' || Array.isArray(rows[i + 1]) || !row.model) return;
    const key = modelKey(row.model);
    if (prevModelKey && key !== prevModelKey) switchedAt.set(i, row.model);
    prevModelKey = key;
  });
  const linkedFolders = w.folders.filter((f) => f.linked && !f.closed && !f.parent);
  const draw = (m: (typeof rows)[number], idx: number) => {
    const turnSurfaces = surfaces.get(idx);
    if (Array.isArray(m)) {
      const tasks = m.filter(startedTask);
      const calls = m.filter((call) => !startedTask(call) && !hasReceipt(call, receipts) && call.tool_name !== 'show');
      const saved = m.flatMap((call) => call.saved ?? []);
      if (!calls.length && !saved.length && !turnSurfaces && !tasks.length) return null;
      return (
        // Steps get new names once a reply is saved. Keep an open one open.
        <div key={'steps-' + idx} className="space-y-3">
          {calls.length > 0 && <Steps calls={calls} />}
          {saved.length > 0 && <Saved changes={saved} />}
          {tasks.map((call) => (
            <StartedTask key={call.id} id={startedTask(call)!} text={call.body} />
          ))}
          {turnSurfaces && <ChatSurfaces surfaces={turnSurfaces} openArtifact={openArtifact} onOpenToday={onOpenToday} />}
        </div>
      );
    }
    if (m.role === 'wake') return <WakeDivider key={m.id} at={m.created_at} />;
    if (m.role === 'user')
      return (
        <UserMessage
          key={m.id}
          message={m}
          latest={m.id === lastQuestion}
          busy={busy || unconfigured || !ready}
          onEdit={(text) => edit(m.id, text)}
        />
      );
    const report = reports.get(m.id);
    // Words between steps are not the answer yet.
    const passing = Array.isArray(rows[idx + 1]);
    const handover = switchedAt.get(idx);
    const reply = (
      <div className="min-w-0">
        {handover && (
          <div className="mb-3 flex items-center gap-2.5 text-xs text-faint">
            <span className="h-px flex-1 bg-line" />
            <span>Switched to {modelName(handover)}</span>
            <span className="h-px flex-1 bg-line" />
          </div>
        )}
        <Markdown content={report?.body ?? m.body} />
        {!passing && <ReplyActions
          message={m}
          versions={answers.get(m.id)}
          latest={!report && !woke && !m.saved && idx === rows.length - 1}
          busy={busy || unconfigured || !ready}
          onRetry={retry}
        >
          <Menu
            label="Save this reply"
            className={iconAction}
            items={[
              { label: 'Save as a note', icon: NotebookText, onSelect: () => void saveNote(m.body, m.id) },
              {
                label: folder ? 'Save as a decision' : 'Edit before saving',
                icon: Scale,
                onSelect: () => w.decision(m.body, m.id),
              },
            ]}
          >
            <Bookmark size={15} />
          </Menu>
        </ReplyActions>}
        {m.remembered && <Remembered changes={m.remembered} />}
        {m.saved && <Saved changes={m.saved} />}
        {m.suggestion && <SaveSuggestion key={m.suggestion.id} offer={m.suggestion} />}
      </div>
    );
    return (
      <div key={m.id} className="space-y-3">
        {report ? <Report report={report}>{reply}</Report> : reply}
        {turnSurfaces && <ChatSurfaces surfaces={turnSurfaces} openArtifact={openArtifact} onOpenToday={onOpenToday} />}
      </div>
    );
  };
  // In the calm screens an answer comes first. The steps and remarks on the
  // way to it fold into one line, and what they made follows it.
  const drawAll = (from: number, to: number) => {
    if (!calm) return rows.slice(from, to).map((m, i) => draw(m, from + i));
    const out: React.ReactNode[] = [];
    const step = (i: number) => Array.isArray(rows[i]);
    const byBreeze = (i: number) => {
      const m = rows[i];
      return Array.isArray(m) || (m.role === 'assistant' && !reports.has(m.id));
    };
    for (let i = from; i < to; ) {
      if (!byBreeze(i)) {
        out.push(draw(rows[i], i++));
        continue;
      }
      let end = i;
      while (end < to && byBreeze(end)) end++;
      let folded = i;
      for (let j = i; j < end; j++) if (step(j)) folded = j + 1;
      // Without a last word, the latest remark is the best answer there is.
      let answer = folded;
      if (folded === end) for (let j = i; j < end; j++) if (!step(j)) answer = j;
      const parts: typeof rows = [];
      const made: React.ReactNode[] = [];
      for (let j = i; j < folded; j++) {
        const m = rows[j];
        if (Array.isArray(m)) {
          const calls = m.filter((call) => !startedTask(call) && !hasReceipt(call, receipts) && call.tool_name !== 'show');
          if (calls.length) parts.push(calls);
          const saved = m.flatMap((call) => call.saved ?? []);
          if (saved.length) made.push(<Saved key={'saved-' + j} changes={saved} />);
          for (const call of m) if (startedTask(call)) made.push(<StartedTask key={call.id} id={startedTask(call)!} text={call.body} />);
        } else if (j !== answer) parts.push(m);
        const seen = surfaces.get(j);
        if (seen && j !== answer) made.push(<ChatSurfaces key={'made-' + j} surfaces={seen} openArtifact={openArtifact} onOpenToday={onOpenToday} />);
      }
      if (parts.some(Array.isArray)) out.push(<Work key={'work-' + i} parts={parts} />);
      else for (const m of parts) if (!Array.isArray(m)) out.push(<Markdown key={m.id} content={m.body} />);
      if (answer < folded) out.push(draw(rows[answer], answer));
      for (let j = folded; j < end; j++) out.push(draw(rows[j], j));
      if (made.length) out.push(<div key={'after-' + i} className="space-y-3">{made}</div>);
      i = end;
    }
    return out;
  };
  const live = (
    <>
      <LiveReply
        reply={reply}
        activity={activity}
        liveOutput={liveOutput}
        busy={busy}
        busySince={busySince}
        unanswered={unanswered}
        retry={<RetryMenu busy={busy || unconfigured || !ready} onRetry={retry} />}
      />
      <Waiting messages={waiting} busy={busy} laterOnly={provider === 'agy'} onTakeBack={onTakeBack} onSend={onSendWaiting} />
    </>
  );
  const inlineHome = calm && empty && !workView;
  const composerSection = (
    <div
      className={
        inlineHome
          ? 'w-full'
          : 'max-h-[70%] shrink-0 overflow-y-auto px-3 pt-1 pb-safe sm:px-5 ' + (welcome ? 'welcome-composer' : '')
      }
    >
      <div className={inlineHome ? 'space-y-2.5' : 'mx-auto max-w-3xl space-y-2.5 pb-2'}>
        {approvals.map((a) => (
          <ApprovalCard key={a.id} item={a} busy={approvalBusy} onResolve={onResolveApproval} />
        ))}
        {drafts.failed && ready && (
          <p role="alert" className="text-xs text-danger">
            Could not save the draft on this device. Keep this page open.
          </p>
        )}
        {drafts.checking && ready && (
          <p role="status" className="text-xs text-dim">
            Checking delivery…
          </p>
        )}
        {drafts.draft.recovered && (
          <div className="text-sm text-dim">
            A previous message was not delivered.{' '}
            <button
              className="link"
              onClick={() =>
                drafts.update({
                  text: [drafts.draft.recovered?.text, drafts.text.get()].filter(Boolean).join('\n'),
                  files: drafts.draft.recovered?.files,
                  recovered: undefined,
                })
              }
            >
              Add it to this draft
            </button>
          </div>
        )}
        {!!drafts.draft.files?.length && !attachments.length && (
          <p className="text-xs text-accent">
            Please reattach {drafts.draft.files.join(', ')}.{' '}
            <button className="link" onClick={() => drafts.update({ files: [] })}>
              Dismiss
            </button>
          </p>
        )}
        {calm && (hasStudioContext || (place && !unconfigured)) && (
          <div className="flex flex-wrap items-center gap-1.5">
            {contextBar}
            {place && !unconfigured && <Access bare folder={place} provider={provider} disabled={!ready} onOpenChanges={onOpenChanges} />}
          </div>
        )}
        {!calm && (
          <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
            {folderPick}
            {place && !unconfigured && <Access folder={place} provider={provider} disabled={!ready} onOpenChanges={onOpenChanges} />}
            {!welcome && <div className="ml-auto min-w-0">{contextBar}</div>}
          </div>
        )}
        <AttachedNotes notes={notes} onChange={onNotes} />
        <NotePicker open={pickingNotes} onClose={() => setPickingNotes(false)} attached={notes.map((n) => n.id)} onChange={onNotes} />
        {!!attachments.length && (
          <div className="flex flex-wrap gap-2">
            {attachments.map((att, i) => (
              <div
                key={`${att.name}-${i}`}
                className="flex items-center gap-2 rounded-xl border border-line bg-surface px-2.5 py-1.5 text-xs text-ink"
              >
                {att.previewUrl ? (
                  <img src={att.previewUrl} alt={att.name} className="h-8 w-8 rounded-md object-cover" />
                ) : (
                  <FileText className="h-4 w-4 shrink-0 text-dim" />
                )}
                <span className="max-w-44 truncate">{att.name}</span>
                <button
                  type="button"
                  aria-label={`Remove ${att.name}`}
                  onClick={() => {
                    const next = attachments.filter((_, idx) => idx !== i);
                    setAttachments(next);
                    drafts.update({ files: next.map((a) => a.name) });
                  }}
                  className="rounded p-0.5 text-faint hover:bg-hover hover:text-ink"
                >
                  <X className="h-3.5 w-3.5" />
                </button>
              </div>
            ))}
          </div>
        )}
        <input
          ref={fileInputRef}
          type="file"
          multiple
          accept="image/*,.pdf,.txt,.md,.markdown,.csv,.json,.yaml,.yml,.log,.ics"
          className="hidden"
          onChange={(e) => {
            if (e.target.files?.length) void addFiles(e.target.files);
            e.target.value = '';
          }}
        />
        <div className="composer rounded-2xl border border-edge bg-surface p-2 transition focus-within:border-primary/70">
          <ComposerInput
            calm={calm}
            drafts={drafts}
            composerRef={composerRef}
            commands={busy || !ready ? [] : commands}
            onCommand={runCommand}
            commandNote={agent && !place ? modelName({ provider: provider!, model: '' }) + '’s own commands work once this chat is in a folder.' : ''}
            welcome={welcome || inlineHome}
            alongside={alongside}
            workShown={!!workView}
            busy={busy}
            artifact={artifact}
            addFiles={addFiles}
            send={send}
          />
          <div className="flex items-center gap-0.5">
            <Menu
              label="Add files or notes"
              className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl text-dim transition hover:bg-hover hover:text-ink disabled:opacity-40"
              items={[
                {
                  label: 'Photo or file',
                  icon: Paperclip,
                  disabled: attachments.length >= MAX_ATTACHMENTS,
                  onSelect: () => fileInputRef.current?.click(),
                },
                { label: 'Notes', icon: NotebookText, disabled: busy, onSelect: () => setPickingNotes(true) },
                ...(onPickFolder && linkedFolders.length
                  ? linkedFolders.map((f, i) => ({
                      label: 'Work in ' + w.folderTitle(f.name),
                      note: f.path,
                      icon: FolderOpen,
                      checked: f.name === place,
                      divided: i === 0,
                      disabled: busy,
                      onSelect: () => onPickFolder(f.name),
                    }))
                  : []),
              ]}
            >
              <Plus className="h-5 w-5" />
            </Menu>
            {model && (
              <button
                type="button"
                aria-label={'Change model. Now using ' + modelName(model) + effort}
                title="Change model"
                disabled={switching}
                className="inline-flex h-9 min-w-0 items-center gap-1 rounded-xl px-2 text-xs font-medium text-dim hover:bg-hover hover:text-ink"
                onClick={() => setPickingModel(true)}
              >
                <span className="truncate">{switching ? 'Switching…' : modelName(model) || 'Choose a model'}</span>
                {!switching && effort && <span className="shrink-0">{effort.trim()}</span>}
                <ChevronDown size={13} className="shrink-0 opacity-70" />
              </button>
            )}
            {!unconfigured && <ToolPicker disabled={busy} value={tools} change={setTools} />}
            <span className="flex-1" />
            {welcome && contextBar}
            <VoiceButton
              disabled={unconfigured || !ready}
              onTranscript={(text, autoSend) => {
                const composer = drafts.text.get();
                const combined = composer.trim() ? `${composer.trim()} ${text}` : text;
                if (autoSend && ready && !navigator.maxTouchPoints) void send(combined);
                else {
                  setComposer(combined);
                  composerRef.current?.focus();
                }
              }}
            />
            {busy && (
              <button
                type="button"
                onClick={onStop}
                className="inline-flex h-9 items-center gap-1.5 rounded-xl bg-danger/15 px-3 text-xs font-semibold text-danger ring-1 ring-danger/35 transition hover:bg-danger/25"
              >
                <Square className="h-3 w-3 fill-current" />
                Stop
              </button>
            )}
            {(!busy || !!drafts.draft.text?.trim() || !!attachments.length) && (
              <button
                type="button"
                disabled={
                  !ready ||
                  !!drafts.draft.pending ||
                  !!drafts.draft.recovered ||
                  (!drafts.draft.text?.trim() && !attachments.length) ||
                  unconfigured
                }
                onClick={() => void send()}
                aria-label="Send message"
                className="send-button ml-1 flex size-9 shrink-0 items-center justify-center rounded-full bg-primary text-on-primary transition hover:bg-primary-hover disabled:bg-active disabled:text-faint"
              >
                <ArrowUp className="h-4 w-4 stroke-[2.5]" />
              </button>
            )}
          </div>
        </div>
        {welcome && !unconfigured && ready && (
          <div className={drafts.draft.text ? 'invisible pointer-events-none' : ''}>
            <Starters
              folder={!!folder}
              pick={(text) => {
                setComposer(text);
                composerRef.current?.focus();
              }}
            />
          </div>
        )}
        <ModelSheet
          open={pickingModel}
          onClose={() => setPickingModel(false)}
          title="Model for this chat"
          current={model}
          effort={model?.effort}
          onEffort={onEffort}
          onPick={onModel}
          onReset={model && !model.default ? () => onModel() : undefined}
        />
        {usingPlan && !(welcome && unconfigured) && (!calm || unconfigured || w.state?.chatgpt?.problem) && (
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-dim">
            {unconfigured ? (
              <button type="button" className="text-accent" onClick={w.settings}>
                Connect ChatGPT in Settings →
              </button>
            ) : (
              <span className="hidden sm:inline">
                Using ChatGPT plan · <ManageUsage />
              </span>
            )}
            {w.state?.chatgpt?.problem && (
              <button type="button" onClick={w.settings} className="text-left text-accent">
                {w.state.chatgpt.problem}
              </button>
            )}
          </div>
        )}
      </div>
    </div>
  );
  return (
    <div
      className={'relative flex min-h-0 flex-1 ' + (dragging ? 'ring-2 ring-inset ring-primary/60' : '')}
      onDragOver={(e) => {
        if (e.dataTransfer?.types?.includes('Files')) {
          e.preventDefault();
          setDragging(true);
        }
      }}
      onDragLeave={(e) => {
        if (e.currentTarget === e.target) setDragging(false);
      }}
      onDrop={(e) => {
        e.preventDefault();
        setDragging(false);
        if (e.dataTransfer?.files?.length) void addFiles(e.dataTransfer.files);
      }}
    >
      {dragging && (
        <div className="pointer-events-none absolute inset-0 z-30 flex items-center justify-center bg-page/80 backdrop-blur-xs">
          <div className="rounded-2xl border border-dashed border-primary/60 bg-primary/10 px-6 py-4 text-sm font-medium text-accent">
            Drop images, PDFs, or text files to attach
          </div>
        </div>
      )}
      <div className="flex min-h-0 min-w-0 flex-1">
        {inlineHome ? (
          <div className="min-h-0 flex-1 overflow-y-auto">
            {start?.(unconfigured, composerSection)}
          </div>
        ) : (
          <>
            {(!workView || alongside) && (
              <div className={'flex min-h-0 min-w-0 flex-col ' + (workView ? 'w-[46%] shrink-0 ' : 'flex-1')}>
                <ChatTranscript sent={sent} empty={empty} calm={calm}>
                  {empty && !calm && (
                    <div className="welcome text-center">
                      <PaperPlane />
                      <h1 className="display-title text-balance text-strong">What’s on your mind?</h1>
                      {unconfigured ? (
                        <button type="button" className="mt-3 text-sm font-medium text-accent" onClick={w.settings}>
                          Choose a model to start chatting →
                        </button>
                      ) : null}
                    </div>
                  )}
                  {calm && !empty ? (
                    <>
                      {latestAt > 0 && <div className="space-y-6">{drawAll(0, latestAt)}</div>}
                      <div data-latest className="space-y-6 pb-4">
                        {drawAll(Math.max(0, latestAt), rows.length)}
                        {live}
                      </div>
                    </>
                  ) : (
                    <>
                      {drawAll(0, rows.length)}
                      {live}
                    </>
                  )}
                </ChatTranscript>
                {composerSection}
              </div>
            )}
            {workView && (
              <div className={'flex min-h-0 min-w-0 flex-1 flex-col ' + (alongside ? 'border-l border-line' : '')}>
                {workView}
                {!alongside && composerSection}
              </div>
            )}
          </>
        )}
      </div>
    </div>
  );
}

/** Breeze runs its own commands. Those from an agent are sent to it. */
type SlashCommand = { name: string; label: string; hint?: string; from?: string; run?: () => void };

function ComposerInput({
  commands, onCommand, commandNote, calm,
  drafts, composerRef, welcome, alongside, workShown, busy, artifact, addFiles, send,
}: {
  drafts: ReturnType<typeof useDraft>;
  commands: SlashCommand[];
  /** Runs a command, or only completes its name. */
  onCommand: (command: SlashCommand, complete?: boolean) => void;
  commandNote: string;
  calm: boolean;
  composerRef: React.RefObject<HTMLTextAreaElement | null>;
  welcome: boolean;
  alongside: boolean;
  workShown: boolean;
  busy: boolean;
  artifact?: string;
  addFiles: (files: File[]) => Promise<void>;
  send: () => Promise<void>;
}) {
  const composer = useSyncExternalStore(drafts.text.subscribe, drafts.text.get);
  const [cursor, setCursor] = useState(0);
  const [dismissed, dismiss] = useState(false);
  const matches = !dismissed && /^\/(effort )?[\w.:-]*$/i.test(composer)
    ? commands.filter((c) => c.name.startsWith(composer.toLowerCase()) && c.name.includes(' ') === composer.includes(' ')).sort((a, b) => +(b.name === composer) - +(a.name === composer))
    : [];
  const hint = composer === '/' ? commandNote : commands.find((c) => c.name + ' ' === composer)?.hint;
  const selected = matches[cursor] ?? matches[0];
  const highlighted = useRef<HTMLButtonElement>(null);
  useLayoutEffect(() => {
    highlighted.current?.scrollIntoView({ block: 'nearest' });
  }, [cursor, composer]);
  useLayoutEffect(() => {
    const el = composerRef.current;
    if (!el) return;
    el.style.height = 'auto';
    el.style.height = el.scrollHeight + 'px';
  }, [composer, alongside, workShown]);
  return (
    <div className="field">
      {selected && (
        <div role="listbox" aria-label="Slash commands" id="slash-commands" className="mb-1 max-h-[26dvh] overflow-auto sm:max-h-[clamp(8rem,70dvh-14rem,28rem)] border-b border-line pb-2">
          {matches.map((c, i) => (
            <Fragment key={c.name}>
              {c.from && c.from !== matches[i - 1]?.from && (
                <div role="presentation" className="px-3 pt-3 pb-1 text-xs text-faint">
                  {c.from}
                </div>
              )}
              <button
                type="button"
                role="option"
                id={'cmd-' + c.name.slice(1).replace(' ', '-')}
                ref={selected === c ? highlighted : null}
                aria-selected={selected === c}
                title={c.from ? c.label : undefined}
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => onCommand(c)}
                className={'flex w-full items-center gap-3 rounded-xl px-3 py-2 text-left text-sm hover:bg-hover ' + (selected === c ? 'bg-active' : '')}
              >
                <span className="min-w-20 shrink-0 font-medium text-ink">{c.name}</span>
                <span className="min-w-0 truncate text-dim">{c.label}</span>
              </button>
            </Fragment>
          ))}
        </div>
      )}
      {hint && <div className="truncate px-2 pb-1 text-xs text-faint">{hint}</div>}
      <textarea
        ref={composerRef}
        aria-controls={selected ? 'slash-commands' : undefined}
        aria-activedescendant={selected ? 'cmd-' + selected.name.slice(1).replace(' ', '-') : undefined}
        rows={welcome ? 2 : 1}
        value={composer}
        onChange={(e) => {
          dismiss(false);
          setCursor(0);
          drafts.update({ text: e.target.value });
        }}
        onPaste={(e) => {
          const files: File[] = [];
          for (const item of Array.from(e.clipboardData?.items || [])) {
            if (item.kind === 'file') {
              const f = item.getAsFile();
              if (f) files.push(f);
            }
          }
          if (files.length) {
            e.preventDefault();
            void addFiles(files);
          }
        }}
        onKeyDown={(e) => {
          if (e.nativeEvent.isComposing) return;
          if (selected && !e.shiftKey) {
            if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
              e.preventDefault();
              setCursor((cursor + (e.key === 'ArrowDown' ? 1 : -1) + matches.length) % matches.length);
              return;
            }
            if (e.key === 'Escape') {
              e.preventDefault();
              dismiss(true);
              return;
            }
            if (e.key === 'Enter' || e.key === 'Tab') {
              e.preventDefault();
              onCommand(selected, e.key === 'Tab');
              return;
            }
          }
          if (e.key === 'Enter' && !e.shiftKey && (!window.matchMedia('(pointer: coarse)').matches || e.ctrlKey || e.metaKey)) {
            e.preventDefault();
            void send();
          }
        }}
        placeholder={
          busy
            ? 'Add something while Breeze works…'
            : artifact
              ? `Ask Breeze, or change ${artifact}…`
              : 'Ask anything…  / for commands'
        }
        aria-label="Message Breeze"
        className="block max-h-36 min-h-9 w-full resize-none bg-transparent px-2 py-1.5 text-base sm:text-[15px] text-ink placeholder:text-faint focus:outline-none"
      />
    </div>
  );
}

function LiveReply({
  reply, activity, liveOutput, busy, busySince, unanswered, retry,
}: {
  reply: ReturnType<typeof createReply>;
  activity: string;
  liveOutput?: string;
  busy: boolean;
  busySince: number | null;
  unanswered: boolean;
  retry: React.ReactNode;
}) {
  const draft = useSyncExternalStore(reply.subscribe, reply.get);
  const [elapsedSec, setElapsedSec] = useState(0);
  const thinking = !draft && busySince !== null;
  useEffect(() => {
    if (!thinking) return;
    const update = () => setElapsedSec(Math.floor((Date.now() - busySince) / 1000));
    update();
    const id = setInterval(update, 500);
    return () => clearInterval(id);
  }, [thinking, busySince]);
  return (
    <>
      {unanswered && !draft && (
        <div className="flex items-center justify-end gap-x-2 text-xs text-dim">
          <span>No reply yet. Check for completed actions before retrying.</span>
          {retry}
        </div>
      )}

      {(busy || draft || activity) && (
        <div className="min-w-0 space-y-2">
          {draft ? (
            <>
              <Markdown content={draft} />
              <span className="inline-block h-4 w-1.5 animate-pulse rounded-sm bg-primary align-middle" />
            </>
          ) : (
            <>
              <div className="inline-flex items-center gap-2 text-sm text-dim">
                <Loader2 size={15} className="animate-spin text-faint" />
                <span>{activity || 'Thinking…'}</span>
                {elapsedSec > 0 && <span className="text-faint tabular-nums">{elapsedSec}s</span>}
              </div>
              {liveOutput && (
                <pre className="max-h-40 overflow-auto rounded-xl border border-line bg-well px-3 py-2 font-mono text-xs leading-5 whitespace-pre-wrap text-soft">
                  {liveOutput}
                </pre>
              )}
            </>
          )}
        </div>
      )}
    </>
  );
}
