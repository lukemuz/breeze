import { useEffect, useRef, useState } from 'react';
import { ArrowUp, Bot, ExternalLink, LayoutGrid, Loader2, PanelRight, RefreshCw, Sparkles, Square, Target, Terminal, X } from 'lucide-react';
import type { ApprovalItem, ArtifactMeta, BreezeClient, ChatMessage } from '../lib/api';
import { ApprovalCard } from '../components/Cards';
import { ArtifactFrame } from '../components/ArtifactFrame';
import { Markdown } from '../components/Markdown';

const STARTERS = [
  'Watch the Tauri changelog and tell me when v3 ships',
  'Remember: review weekly goals and clear open loops on Friday',
  'Build me a reading-list dashboard',
  'What do you know about me so far?',
];

export function ChatView({
  client,
  messages,
  busy,
  draft,
  activity,
  elapsedSec,
  approvals,
  approvalBusy,
  pinned,
  artifacts,
  artifactRev,
  onSend,
  onStop,
  onResolveApproval,
  onRefreshArtifact,
  onOpenArtifact,
  onOpenGoals,
}: {
  client: BreezeClient;
  messages: ChatMessage[];
  busy: boolean;
  draft: string;
  activity: string;
  elapsedSec: number;
  approvals: ApprovalItem[];
  approvalBusy: boolean;
  pinned: ArtifactMeta[];
  artifacts: ArtifactMeta[];
  artifactRev: number;
  onSend: (text: string) => Promise<boolean>;
  onStop: () => void;
  onResolveApproval: (id: string, approved: boolean) => void;
  onRefreshArtifact: (slug: string) => void;
  onOpenArtifact: (slug?: string) => void;
  onOpenGoals: () => void;
}) {
  const [composer, setComposer] = useState('');
  const [splitSlug, setSplitSlug] = useState<string | null>(null);
  const endRef = useRef<HTMLDivElement | null>(null);
  const composerRef = useRef<HTMLTextAreaElement | null>(null);

  useEffect(() => {
    endRef.current?.scrollIntoView({ behavior: 'smooth', block: 'end' });
  }, [messages.length, draft, activity]);

  const send = async (text?: string) => {
    const t = (text ?? composer).trim();
    if (!t || busy) return;
    setComposer('');
    if (!(await onSend(t)) && text === undefined) setComposer(t);
    composerRef.current?.focus();
  };

  const splitArtifact = artifacts.find((a) => a.slug === splitSlug);

  return (
    <div className="flex min-h-0 flex-1">
      <div className="flex min-w-0 flex-1 flex-col">
        {pinned.length > 0 && (
          <div className="hidden items-center justify-between border-b border-zinc-800/60 px-4 py-2 text-xs text-zinc-400 lg:flex">
            <div className="flex items-center gap-1.5 overflow-x-auto">
              <span className="text-[11px] text-zinc-500">Open beside chat:</span>
              {pinned.map((a) => (
                <button
                  key={a.slug}
                  type="button"
                  onClick={() => setSplitSlug((cur) => (cur === a.slug ? null : a.slug))}
                  className={`inline-flex items-center gap-1.5 rounded-lg px-2.5 py-1 text-[11px] transition ${
                    splitSlug === a.slug ? 'bg-amber-500/20 text-amber-200 ring-1 ring-amber-500/40' : 'bg-zinc-900/80 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-200'
                  }`}
                >
                  <PanelRight className="h-3 w-3" />
                  {a.title}
                </button>
              ))}
            </div>
          </div>
        )}

        <div className="flex-1 overflow-y-auto px-4 py-6">
          <div className="mx-auto max-w-3xl space-y-6">
            {messages.length === 0 && !busy && (
              <div className="flex flex-col items-center justify-center py-14 text-center">
                <div className="flex h-12 w-12 items-center justify-center rounded-2xl bg-gradient-to-br from-amber-500/20 to-orange-500/10 text-amber-400 ring-1 ring-amber-500/30">
                  <Sparkles className="h-6 w-6" />
                </div>
                <h1 className="mt-4 text-xl font-semibold tracking-tight text-zinc-100">Good to see you.</h1>
                <p className="mt-1.5 max-w-md text-sm text-zinc-400">
                  Tell me what to remember, ask me anything, or give me something to keep working on in the background.
                  Your memory stays on this machine as plain Markdown, and you choose the model.
                </p>
                <div className="mt-6 flex flex-wrap justify-center gap-2">
                  {STARTERS.map((p) => (
                    <button
                      key={p}
                      type="button"
                      onClick={() => send(p)}
                      className="rounded-xl border border-zinc-800 bg-[#14161b] px-3.5 py-2 text-left text-xs text-zinc-300 transition hover:border-zinc-700 hover:bg-zinc-800/80 hover:text-zinc-100"
                    >
                      {p}
                    </button>
                  ))}
                </div>
              </div>
            )}

            {messages.map((m) => {
              if (m.role === 'activity') {
                const isArt = m.tool_name === 'artifact_write' || m.tool_name === 'artifact_data_write';
                const isGoal = m.tool_name?.startsWith('goal_');
                return (
                  <div key={m.id} className="flex items-center gap-2 text-xs text-zinc-500">
                    <span className="inline-flex items-center gap-1.5 rounded-full border border-zinc-800 bg-[#14161b] px-2.5 py-1 font-mono text-[11px] text-zinc-400">
                      {isArt ? <LayoutGrid className="h-3 w-3 text-amber-400" /> : isGoal ? <Target className="h-3 w-3 text-amber-400" /> : <Terminal className="h-3 w-3 text-amber-400/80" />}
                      {m.body}
                    </span>
                    {isArt && (
                      <button type="button" onClick={() => onOpenArtifact()} className="text-[11px] font-medium text-amber-400 hover:text-amber-300">
                        Open →
                      </button>
                    )}
                    {isGoal && (
                      <button type="button" onClick={onOpenGoals} className="text-[11px] font-medium text-amber-400 hover:text-amber-300">
                        Goals →
                      </button>
                    )}
                  </div>
                );
              }
              if (m.role === 'user') {
                return (
                  <div key={m.id} className="flex justify-end">
                    <div className="max-w-[82%] rounded-2xl rounded-br-md bg-zinc-800/90 px-4 py-2.5 text-[15px] leading-relaxed whitespace-pre-wrap text-zinc-100">
                      {m.body}
                    </div>
                  </div>
                );
              }
              return (
                <div key={m.id} className="flex gap-3">
                  <div className="mt-1 flex h-6 w-6 shrink-0 items-center justify-center rounded-lg bg-amber-500/15 text-amber-400 ring-1 ring-amber-500/25">
                    <Bot className="h-3.5 w-3.5" />
                  </div>
                  <div className="min-w-0 flex-1">
                    <Markdown content={m.body} />
                  </div>
                </div>
              );
            })}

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
            <div ref={endRef} />
          </div>
        </div>

        <div className="border-t border-zinc-800/70 bg-[#0d0e11]/95 px-4 py-3 backdrop-blur">
          <div className="mx-auto max-w-3xl space-y-3">
            {approvals.map((a) => (
              <ApprovalCard key={a.id} item={a} busy={approvalBusy} onResolve={onResolveApproval} />
            ))}
            <div className="flex items-end gap-2 rounded-2xl border border-zinc-800 bg-[#14161b] p-2 pl-4 transition focus-within:border-amber-500/50">
              <textarea
                ref={composerRef}
                rows={1}
                value={composer}
                onChange={(e) => setComposer(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' && !e.shiftKey) {
                    e.preventDefault();
                    send();
                  }
                }}
                placeholder="Ask, remember, or say “keep an eye on…”"
                className="max-h-36 min-h-[28px] flex-1 resize-none bg-transparent py-1.5 text-sm text-zinc-100 placeholder:text-zinc-500 focus:outline-none"
              />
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
                  disabled={!composer.trim()}
                  onClick={() => send()}
                  aria-label="Send message"
                  className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-amber-500 text-zinc-950 transition hover:bg-amber-400 disabled:bg-zinc-800 disabled:text-zinc-600"
                >
                  <ArrowUp className="h-4 w-4 stroke-[2.5]" />
                </button>
              )}
            </div>
          </div>
        </div>
      </div>

      {splitArtifact && (
        <div className="hidden w-[48%] shrink-0 flex-col border-l border-zinc-800/80 bg-[#0d0e11] lg:flex">
          <div className="flex items-center justify-between border-b border-zinc-800/80 bg-[#111318] px-3.5 py-2">
            <span className="truncate text-xs font-semibold text-zinc-200">{splitArtifact.title}</span>
            <div className="flex items-center gap-1.5">
              <button
                type="button"
                disabled={busy}
                onClick={() => onRefreshArtifact(splitArtifact.slug)}
                className="inline-flex items-center gap-1 rounded-lg border border-zinc-800 bg-zinc-900 px-2 py-1 text-[11px] text-zinc-300 hover:border-zinc-700 disabled:opacity-40"
              >
                <RefreshCw className="h-3 w-3" />
                Refresh
              </button>
              <button type="button" onClick={() => onOpenArtifact(splitArtifact.slug)} className="rounded-lg p-1 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100" title="Open full size">
                <ExternalLink className="h-3.5 w-3.5" />
              </button>
              <button type="button" onClick={() => setSplitSlug(null)} className="rounded-lg p-1 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100" aria-label="Close">
                <X className="h-3.5 w-3.5" />
              </button>
            </div>
          </div>
          <ArtifactFrame client={client} slug={splitArtifact.slug} title={splitArtifact.title} rev={artifactRev} />
        </div>
      )}
    </div>
  );
}
