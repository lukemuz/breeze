import { useWorkspace } from '../lib/workspace';
import { useLayoutEffect, useRef, useState } from 'react';
import {
  ArrowDown,
  ArrowUp,
  Bookmark,
  Bot,
  ChevronDown,
  FileText,
  Loader2,
  NotebookText,
  Paperclip,
  Plus,
  Scale,
  Sparkles,
  Square,
  X,
} from 'lucide-react';
import type { ApprovalItem, AttachmentInput, ChatMessage, ModelChoice, NoteRef } from '../lib/api';
import { ApprovalCard, JobCard, JobReportCard } from '../components/Cards';
import { Markdown } from '../components/Markdown';

import { chatDefaults } from '../lib/connections';
import { ManageUsage } from '../components/ChatGPT';
import { SaveSuggestion } from '../components/SaveSuggestion';
import { FollowBar, WakeDivider } from '../components/Follow';
import { ChatSurfaces } from '../components/ChatSurfaces';
import { ToolPicker } from '../components/ToolPicker';
import { ModelPicker } from '../components/ModelPicker';
import { ReplyActions, RetryButtons } from '../components/ReplyActions';
import { AttachedNotes, NotePicker } from '../components/ChatNotes';
import { Menu } from '../components/Menu';
import { Remembered } from '../components/Remembered';
import { Saved } from '../components/Saved';
import { UserMessage } from '../components/UserMessage';
import { modelName } from '../lib/models';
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
  const { notes, dashboards } = activityTargets(calls);
  const failed = calls.filter((c) => c.tool_error).length;
  const summary =
    calls.length === 1 ? calls[0].body : calls.length + ' tool calls' + (failed ? ' · ' + failed + ' declined or failed' : '');
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 break-words text-xs text-zinc-400">
      {calls.length === 1 ? (
        <span>{summary}</span>
      ) : (
        <details className="min-w-0">
          <summary className="cursor-pointer hover:text-zinc-200">{summary}</summary>
          <ol className="space-y-1 border-l border-white/10 pl-3 mt-2">
            {calls.map((c) => (
              <li className={c.tool_error ? 'text-amber-200' : ''} key={c.id}>
                {c.body}
              </li>
            ))}
          </ol>
        </details>
      )}
      {w.notes
        .filter((n) => inChat(n) && notes.has(n.id))
        .map((n) => (
          <button type="button" key={n.id} className="text-left text-amber-300" onClick={() => w.openNote(n.id)}>
            {n.title} →
          </button>
        ))}
      {w.state?.artifacts
        .filter((a) => dashboards.has(a.slug))
        .map((a) => (
          <button type="button" key={a.slug} className="text-left text-amber-300" onClick={() => w.openArtifact(a.slug)}>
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
          className="absolute bottom-3 left-1/2 inline-flex min-h-10 -translate-x-1/2 items-center gap-2 rounded-full border border-amber-400/40 bg-zinc-900 px-4 text-sm font-medium whitespace-nowrap text-amber-200 shadow-lg shadow-black/50 hover:bg-zinc-800 focus-visible:outline-2 focus-visible:outline-amber-400"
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
  composer,
  setComposer,
  busy,
  draft,
  activity,
  elapsedSec,
  approvals,
  approvalBusy,
  artifactRev,
  onSend,
  onRetry,
  onEdit,
  notes,
  onNotes,
  onModel,
  onStop,
  onCancelJob,
  onResolveApproval,
  onOpenToday,
}: {
  messages: ChatMessage[];
  composer: string;
  setComposer: (s: string) => void;
  busy: boolean;
  draft: string;
  activity: string;
  elapsedSec: number;
  approvals: ApprovalItem[];
  approvalBusy: boolean;
  artifactRev: number;
  onSend: (text: string, tools: string[], attachments: AttachmentInput[]) => Promise<boolean>;
  onRetry: (tools: string[], model?: ModelChoice) => void;
  onEdit: (id: string, text: string, tools: string[]) => Promise<boolean>;
  notes: NoteRef[];
  onNotes: (ids: string[]) => void;
  onModel: (model?: ModelChoice) => void;
  onStop: () => void;
  onCancelJob: (id: string) => void;
  onResolveApproval: (id: string, approved: boolean, edit?: string, always?: boolean) => void;
  onOpenToday: () => void;
}) {
  const w = useWorkspace();
  const [sent, setSent] = useState(0);
  const model = w.state?.chat_model;
  const provider = model?.provider ?? w.state?.settings.provider;
  const usingPlan = provider === 'chatgpt';
  const unconfigured =
    (usingPlan && (!w.state?.chatgpt?.active || !model?.model)) || (provider === 'openrouter' && !w.state?.settings.has_openrouter_api_key);
  const composerRef = useRef<HTMLTextAreaElement | null>(null);
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const notePicker = useRef<HTMLDialogElement | null>(null);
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
    if (added.length) setAttachments((cur) => [...cur, ...added].slice(0, MAX_ATTACHMENTS));
  };
  const send = async (overrideText?: string) => {
    const t = (overrideText ?? composer).trim();
    const pending = attachments;
    if ((!t && !pending.length) || busy || unconfigured) return;
    setComposer('');
    setAttachments([]);
    const payload = pending.map(({ name, media_type, data }) => ({ name, media_type, data }));
    setSent((n) => n + 1);
    if (!(await onSend(t, provider === 'mock' ? [] : tools, payload))) {
      setComposer(t);
      setAttachments(pending);
    }
    composerRef.current?.focus();
  };
  const empty = !messages.length && !busy;
  const { cards, reports, visible } = conversationJobs(messages, w.state?.jobs ?? []);
  const rows = conversationRows(visible);
  const surfaces = inlineSurfaces(rows);
  const receipts = savedTargets(visible);
  const answers = answerVersions(visible, new Set(reports.keys()));
  const retry = (m?: ModelChoice) => {
    setSent((n) => n + 1);
    onRetry(provider === 'mock' ? [] : tools, m);
  };
  const edit = async (id: string, text: string) => {
    setSent((n) => n + 1);
    return onEdit(id, text, provider === 'mock' ? [] : tools);
  };
  const saveNote = async (body: string) => {
    const title = body.trim().split('\n')[0].replace(/^#+\s*/, '').replace(/[*_`]/g, '').slice(0, 60);
    const n = await w.save({ body, title: title || 'Chat note', origin: 'assistant', access: 'private' });
    if (n) w.openNote(n.id);
  };
  const lastQuestion = messages.filter((m) => m.role === 'user').at(-1)?.id;
  const last = rows.at(-1);
  // There is no question to answer again after a message Breeze started.
  const woke = messages.filter((m) => m.role === 'user' || m.role === 'wake').at(-1)?.role === 'wake';
  const unanswered = !busy && !!last && !Array.isArray(last) && last.role === 'user';
  return (
    <div
      className={'relative flex min-h-0 flex-1 ' + (dragging ? 'ring-2 ring-inset ring-amber-400/60' : '')}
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
        <div className="pointer-events-none absolute inset-0 z-30 flex items-center justify-center bg-[#0d0e11]/80 backdrop-blur-xs">
          <div className="rounded-2xl border border-dashed border-amber-400/60 bg-amber-500/10 px-6 py-4 text-sm font-medium text-amber-200">
            Drop images, PDFs, or text files to attach
          </div>
        </div>
      )}
      <div className="flex min-w-0 flex-1 flex-col">
        {w.state?.chat_follow && <FollowBar chat={w.state.session_id} follow={w.state.chat_follow} asking={approvals.length > 0} />}
        <ChatTranscript sent={sent} empty={empty}>
            {empty && (
              <div className="space-y-4 text-center">
                <Sparkles size={26} className="mx-auto text-amber-300" />
                <h1 className="text-3xl font-semibold tracking-tight text-zinc-50 sm:text-4xl">What’s on your mind?</h1>
                {unconfigured ? (
                  <button type="button" className="text-sm text-amber-300" onClick={w.settings}>
                    Choose a model to start chatting →
                  </button>
                ) : (
                  <p className="text-sm text-zinc-400">
                    {provider === 'mock'
                      ? 'Demo mode · replies and checks are simulated.'
                      : 'Think through a decision, look something up, or ask me to keep an eye on something.'}
                  </p>
                )}
              </div>
            )}
            {rows.map((m, idx) => {
              const turnSurfaces = surfaces.get(idx);
              if (Array.isArray(m)) {
                const calls = m.filter((call) => !cards.has(call.id) && !hasReceipt(call, receipts));
                const saved = m.flatMap((call) => call.saved ?? []);
                return (
                  <div key={m[0].id} className="space-y-3">
                    {calls.length > 0 && <Activity calls={calls} />}
                    {saved.length > 0 && <Saved changes={saved} />}
                    {m.map((call) => {
                      const job = cards.get(call.id);
                      return job && <JobCard key={job.id} job={job} compact onCancel={onCancelJob} />;
                    })}
                    {turnSurfaces && (
                      <ChatSurfaces
                        surfaces={turnSurfaces}
                        artifactRev={artifactRev}
                        onOpenToday={onOpenToday}
                      />
                    )}
                  </div>
                );
              }
              if (m.role === 'wake') return <WakeDivider key={m.id} at={m.created_at} />;
              if (m.role === 'user')
                return <UserMessage key={m.id} message={m} latest={m.id === lastQuestion} busy={busy || unconfigured} onEdit={(text) => edit(m.id, text)} />;
              const report = reports.get(m.id);
              const reply = (
                <div className="min-w-0 flex-1">
                  <Markdown content={report?.body ?? m.body} />
                  <ReplyActions
                    message={m}
                    versions={answers.get(m.id)}
                    latest={!report && !woke && !m.saved && idx === rows.length - 1}
                    busy={busy || unconfigured}
                    onRetry={retry}
                  >
                    <Menu
                      label="Save this reply"
                      className="inline-flex min-h-8 items-center gap-1 rounded-lg hover:text-amber-300"
                      items={[
                        { label: 'Save as a note', icon: NotebookText, onSelect: () => void saveNote(m.body) },
                        { label: 'Save as a decision', icon: Scale, onSelect: () => w.decision(m.body) },
                      ]}
                    >
                      <Bookmark size={13} /> Save
                    </Menu>
                  </ReplyActions>
                  {m.remembered && <Remembered changes={m.remembered} />}
                  {m.saved && <Saved changes={m.saved} />}
                  {m.suggestion && <SaveSuggestion key={m.suggestion.id} offer={m.suggestion} />}
                </div>
              );
              return (
                <div key={m.id} className="space-y-3">
                  {report ? (
                    <JobReportCard report={report}>{reply}</JobReportCard>
                  ) : (
                    <div className="flex gap-3">
                      <div className="mt-1 flex h-6 w-6 shrink-0 items-center justify-center rounded-lg bg-amber-500/15 text-amber-400 ring-1 ring-amber-500/25">
                        <Bot className="h-3.5 w-3.5" />
                      </div>
                      {reply}
                    </div>
                  )}
                  {turnSurfaces && (
                    <ChatSurfaces
                      surfaces={turnSurfaces}
                      artifactRev={artifactRev}
                      onOpenToday={onOpenToday}
                    />
                  )}
                </div>
              );
            })}

            {unanswered && (
              <div className="flex flex-wrap items-center justify-end gap-x-4 text-xs text-zinc-400">
                <span>No reply yet.</span>
                <RetryButtons busy={busy || unconfigured} onRetry={retry} />
              </div>
            )}

            {(busy || draft || activity) && (
              <div className="flex gap-3">
                <div className="mt-1 flex h-6 w-6 shrink-0 items-center justify-center rounded-lg bg-amber-500/15 text-amber-400 ring-1 ring-amber-500/25">
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                </div>
                <div className="min-w-0 flex-1">
                  {draft ? (
                    <div>
                      <Markdown content={draft} />
                      <span className="inline-block h-4 w-1.5 animate-pulse rounded-sm bg-amber-400 align-middle" />
                    </div>
                  ) : (
                    <div className="inline-flex items-center gap-2 rounded-full border border-zinc-800 bg-[#14161b] px-3 py-1 text-xs text-zinc-400">
                      <span>{activity || 'Thinking…'}</span>
                      {elapsedSec > 0 && <span className="font-mono text-zinc-500">{elapsedSec}s</span>}
                    </div>
                  )}
                </div>
              </div>
            )}
        </ChatTranscript>

        <div
          className={
            'max-h-[60%] overflow-auto bg-[#0d0e11]/95 px-4 py-3 backdrop-blur ' +
            (empty ? 'mb-[24dvh]' : 'border-t border-zinc-800/70 pb-safe')
          }
        >
          <div className="mx-auto max-w-3xl space-y-3">
            {approvals.map((a) => (
              <ApprovalCard key={a.id} item={a} busy={approvalBusy} onResolve={onResolveApproval} />
            ))}
            <AttachedNotes notes={notes} onChange={onNotes} />
            <NotePicker dialog={notePicker} attached={notes.map((n) => n.id)} onChange={onNotes} />
            {!!attachments.length && (
              <div className="flex flex-wrap gap-2">
                {attachments.map((att, i) => (
                  <div
                    key={`${att.name}-${i}`}
                    className="flex items-center gap-2 rounded-xl border border-zinc-800 bg-[#14161b] px-2.5 py-1.5 text-xs text-zinc-200"
                  >
                    {att.previewUrl ? (
                      <img src={att.previewUrl} alt={att.name} className="h-8 w-8 rounded-md object-cover" />
                    ) : (
                      <FileText className="h-4 w-4 shrink-0 text-amber-300" />
                    )}
                    <span className="max-w-44 truncate">{att.name}</span>
                    <button
                      type="button"
                      aria-label={`Remove ${att.name}`}
                      onClick={() => setAttachments((cur) => cur.filter((_, idx) => idx !== i))}
                      className="rounded p-0.5 text-zinc-500 hover:bg-white/5 hover:text-zinc-200"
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
            <div className="flex items-end gap-1.5 rounded-2xl border border-zinc-800 bg-[#14161b] p-2 pl-2.5 transition focus-within:border-amber-500/50">
              <Menu
                label="Add files or notes"
                disabled={busy}
                className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl text-zinc-400 transition hover:bg-white/5 hover:text-zinc-100 disabled:opacity-40"
                items={[
                  {
                    label: 'Photo or file',
                    icon: Paperclip,
                    disabled: attachments.length >= MAX_ATTACHMENTS,
                    onSelect: () => fileInputRef.current?.click(),
                  },
                  { label: 'Notes', icon: NotebookText, onSelect: () => notePicker.current?.showModal() },
                ]}
              >
                <Plus className="h-5 w-5" />
              </Menu>
              <textarea
                ref={composerRef}
                rows={Math.min(6, Math.max(1, composer.split('\n').length))}
                value={composer}
                onChange={(e) => setComposer(e.target.value)}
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
                  if (e.key === 'Enter' && !e.shiftKey) {
                    e.preventDefault();
                    void send();
                  }
                }}
                placeholder="Ask Breeze…"
                aria-label="Message Breeze"
                className="min-w-0 max-h-36 min-h-[28px] flex-1 resize-none bg-transparent py-1.5 text-sm text-zinc-100 placeholder:text-zinc-500 focus:outline-none"
              />
              {!busy && (
                <VoiceButton
                  disabled={busy || unconfigured}
                  onTranscript={(text, autoSend) => {
                    const combined = composer.trim() ? `${composer.trim()} ${text}` : text;
                    if (autoSend) void send(combined);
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
                  className="inline-flex h-9 items-center gap-1.5 rounded-xl bg-rose-500/20 px-3 text-xs font-semibold text-rose-300 ring-1 ring-rose-500/40 transition hover:bg-rose-500/30"
                >
                  <Square className="h-3 w-3 fill-current" />
                  Stop
                </button>
              ) : (
                <button
                  type="button"
                  disabled={(!composer.trim() && !attachments.length) || unconfigured}
                  onClick={() => void send()}
                  aria-label="Send message"
                  className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-amber-500 text-zinc-950 transition hover:bg-amber-400 disabled:bg-zinc-800 disabled:text-zinc-600"
                >
                  <ArrowUp className="h-4 w-4 stroke-[2.5]" />
                </button>
              )}
            </div>
            <div className="flex flex-wrap items-start gap-x-4 gap-y-1">
              {provider !== 'mock' && (
                <ModelPicker
                  title="Model for this chat"
                  label={'Change model. Now using ' + modelName(model)}
                  current={model}
                  className="inline-flex min-h-8 max-w-full items-center gap-1 text-xs text-zinc-300 hover:text-amber-200"
                  onPick={onModel}
                  onReset={model && !model.default ? () => onModel() : undefined}
                >
                  <span className="truncate">{modelName(model) || 'Choose a model'}</span>
                  <ChevronDown size={13} className="shrink-0" />
                </ModelPicker>
              )}
              {provider !== 'mock' && <ToolPicker disabled={busy} value={tools} change={setTools} />}
            </div>
            {usingPlan && (
              <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-zinc-400">
                {unconfigured ? (
                  <button type="button" className="text-amber-300" onClick={w.settings}>
                    Connect ChatGPT in Settings →
                  </button>
                ) : (
                  <>
                    <span>Using ChatGPT plan</span>
                    <ManageUsage />
                  </>
                )}
                {w.state?.chatgpt?.problem && (
                  <button type="button" onClick={w.settings} className="text-left text-amber-200">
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
