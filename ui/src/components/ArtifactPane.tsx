import { type ReactNode, useEffect, useState } from 'react';
import { createPortal } from 'react-dom';
import { ChevronLeft, ChevronRight, Code2, Download, MoreHorizontal, Pin, PinOff, RefreshCw, Trash2 } from 'lucide-react';
import type { ArtifactMeta, ArtifactVersion } from '../lib/api';
import { standalone } from '../lib/artifact';
import { relativeTime, errorMessage } from '../lib/format';
import { saveFile } from '../lib/screen';
import { useWorkspace } from '../lib/workspace';
import { ArtifactFrame } from './ArtifactFrame';
import { primaryButton, secondaryButton } from './Cards';
import { Menu } from './Menu';

export const paneIcon = 'grid size-11 shrink-0 place-items-center rounded-lg text-dim hover:bg-hover hover:text-ink lg:size-9';

/** One artifact with its versions and everything that can be done with it. */
export function ArtifactPane({
  artifact,
  rev,
  before,
  after,
  bar,
  onRefresh,
  onChanged,
}: {
  artifact: ArtifactMeta;
  rev: number;
  before?: ReactNode;
  after?: ReactNode;
  /** Where the title and actions go, if not above the page. */
  bar?: HTMLElement | null;
  /** Asks Breeze to bring it up to date. */
  onRefresh: () => void;
  /** Called after a change made here. */
  onChanged: () => void;
}) {
  const w = useWorkspace();
  const { client } = w;
  const { slug, title } = artifact;
  const [versions, setVersions] = useState<ArtifactVersion[]>([]);
  // The version being looked at, if it is not the latest.
  const [earlier, setEarlier] = useState<number>();
  const [code, setCode] = useState<string>();

  useEffect(() => {
    let live = true;
    setEarlier(undefined);
    client.artifactVersions(slug).then(
      (list) => live && setVersions(list),
      () => {},
    );
    return () => {
      live = false;
    };
  }, [client, slug, rev, artifact.updated_at]);

  const run = async (fn: () => Promise<unknown>, done?: string) => {
    try {
      await fn();
      if (done) w.notify(done);
      return true;
    } catch (err) {
      w.notify(errorMessage(err, 'Something went wrong'));
      return false;
    }
  };
  const change = async (fn: () => Promise<unknown>, done?: string) => {
    const ok = await run(fn, done);
    if (ok) onChanged();
    return ok;
  };

  const last = versions.length - 1;
  const at = earlier === undefined ? last : versions.findIndex((v) => v.id === earlier);
  const show = (index: number) => setEarlier(index === last ? undefined : versions[index]?.id);
  const step = (by: number, label: string, Icon: typeof ChevronLeft) => (
    <button
      type="button"
      aria-label={label}
      title={label}
      className="grid h-11 w-8 place-items-center rounded-lg hover:text-ink disabled:opacity-30 lg:h-9"
      disabled={!versions[at + by]}
      onClick={() => show(at + by)}
    >
      <Icon size={16} />
    </button>
  );

  const head = (
      <header className={bar ? 'flex min-w-0 flex-1 items-center gap-1' : 'flex shrink-0 items-center gap-1 border-b border-line px-1 lg:h-11 lg:px-2'}>
        {before}
        <h2 className={bar ? 'min-w-0 flex-1 truncate text-sm font-medium text-strong' : 'min-w-0 flex-1 truncate text-sm font-medium text-ink ' + (before ? '' : 'pl-2')}>
          {title}
        </h2>
        {code === undefined && last > 0 && (
          <span role="group" aria-label="Versions" className="flex shrink-0 items-center text-xs text-dim">
            {step(-1, 'Previous version', ChevronLeft)}
            <span className="tabular-nums">
              {at + 1}/{versions.length}
            </span>
            {step(1, 'Next version', ChevronRight)}
          </span>
        )}
        <Menu
          label="More artifact actions"
          className={paneIcon}
          items={[
            { label: 'Refresh with Breeze', icon: RefreshCw, onSelect: onRefresh },
            {
              label: 'Save a copy',
              icon: Download,
              onSelect: () =>
                void run(async () => {
                  const [{ html }, data] = await Promise.all([
                    earlier ? client.artifactVersion(slug, earlier) : client.getArtifact(slug),
                    client.getArtifactData(slug),
                  ]);
                  await saveFile(slug + '.html', standalone({ slug, title, html }, data), 'text/html');
                }),
            },
            {
              label: artifact.pinned ? 'Unpin' : 'Pin to top',
              icon: artifact.pinned ? PinOff : Pin,
              onSelect: () => void change(() => client.pinArtifact(slug, !artifact.pinned), artifact.pinned ? 'Unpinned' : 'Pinned'),
            },
            {
              label: code === undefined ? 'Edit HTML' : 'Close the HTML editor',
              icon: Code2,
              onSelect: () => {
                if (code !== undefined) return setCode(undefined);
                void run(async () => {
                  setCode((await (earlier ? client.artifactVersion(slug, earlier) : client.getArtifact(slug))).html);
                });
              },
            },
            {
              label: 'Delete',
              icon: Trash2,
              danger: true,
              onSelect: () => {
                if (window.confirm(`Delete “${title}”? Its versions and saved data are deleted too.`))
                  void run(() => client.deleteArtifact(slug), `Deleted ${title}`).then(w.refresh);
              },
            },
          ]}
        >
          <MoreHorizontal size={18} />
        </Menu>
        {after}
      </header>
  );

  return (
    <>
      {bar === undefined ? head : bar && createPortal(head, bar)}
      {code !== undefined ? (
        <div className="flex min-h-0 flex-1 flex-col gap-2 p-3">
          <div className="flex flex-wrap justify-end gap-2">
            <button
              type="button"
              className={secondaryButton + ' mr-auto'}
              onClick={() => {
                if (window.confirm('Swap its saved data with how it was before the last change?'))
                  void change(() => client.undoArtifactData(slug), 'Earlier data restored');
              }}
            >
              Restore data
            </button>
            <button type="button" className={secondaryButton} onClick={() => setCode(undefined)}>
              Cancel
            </button>
            <button
              type="button"
              className={primaryButton}
              disabled={!code.trim()}
              onClick={async () => {
                if (await change(() => client.saveArtifact(slug, { html: code }), 'Saved')) setCode(undefined);
              }}
            >
              Save
            </button>
          </div>
          <textarea
            aria-label="HTML"
            value={code}
            onChange={(e) => setCode(e.target.value)}
            spellCheck={false}
            className="flex-1 rounded-xl border border-line bg-field p-4 font-mono text-xs leading-relaxed text-ink focus:border-primary/50 focus:outline-none"
          />
        </div>
      ) : (
        <>
          {earlier !== undefined && versions[at] && (
            <div className="flex shrink-0 flex-wrap items-center gap-2 border-b border-line bg-well px-3 py-2 text-xs text-dim">
              <p className="basis-full sm:basis-40 sm:flex-1">
                Version from {relativeTime(versions[at].at)}. What you do in it isn’t saved.
              </p>
              <button type="button" className={secondaryButton} onClick={() => setEarlier(undefined)}>
                Latest
              </button>
              <button
                type="button"
                className={primaryButton}
                onClick={() => void change(() => client.restoreArtifact(slug, earlier), 'Restored')}
              >
                Use this version
              </button>
            </div>
          )}
          <div className="flex min-h-0 flex-1 flex-col">
            <ArtifactFrame client={client} artifact={artifact} rev={rev} version={earlier} />
          </div>
        </>
      )}
    </>
  );
}
