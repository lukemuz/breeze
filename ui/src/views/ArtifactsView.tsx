import { useEffect, useState } from 'react';
import { Code2, Pin, PinOff, RefreshCw, Trash2 } from 'lucide-react';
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
  onRefreshArtifact: (slug: string) => void;
}) {
  const [editing, setEditing] = useState(false);
  const [htmlDraft, setHtmlDraft] = useState('');
  const active = artifacts.find((a) => a.slug === selectedSlug);

  useEffect(() => {
    setEditing(false);
  }, [selectedSlug]);

  useEffect(() => {
    if (!editing || !active) return;
    let live = true;
    setHtmlDraft('');
    client
      .getArtifact(active.slug)
      .then((a) => {
        if (live) setHtmlDraft(a.html);
      })
      .catch(() => {
        if (live) {
          setEditing(false);
          notify('Cannot load HTML');
        }
      });
    return () => {
      live = false;
    };
  }, [editing, active?.slug, client]);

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

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-zinc-800/80 bg-[#111318] px-4 py-2.5">
        {artifacts.length > 0 && (
          <select
            aria-label="Dashboard"
            className="max-w-full truncate rounded-xl bg-zinc-900 px-3 py-2 text-sm text-zinc-200"
            value={selectedSlug}
            onChange={(e) => onSelect(e.target.value)}
          >
            {[...artifacts]
              .sort((a, b) => Number(b.pinned) - Number(a.pinned))
              .map((a) => (
                <option key={a.slug} value={a.slug}>
                  {a.pinned ? '★ ' : ''}
                  {a.title}
                </option>
              ))}
          </select>
        )}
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
              title={active.pinned ? 'Unpin dashboard' : 'Pin to top'}
            >
              {active.pinned ? <PinOff className="h-3.5 w-3.5 text-amber-400" /> : <Pin className="h-3.5 w-3.5" />}
            </button>
            <button
              type="button"
              onClick={() => setEditing((v) => !v)}
              className={`rounded-xl border p-1.5 transition ${
                editing
                  ? 'border-amber-500/40 bg-amber-500/15 text-amber-300'
                  : 'border-zinc-800 bg-zinc-900 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100'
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

      {active ? (
        editing ? (
          <div className="flex min-h-0 flex-1 flex-col p-4">
            <div className="mb-2 flex items-center justify-between text-xs text-zinc-400">
              <span className="font-mono">artifacts/{active.slug}.html</span>
              <div className="flex gap-2">
                {(['html', 'data'] as const).map((kind) => (
                  <button
                    key={kind}
                    className="rounded-lg border border-zinc-700 px-2"
                    onClick={async () => {
                      if (
                        window.confirm(`Swap current ${kind} with the previous saved version? Unsaved HTML edits will be discarded.`) &&
                        (await run(() => client.undoArtifact(active.slug, kind), 'Previous version restored'))
                      )
                        setEditing(false);
                    }}
                  >
                    Restore {kind === 'html' ? 'HTML' : 'app data'}
                  </button>
                ))}
                <button
                  type="button"
                  onClick={() => setEditing(false)}
                  className="rounded-lg border border-zinc-700 px-3 py-1 text-xs text-zinc-300 hover:bg-zinc-800"
                >
                  Cancel
                </button>
                <button
                  type="button"
                  onClick={async () => {
                    if (htmlDraft.trim() && (await run(() => client.saveArtifact(active.slug, { html: htmlDraft }), 'Saved')))
                      setEditing(false);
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
          Ask Breeze in Chat to build a dashboard for a project or a decision.
        </div>
      )}
    </div>
  );
}
