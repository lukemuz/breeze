import { useEffect, useState } from 'react';
import { Code2, MoreHorizontal, Pin, PinOff, RefreshCw, Trash2 } from 'lucide-react';
import type { ArtifactMeta, BreezeClient } from '../lib/api';
import { errorMessage } from '../lib/format';
import { primaryButton, secondaryButton } from '../components/Cards';
import { Select } from '../components/Fields';
import { Menu } from '../components/Menu';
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
      {active && (
        <div className="flex items-center gap-2 border-b border-line px-3 py-2 sm:px-4">
          <Select size="small" aria-label="Dashboard" className="min-w-0" value={selectedSlug} onChange={(e) => onSelect(e.target.value)}>
            {[...artifacts]
              .sort((a, b) => Number(b.pinned) - Number(a.pinned))
              .map((a) => (
                <option key={a.slug} value={a.slug}>
                  {a.pinned ? '★ ' : ''}
                  {a.title}
                </option>
              ))}
          </Select>
          <button
            type="button"
            aria-label="Refresh with Breeze"
            title="Refresh with Breeze"
            disabled={chatBusy}
            onClick={() => onRefreshArtifact(active.slug)}
            className={secondaryButton + ' ml-auto shrink-0'}
          >
            <RefreshCw size={14} /> Refresh
          </button>
          <Menu
            label="More dashboard actions"
            className="shrink-0 rounded-lg p-2 text-dim hover:bg-hover hover:text-ink"
            items={[
              {
                label: active.pinned ? 'Unpin' : 'Pin to top',
                icon: active.pinned ? PinOff : Pin,
                onSelect: () => void run(() => client.pinArtifact(active.slug, !active.pinned), active.pinned ? 'Unpinned' : 'Pinned'),
              },
              { label: editing ? 'Close the HTML editor' : 'Edit HTML', icon: Code2, onSelect: () => setEditing((v) => !v) },
              {
                label: 'Delete',
                icon: Trash2,
                danger: true,
                onSelect: () => {
                  if (window.confirm(`Delete “${active.title}”? Its saved data is deleted too.`))
                    void run(() => client.deleteArtifact(active.slug), `Deleted ${active.title}`);
                },
              },
            ]}
          >
            <MoreHorizontal size={18} />
          </Menu>
        </div>
      )}

      {active ? (
        editing ? (
          <div className="flex min-h-0 flex-1 flex-col p-4">
            <div className="mb-2 flex flex-wrap items-center justify-between gap-2 text-xs text-dim">
              <span className="font-mono">artifacts/{active.slug}.html</span>
              <div className="flex flex-wrap gap-2">
                {(['html', 'data'] as const).map((kind) => (
                  <button
                    key={kind}
                    type="button"
                    className={secondaryButton}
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
                  className={secondaryButton}
                >
                  Cancel
                </button>
                <button
                  type="button"
                  onClick={async () => {
                    if (htmlDraft.trim() && (await run(() => client.saveArtifact(active.slug, { html: htmlDraft }), 'Saved')))
                      setEditing(false);
                  }}
                  className={primaryButton}
                >
                  Save
                </button>
              </div>
            </div>
            <textarea
              value={htmlDraft}
              onChange={(e) => setHtmlDraft(e.target.value)}
              spellCheck={false}
              className="flex-1 rounded-xl border border-line bg-field p-4 font-mono text-xs leading-relaxed text-ink focus:border-primary/50 focus:outline-none"
            />
          </div>
        ) : (
          <ArtifactFrame client={client} slug={active.slug} title={active.title} rev={rev} />
        )
      ) : (
        <div className="flex flex-1 items-center justify-center p-8 text-center text-sm text-faint">
          Ask Breeze in Chat to build a dashboard for a project or a decision.
        </div>
      )}
    </div>
  );
}
