import type { useDraft } from '../lib/useDraft';
import { useWorkspace } from '../lib/workspace';
import type { createReply } from '../lib/reply';
import { useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore } from 'react';
import {
  ArrowDown,
  ArrowUp,
  Bookmark,
  ChevronDown,
  FileText,
  Loader2,
  NotebookText,
  Paperclip,
  Plus,
  Scale,
  Square,
  X,
} from 'lucide-react';
import type { ApprovalItem, AttachmentInput, ChatMessage, ModelChoice, NoteRef } from '../lib/api';
import { ApprovalCard, JobCard, JobReportCard } from '../components/Cards';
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
import { isAgent, installedAgents, modelName } from '../lib/models';
import { inChat } from '../lib/notes';
import { VoiceButton } from '../components/VoiceButton';
import {
  conversationJobs,
  answerVersions,
  conversationRows,
  activityTargets,
  hasReceipt,
  inlineSurfaces,
  nearLatest,
  savedTargets,
} from '../lib/chat';

type PendingAttachment = AttachmentInput & { previewUrl?: string };

const MAX_ATTACHMENTS = 4;

function readFileAsAttachment(file: File): Promise<PendingAttachment> {
  return new Promise((resolve, reject) => {
    const isImage = file.type.startsWith('image/');
    const isPDF = file.type === 'application/pdf' || file.name.toLowerCase().endsWith('.pdf');
    if (isImage && file.size > 4 * 1024 * 1024) {
      reject(new Error(`${file.name} exceeds the 4 MiB image limit`));
      return;
    }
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

function Activity({ calls }: { calls: ChatMessage[] }) {
  const w = useWorkspace();
  const { notes, artifacts } = activityTargets(calls);
  const failed = calls.filter((c) => c.tool_error).length;
  const summary =
    calls.length === 1 ? calls[0].body : calls.length + ' tool calls' + (failed ? ' · ' + failed + ' declined or failed' : '');
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 break-words text-xs text-dim">
      {calls.length === 1 ? (
        <span>{summary}</span>
      ) : (
        <details className="min-w-0">
          <summary className="cursor-pointer hover:text-ink">{summary}</summary>
          <ol className="space-y-1 border-l border-line pl-3 mt-2">
            {calls.map((c) => (
              <li className={c.tool_error ? 'text-accent' : ''} key={c.id}>
                {c.body}
              </li>
            ))}
          </ol>
        </details>
      )}
      {w.notes
        .filter((n) => inChat(n) && notes.has(n.id))
        .map((n) => (
          <button type="button" key={n.id} className="text-left link" onClick={() => w.openNote(n.id)}>
            {n.title} →
          </button>
        ))}
      {w.state?.artifacts
        .filter((a) => artifacts.has(a.slug))
        .map((a) => (
          <button type="button" key={a.slug} className="text-left link" onClick={() => w.openArtifact(a.slug)}>
            {a.title} →
          </button>
        ))}
    </div>
  );
}

function ChatTranscript({ empty, sent, children }: { empty: boolean; sent: number; children: React.ReactNode }) {
  const transcript = useRef<HTMLDivElement>(null);
  const content = useRef<HTMLDivElement>(null);
  const following = useRef(true);
  const lastTop = useRef(0);
  const [showJump, setShowJump] = useState(false);

  useLayoutEffect(() => {
    const view = transcript.current!;
    // Remember proximity from before the layout changed. A single update
    // (history loading, a large token batch or an image) can exceed 80px.
    const follow = () => {
      if (following.current) view.scrollTop = view.scrollHeight;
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
    transcript.current!.scrollTop = transcript.current!.scrollHeight;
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
          if (nearLatest(view)) following.current = true;
          else if (view.scrollTop < lastTop.current) following.current = false;
          lastTop.current = view.scrollTop;
          setShowJump(!following.current);
        }}
        className={empty ? 'flex h-full flex-col justify-end overflow-auto px-5 pb-6' : 'h-full overflow-y-auto px-4 py-6'}
      >
        <div ref={content} className="mx-auto w-full max-w-3xl space-y-6">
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
            view.scrollTop = view.scrollHeight;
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
  messages,
  folder,
  ready,
  workView,
  hasTarget,
  alongside,
  agentAccess,
  contextBar,
  drafts,
  busy,
  reply,
  activity,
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
  onStop,
  onCancelJob,
  onResolveApproval,
  onOpenToday,
  onNewChat,
  onLibrary,
}: {
  messages: ChatMessage[];
  folder: string;
  ready: boolean;
  workView?: React.ReactNode;
  hasTarget: boolean;
  alongside: boolean;
  agentAccess?: { label: string; auto: boolean; change: (auto: boolean) => void };
  contextBar: React.ReactNode;
  drafts: ReturnType<typeof useDraft>;
  busy: boolean;
  reply: ReturnType<typeof createReply>;
  activity: string;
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
  onStop: () => void;
  onCancelJob: (id: string) => void;
  onResolveApproval: (id: string, approved: boolean, edit?: string, always?: boolean) => void;
  onOpenToday: () => void;
  onNewChat: () => void;
  onLibrary: () => void;
}) {
  const w = useWorkspace();
  const [sent, setSent] = useState(0);
  const model = w.state?.chat_model;
  const provider = model?.provider ?? w.state?.settings.provider;
  const agent = isAgent(provider);
  const available = installedAgents(w.state?.workers ?? []).filter((w) => w.chat);
  const usingPlan = provider === 'chatgpt';
  const unconfigured =
    !provider ||
    (agent && !available.some((w) => w.id === provider)) ||
    (usingPlan && (!w.state?.chatgpt?.active || !model?.model)) ||
    (provider === 'openrouter' && !w.state?.settings.has_openrouter_api_key);
  const composerRef = useRef<HTMLTextAreaElement | null>(null);
  const setComposer = (text: string) => drafts.update({ text });
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const [pickingNotes, setPickingNotes] = useState(false);
  const [pickingModel, setPickingModel] = useState(false);
  const [attachments, setAttachments] = useState<PendingAttachment[]>([]);
  const [dragging, setDragging] = useState(false);

  const [chosen, setTools] = useState<string[]>();
  const tools = chosen ?? chatDefaults(w.state?.mcp);
  const chatTools = (p = provider) => (isAgent(p) ? [] : tools);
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
  const commands: SlashCommand[] = [
    { name: '/model', label: 'Switch model', run: () => setPickingModel(true) },
    { name: '/new', label: 'New chat' + (folder ? ' in this project' : ''), run: onNewChat },
    { name: '/library', label: 'Browse folders and documents', run: onLibrary },
    { name: '/search', label: 'Find a chat or document', run: () => { window.location.hash = 'search'; } },
    { name: '/today', label: 'Open Today', run: onOpenToday },
    { name: '/settings', label: 'Open Settings', run: w.settings },
    { name: '/notes', label: 'Attach notes', run: () => setPickingNotes(true) },
    { name: '/attach', label: 'Choose a file', run: () => fileInputRef.current?.click() },
  ];
  const runCommand = (command: SlashCommand) => {
    if (drafts.draft.pending || drafts.draft.recovered || busy || !ready) return;
    setComposer('');
    command.run();
  };
  const send = async (overrideText?: string) => {
    const t = (overrideText ?? drafts.text.get()).trim();
    const command = commands.find((c) => c.name === t.toLowerCase());
    if (command) return runCommand(command);
    if (t === '/') return composerRef.current?.focus();
    const pending = attachments;
    if (!ready || drafts.draft.pending || drafts.draft.recovered || (!t && !pending.length) || busy || unconfigured) return;
    const payload = pending.map(({ name, media_type, data }) => ({ name, media_type, data }));
    setSent((n) => n + 1);
    if (await onSend(t, chatTools(), payload)) setAttachments([]);
    composerRef.current?.focus();
  };
  const empty = !messages.length && !busy && !workView;
  const welcome = empty && !hasTarget && !artifact && !notes.length && !approvals.length && !attachments.length;
  const { cards, reports, visible } = conversationJobs(messages, w.state?.jobs ?? []);
  const rows = conversationRows(visible);
  const surfaces = inlineSurfaces(rows);
  const receipts = savedTargets(visible);
  const answers = answerVersions(visible, new Set(reports.keys()));
  const retry = (m?: ModelChoice) => {
    setSent((n) => n + 1);
    onRetry(chatTools(m?.provider), m);
  };
  const edit = async (id: string, text: string) => {
    setSent((n) => n + 1);
    return onEdit(id, text, chatTools());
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
      <div className="flex min-w-0 flex-1 flex-col">
        <div className="flex min-h-0 flex-1">
          {workView}
          {(!workView || alongside) && (
            <div className={'flex min-w-0 ' + (workView ? 'w-[42%] shrink-0 border-l border-line' : 'flex-1')}>
              <ChatTranscript sent={sent} empty={empty}>
                {empty && (
                  <div className="welcome text-center">
                    <PaperPlane />
                    <h1 className="display-title text-balance text-strong">{folder ? w.folderTitle(folder) : 'What’s on your mind?'}</h1>
                    {unconfigured ? (
                      <button type="button" className="mt-3 text-sm font-medium text-accent" onClick={w.settings}>
                        Choose a model to start chatting →
                      </button>
                    ) : agent ? (
                      <p className="mt-2 text-xs text-dim">{modelName(model)} · Chat with text and shared documents</p>
                    ) : null}
                  </div>
                )}
                {rows.map((m, idx) => {
                  const turnSurfaces = surfaces.get(idx);
                  if (Array.isArray(m)) {
                    const calls = m.filter((call) => !cards.has(call.id) && !hasReceipt(call, receipts));
                    const saved = m.flatMap((call) => call.saved ?? []);
                    if (!calls.length && !saved.length && !turnSurfaces && !m.some((call) => cards.has(call.id))) return null;
                    return (
                      <div key={m[0].id} className="space-y-3">
                        {calls.length > 0 && <Activity calls={calls} />}
                        {saved.length > 0 && <Saved changes={saved} />}
                        {m.map((call) => {
                          const job = cards.get(call.id);
                          return job && <JobCard key={job.id} job={job} compact onCancel={onCancelJob} />;
                        })}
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
                  const reply = (
                    <div className="min-w-0">
                      <Markdown content={report?.body ?? m.body} />
                      <ReplyActions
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
                      </ReplyActions>
                      {m.remembered && <Remembered changes={m.remembered} />}
                      {m.saved && <Saved changes={m.saved} />}
                      {m.suggestion && <SaveSuggestion key={m.suggestion.id} offer={m.suggestion} />}
                    </div>
                  );
                  return (
                    <div key={m.id} className="space-y-3">
                      {report ? <JobReportCard report={report}>{reply}</JobReportCard> : reply}
                      {turnSurfaces && <ChatSurfaces surfaces={turnSurfaces} openArtifact={openArtifact} onOpenToday={onOpenToday} />}
                    </div>
                  );
                })}

                <LiveReply
                  reply={reply}
                  activity={activity}
                  busy={busy}
                  busySince={busySince}
                  unanswered={unanswered}
                  retry={<RetryMenu busy={busy || unconfigured || !ready} onRetry={retry} />}
                />
              </ChatTranscript>
            </div>
          )}
        </div>

        <div className={'max-h-[70%] shrink-0 overflow-y-auto px-3 pt-1 pb-safe sm:px-5 ' + (welcome ? 'welcome-composer' : '')}>
          <div className="mx-auto max-w-3xl space-y-3">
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
            {agent && agentAccess && (
              <div className="flex min-w-0 items-center justify-between gap-2 px-2 py-1 text-xs text-dim">
                <span className="truncate" title={agentAccess.label}>{agentAccess.label}</span>
                <select
                  aria-label="Agent permissions"
                  title="The selected agent reviews actions in auto mode. It may still ask for permission."
                  className={'shrink-0 cursor-pointer rounded-lg bg-page px-2 py-1 hover:text-ink ' + (agentAccess.auto ? 'text-accent' : '')}
                  disabled={busy || !ready}
                  value={agentAccess.auto ? 'auto' : 'ask'}
                  onChange={(event) => agentAccess.change(event.target.value === 'auto')}
                >
                  <option value="ask">Ask me</option>
                  <option value="auto">Approve for me</option>
                </select>
              </div>
            )}
            {!welcome && contextBar}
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
              accept={(agent ? '' : 'image/*,') + '.pdf,.txt,.md,.markdown,.csv,.json,.yaml,.yml,.log,.ics'}
              className="hidden"
              onChange={(e) => {
                if (e.target.files?.length) void addFiles(e.target.files);
                e.target.value = '';
              }}
            />
            <div className="composer rounded-[1.4rem] border border-edge bg-surface p-2 transition focus-within:border-primary/70">
              <ComposerInput
                drafts={drafts}
                composerRef={composerRef}
                commands={busy || !ready ? [] : commands}
                onCommand={runCommand}
                welcome={welcome}
                alongside={alongside}
                workShown={!!workView}
                artifact={artifact}
                addFiles={addFiles}
                send={send}
              />
              <div className="flex items-center gap-0.5">
                <Menu
                  label="Add files or notes"
                  disabled={busy}
                  className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl text-dim transition hover:bg-hover hover:text-ink disabled:opacity-40"
                  items={[
                    {
                      label: agent ? 'Text file or PDF' : 'Photo or file',
                      icon: Paperclip,
                      disabled: attachments.length >= MAX_ATTACHMENTS,
                      onSelect: () => fileInputRef.current?.click(),
                    },
                    { label: 'Notes', icon: NotebookText, onSelect: () => setPickingNotes(true) },
                  ]}
                >
                  <Plus className="h-5 w-5" />
                </Menu>
                {model && (
                  <button
                    type="button"
                    aria-label={'Change model. Now using ' + modelName(model)}
                    title="Change model"
                    disabled={switching}
                    className="inline-flex h-9 min-w-0 items-center gap-1 rounded-xl px-2 text-xs text-dim hover:bg-hover hover:text-ink"
                    onClick={() => setPickingModel(true)}
                  >
                    <span className="truncate">{switching ? 'Switching…' : modelName(model) || 'Choose a model'}</span>
                    <ChevronDown size={13} className="shrink-0" />
                  </button>
                )}
                {!unconfigured && !agent && <ToolPicker disabled={busy} value={tools} change={setTools} />}
                <span className="flex-1" />
                {welcome && contextBar}
                {!busy && (
                  <VoiceButton
                    disabled={busy || unconfigured || !ready}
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
                )}
                {busy ? (
                  <button
                    type="button"
                    onClick={onStop}
                    className="inline-flex h-9 items-center gap-1.5 rounded-xl bg-danger/20 px-3 text-xs font-semibold text-danger ring-1 ring-danger/40 transition hover:bg-danger/30"
                  >
                    <Square className="h-3 w-3 fill-current" />
                    Stop
                  </button>
                ) : (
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
                    className="send-button ml-1 flex size-10 shrink-0 items-center justify-center rounded-full bg-primary text-on-primary transition hover:bg-primary-hover disabled:bg-active disabled:text-faint"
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
              onPick={onModel}
              onReset={model && !model.default ? () => onModel() : undefined}
            />
            {usingPlan && !(welcome && unconfigured) && (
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
      </div>
    </div>
  );
}

type SlashCommand = { name: string; label: string; run: () => void };

function ComposerInput({
  commands, onCommand,
  drafts, composerRef, welcome, alongside, workShown, artifact, addFiles, send,
}: {
  drafts: ReturnType<typeof useDraft>;
  commands: SlashCommand[];
  onCommand: (command: SlashCommand) => void;
  composerRef: React.RefObject<HTMLTextAreaElement | null>;
  welcome: boolean;
  alongside: boolean;
  workShown: boolean;
  artifact?: string;
  addFiles: (files: File[]) => Promise<void>;
  send: () => Promise<void>;
}) {
  const composer = useSyncExternalStore(drafts.text.subscribe, drafts.text.get);
  const [cursor, setCursor] = useState(0);
  const [dismissed, dismiss] = useState(false);
  const matches = !dismissed && /^\/[a-z]*$/i.test(composer)
    ? commands.filter((c) => c.name.startsWith(composer.toLowerCase()))
    : [];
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
    <>
      {selected && (
        <div role="listbox" aria-label="Slash commands" id="slash-commands" className="mb-1 max-h-[26dvh] overflow-auto border-b border-line pb-2">
          {matches.map((c) => (
            <button
              type="button"
              role="option"
              id={'cmd-' + c.name.slice(1)}
              key={c.name}
              ref={selected === c ? highlighted : null}
              aria-selected={selected === c}
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => onCommand(c)}
              className={'flex w-full items-center gap-3 rounded-xl px-3 py-2 text-left text-sm hover:bg-hover ' + (selected === c ? 'bg-active' : '')}
            >
              <span className="w-20 font-medium text-ink">{c.name}</span>
              <span className="text-dim">{c.label}</span>
            </button>
          ))}
        </div>
      )}
      <textarea
        ref={composerRef}
        aria-controls={selected ? 'slash-commands' : undefined}
        aria-activedescendant={selected ? 'cmd-' + selected.name.slice(1) : undefined}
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
              onCommand(selected);
              return;
            }
          }
          if (e.key === 'Enter' && !e.shiftKey && (!window.matchMedia('(pointer: coarse)').matches || e.ctrlKey || e.metaKey)) {
            e.preventDefault();
            void send();
          }
        }}
        placeholder={artifact ? `Ask Breeze, or change ${artifact}…` : 'Ask Breeze…  / for commands'}
        aria-label="Message Breeze"
        className="block max-h-36 min-h-9 w-full resize-none bg-transparent px-2 py-1.5 text-base sm:text-[15px] text-ink placeholder:text-faint focus:outline-none"
      />
    </>
  );
}

function LiveReply({
  reply, activity, busy, busySince, unanswered, retry,
}: {
  reply: ReturnType<typeof createReply>;
  activity: string;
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
        <div className="min-w-0">
          {draft ? (
            <>
              <Markdown content={draft} />
              <span className="inline-block h-4 w-1.5 animate-pulse rounded-sm bg-primary align-middle" />
            </>
          ) : (
            <div className="inline-flex items-center gap-2 text-sm text-dim">
              <Loader2 size={15} className="animate-spin text-faint" />
              <span>{activity || 'Thinking…'}</span>
              {elapsedSec > 0 && <span className="text-faint tabular-nums">{elapsedSec}s</span>}
            </div>
          )}
        </div>
      )}
    </>
  );
}
