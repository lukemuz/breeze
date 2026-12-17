import { useWorkspace } from '../lib/workspace';
import { useEffect, useRef, useState } from 'react';
import { ArrowUp, Bot, Loader2, Sparkles, Square } from 'lucide-react';
import type { ApprovalItem, ChatMessage } from '../lib/api';
import { ApprovalCard } from '../components/Cards';
import { Markdown } from '../components/Markdown';

import { chatDefaults } from '../lib/connections';
import { ManageUsage } from '../components/ChatGPT';
import { ToolPicker } from '../components/ToolPicker';
import { conversationRows, activityTargets } from '../lib/chat';

function Activity({ calls }: { calls: ChatMessage[] }) {
  const w = useWorkspace();
  const { goals, dashboards } = activityTargets(calls);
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
        .filter(
          (n) => n.access === 'general' && calls.some((c) => c.tool_name === 'notebook_propose' && !c.tool_error && c.target === n.id),
        )
        .map((n) => (
          <button type="button" key={n.id} className="text-left text-amber-300" onClick={() => w.openNote(n.id)}>
            {n.title} →
          </button>
        ))}
      {w.state?.goals
        .filter((g) => goals.has(g.id))
        .map((g) => (
          <button type="button" key={g.id} className="text-left text-amber-300" onClick={() => w.openGoal(g.id)}>
            {g.title} →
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

export function ChatView({
  mainChat,
  messages,
  composer,
  setComposer,
  busy,
  draft,
  activity,
  elapsedSec,
  approvals,
  approvalBusy,
  onSend,
  onStop,
  onResolveApproval,
}: {
  mainChat: boolean;
  messages: ChatMessage[];
  composer: string;
  setComposer: (s: string) => void;
  busy: boolean;
  draft: string;
  activity: string;
  elapsedSec: number;
  approvals: ApprovalItem[];
  approvalBusy: boolean;
  onSend: (text: string, tools: string[]) => Promise<boolean>;
  onStop: () => void;
  onResolveApproval: (id: string, approved: boolean, edit?: string) => void;
}) {
  const w = useWorkspace();
  const usingPlan = w.state?.settings.provider === 'chatgpt';
  const unconfigured =
    (usingPlan && !w.state?.chatgpt?.model) || (w.state?.settings.provider === 'openrouter' && !w.state.settings.has_openrouter_api_key);
  const endRef = useRef<HTMLDivElement | null>(null);
  const composerRef = useRef<HTMLTextAreaElement | null>(null);

  useEffect(() => {
    endRef.current?.scrollIntoView({ behavior: 'smooth', block: 'end' });
  }, [messages.length, draft, activity]);

  const [chosen, setTools] = useState<string[]>();
  const tools = chosen ?? chatDefaults(w.state?.mcp, mainChat);
  const send = async () => {
    const t = composer.trim();
    if (!t || busy || unconfigured) return;
    setComposer('');
    if (!(await onSend(t, w.state?.settings.provider === 'mock' ? [] : tools))) setComposer(t);
    composerRef.current?.focus();
  };
  const empty = !messages.length && !busy;
  return (
    <div className="flex min-h-0 flex-1">
      <div className="flex min-w-0 flex-1 flex-col">
        <div className={empty ? 'flex min-h-0 flex-1 flex-col justify-end overflow-auto px-5 pb-6' : 'flex-1 overflow-y-auto px-4 py-6'}>
          <div className="mx-auto w-full max-w-3xl space-y-6">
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
                    {w.state?.settings.provider === 'mock'
                      ? 'Demo mode · replies and checks are simulated.'
                      : 'Think through a decision, look something up, or ask me to keep watch.'}
                  </p>
                )}
              </div>
            )}
            {conversationRows(messages).map((m) => {
              if (Array.isArray(m)) return <Activity key={m[0].id} calls={m} />;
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
                    <details className="mt-2 text-xs text-zinc-500">
                      <summary className="inline-block cursor-pointer hover:text-amber-300">Save…</summary>
                      <div className="flex items-baseline gap-1">
                        <button
                          type="button"
                          className="mt-2 text-xs text-zinc-400 hover:text-amber-300"
                          onClick={async () => {
                            const n = await w.save({
                              body: m.body,
                              title:
                                m.body
                                  .split('\n')[0]
                                  .replace(/^#+\s*/, '')
                                  .slice(0, 60) || 'Chat note',
                              origin: 'assistant',
                              access: 'private',
                            });
                            if (n) w.openNote(n.id);
                          }}
                        >
                          Private note
                        </button>
                        <button className="ml-4 text-xs text-amber-300" onClick={() => w.decision(m.body)}>
                          Decision note
                        </button>
                      </div>
                    </details>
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
            <div className="flex items-end gap-2 rounded-2xl border border-zinc-800 bg-[#14161b] p-2 pl-4 transition focus-within:border-amber-500/50">
              <textarea
                ref={composerRef}
                rows={Math.min(6, Math.max(1, composer.split('\n').length))}
                value={composer}
                onChange={(e) => setComposer(e.target.value)}
                onKeyDown={(e) => {
                  if (e.nativeEvent.isComposing) return;
                  if (e.key === 'Enter' && !e.shiftKey) {
                    e.preventDefault();
                    send();
                  }
                }}
                placeholder="Ask Breeze…"
                aria-label="Message Breeze"
                className="min-w-0 max-h-36 min-h-[28px] flex-1 resize-none bg-transparent py-1.5 text-sm text-zinc-100 placeholder:text-zinc-500 focus:outline-none"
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
                  disabled={!composer.trim() || unconfigured}
                  onClick={() => send()}
                  aria-label="Send message"
                  className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-amber-500 text-zinc-950 transition hover:bg-amber-400 disabled:bg-zinc-800 disabled:text-zinc-600"
                >
                  <ArrowUp className="h-4 w-4 stroke-[2.5]" />
                </button>
              )}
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
            {w.state?.settings.provider !== 'mock' && <ToolPicker disabled={busy} value={tools} change={setTools} />}
          </div>
        </div>
      </div>
    </div>
  );
}
