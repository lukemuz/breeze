import { useEffect, useState } from 'react';
import { Code2, LayoutGrid, Pin, PinOff, RefreshCw, Sparkles, Trash2 } from 'lucide-react';
import type { ArtifactMeta, BreezeClient } from '../lib/api';
import { errorMessage } from '../lib/format';
import { ArtifactFrame } from '../components/ArtifactFrame';

export function ArtifactsView({
  client,
  artifacts,
  selectedSlug,
  onSelect,
  rev,
  chatBusy,
  notify,
  refresh,
  onCreateWithBreeze,
  onRefreshArtifact,
}: {
  client: BreezeClient;
  artifacts: ArtifactMeta[];
  selectedSlug: string;
  onSelect: (slug: string) => void;
  rev: number;
  chatBusy: boolean;
  notify: (msg: string) => void;
  refresh: () => void;
  onCreateWithBreeze: (idea: string) => void;
  onRefreshArtifact: (slug: string) => void;
}) {
  const [editing, setEditing] = useState(false);
  const [htmlDraft, setHtmlDraft] = useState('');
  const [idea, setIdea] = useState('');
  const active = artifacts.find((a) => a.slug === selectedSlug);

  useEffect(() => {
    setEditing(false);
  }, [selectedSlug]);

  useEffect(() => {
    if (!editing || !active) return;
    client
      .getArtifact(active.slug)
      .then((a) => setHtmlDraft(a.html))
      .catch(() => {});
  }, [editing, active, client]);

  const run = async (fn: () => Promise<unknown>, msg: string) => {
    try {
      await fn();
      notify(msg);
      refresh();
      return true;
    } catch (err) {
      notify(errorMessage(err, 'Something went wrong'));
      return false;
    }
  };

  const create = () => {
    if (!idea.trim()) return;
    onCreateWithBreeze(idea.trim());
    setIdea('');
  };

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-zinc-800/80 bg-[#111318] px-4 py-2.5">
        <div className="flex flex-wrap items-center gap-1.5">
          {artifacts.map((art) => (
            <button
              key={art.slug}
              type="button"
              onClick={() => onSelect(art.slug)}
              className={`inline-flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium transition ${
                art.slug === selectedSlug ? 'bg-amber-500/20 text-amber-200 ring-1 ring-amber-500/40' : 'bg-zinc-900/80 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-200'
              }`}
            >
              <LayoutGrid className="h-3.5 w-3.5" />
              {art.title}
            </button>
          ))}
        </div>
        {active && (
          <div className="flex items-center gap-1.5">
            <button
              type="button"
              disabled={chatBusy}
              onClick={() => onRefreshArtifact(active.slug)}
              className="inline-flex items-center gap-1.5 rounded-xl bg-amber-500/15 px-3 py-1.5 text-xs font-medium text-amber-300 ring-1 ring-amber-500/35 hover:bg-amber-500/25 disabled:opacity-40"
            >
              <RefreshCw className="h-3.5 w-3.5" />
              Refresh with Breeze
            </button>
            <button
              type="button"
              onClick={() => run(() => client.pinArtifact(active.slug, !active.pinned), active.pinned ? 'Unpinned' : 'Pinned')}
              className="rounded-xl border border-zinc-800 bg-zinc-900 p-1.5 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100"
              title={active.pinned ? 'Unpin from sidebar' : 'Pin to sidebar'}
            >
              {active.pinned ? <PinOff className="h-3.5 w-3.5 text-amber-400" /> : <Pin className="h-3.5 w-3.5" />}
            </button>
            <button
              type="button"
              onClick={() => setEditing((v) => !v)}
              className={`rounded-xl border p-1.5 transition ${
                editing ? 'border-amber-500/40 bg-amber-500/15 text-amber-300' : 'border-zinc-800 bg-zinc-900 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100'
              }`}
              title="View or edit HTML"
            >
              <Code2 className="h-3.5 w-3.5" />
            </button>
            <button
              type="button"
              onClick={() => {
                if (window.confirm(`Delete "${active.title}"? Its saved data is deleted too.`)) {
                  run(() => client.deleteArtifact(active.slug), `Deleted ${active.title}`);
                }
              }}
              className="rounded-xl border border-zinc-800 bg-zinc-900 p-1.5 text-zinc-500 hover:bg-zinc-800 hover:text-rose-400"
              title="Delete artifact"
            >
              <Trash2 className="h-3.5 w-3.5" />
            </button>
          </div>
        )}
      </div>

      <div className="flex items-center gap-2 border-b border-zinc-800/60 bg-[#0d0e11] px-4 py-2">
        <Sparkles className="h-3.5 w-3.5 shrink-0 text-amber-400" />
        <input
          type="text"
          value={idea}
          onChange={(e) => setIdea(e.target.value)}
          onKeyDown={(e) => e.key === 'Enter' && create()}
          placeholder="Ask Breeze to build a dashboard (e.g. trip planner with packing list and budget)…"
          className="flex-1 bg-transparent text-xs text-zinc-200 placeholder:text-zinc-500 focus:outline-none"
        />
        <button
          type="button"
          disabled={!idea.trim() || chatBusy}
          onClick={create}
          className="rounded-lg bg-zinc-800 px-3 py-1 text-xs font-medium text-zinc-200 hover:bg-zinc-700 disabled:opacity-40"
        >
          Create
        </button>
      </div>

      {active ? (
        editing ? (
          <div className="flex min-h-0 flex-1 flex-col p-4">
            <div className="mb-2 flex items-center justify-between text-xs text-zinc-400">
              <span className="font-mono">artifacts/{active.slug}.html</span>
              <div className="flex gap-2">
                <button type="button" onClick={() => setEditing(false)} className="rounded-lg border border-zinc-700 px-3 py-1 text-xs text-zinc-300 hover:bg-zinc-800">
                  Cancel
                </button>
                <button
                  type="button"
                  onClick={async () => {
                    if (await run(() => client.saveArtifact(active.slug, { html: htmlDraft }), 'Saved')) setEditing(false);
                  }}
                  className="rounded-lg bg-amber-500 px-3 py-1 text-xs font-semibold text-zinc-950 hover:bg-amber-400"
                >
                  Save
                </button>
              </div>
            </div>
            <textarea
              value={htmlDraft}
              onChange={(e) => setHtmlDraft(e.target.value)}
              spellCheck={false}
              className="flex-1 rounded-xl border border-zinc-800 bg-[#111318] p-4 font-mono text-xs leading-relaxed text-zinc-200 focus:border-amber-500/50 focus:outline-none"
            />
          </div>
        ) : (
          <ArtifactFrame client={client} slug={active.slug} title={active.title} rev={rev} />
        )
      ) : (
        <div className="flex flex-1 items-center justify-center p-8 text-center text-sm text-zinc-500">
          No artifacts yet. Use the bar above to ask Breeze to build one.
        </div>
      )}
    </div>
  );
}
