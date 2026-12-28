import { inChat } from '../lib/notes';
import { useEffect, useRef, useState } from 'react';
import { Loader2 } from 'lucide-react';
import type { ArtifactMeta, BreezeClient } from '../lib/api';
import { buildSrcdoc } from '../lib/artifact';
import { useWorkspace } from '../lib/workspace';
import { errorMessage, noteTitle } from '../lib/format';
import { useShownTheme } from '../lib/theme';
import { Select } from './Fields';

type BridgeRequest = { __breeze: 1; channel: string; id: string; op: string; payload?: unknown };

interface FrameProps {
  client: BreezeClient;
  artifact: ArtifactMeta;
  /** Goes up when Breeze changes this artifact. */
  rev: number;
  /** An earlier version to look at. Nothing done in it is saved. */
  version?: number;
  /** A small picture of it. Nothing done in it is saved. */
  still?: boolean;
}
export function ArtifactFrame(props: FrameProps) {
  return <ScopedFrame key={props.artifact.slug} {...props} />;
}

function ScopedFrame({ client, artifact, rev, version, still }: FrameProps) {
  const { slug, title, updated_at } = artifact;
  const { state, notes, reload, problem } = useWorkspace();
  // The last page stays up until the next one is here.
  const [page, setPage] = useState<{ html: string; load: string }>();
  const [grant, setGrant] = useState({ id: '', revision: '', html: '' });
  const eligible = notes.filter((n) => inChat(n) && n.tasks.length > 0);
  // Changed code has to ask for the tasks again.
  const shared =
    problem || grant.html !== page?.html ? undefined : eligible.find((n) => n.id === grant.id && n.revision === grant.revision);
  const [channel] = useState(() => Array.from(crypto.getRandomValues(new Uint32Array(4))).join('-'));
  const frameRef = useRef<HTMLIFrameElement | null>(null);
  const trial = useRef<{ data?: unknown }>({});
  const theme = useShownTheme();
  const [error, setError] = useState('');

  useEffect(() => {
    let cancelled = false;
    (version ? client.artifactVersion(slug, version) : client.getArtifact(slug))
      .then(({ html }) => {
        if (cancelled) return;
        trial.current = {};
        setError('');
        setPage({ html, load: rev + '/' + (version ?? '') });
      })
      .catch((err) => {
        if (!cancelled) setError(errorMessage(err, 'Could not load this artifact'));
      });
    return () => {
      cancelled = true;
    };
  }, [client, slug, rev, version, updated_at]);

  useEffect(() => {
    const onMessage = async (e: MessageEvent) => {
      const frame = frameRef.current?.contentWindow;
      if (!frame || e.source !== frame) return;
      const d = e.data as BridgeRequest;
      if (!d || d.__breeze !== 1 || d.channel !== channel || typeof d.id !== 'string') return;
      let result: unknown;
      let err = '';
      try {
        switch (d.op) {
          case 'getData':
            result = version && 'data' in trial.current ? trial.current.data : await client.getArtifactData(slug);
            break;
          case 'setData':
            if (version) trial.current.data = d.payload;
            else if (still) break;
            else await client.putArtifactData(slug, d.payload);
            result = { ok: true };
            break;
          case 'getTasks':
            result = shared?.tasks ?? [];
            break;
          case 'setTaskDone': {
            if (version || still) throw new Error('This is not the current page');
            const p = d.payload as { line?: number; done?: boolean } | null;
            const t = shared?.tasks.find((t) => t.line === p?.line);
            if (!shared || !t || typeof p?.done !== 'boolean') throw new Error('Share a current task list first');
            const next = await client.toggleTask(shared, t.line, p.done);
            setGrant((g) => ({ ...g, id: next.id, revision: next.revision }));
            void reload();
            result = { ok: true };
            break;
          }
          case 'readMemory':
            if (still) throw new Error('Open the page first');
            if (!window.confirm(`Share your About me note with “${title}”? Only share it with apps you trust.`)) throw new Error('Access declined');
            result = { content: notes.find((n) => n.id === state?.about_me)?.body ?? '' };
            break;
          default:
            throw new Error(`unknown bridge call: ${String(d.op)}`);
        }
      } catch (ex) {
        err = errorMessage(ex, 'bridge error');
      }
      if (frameRef.current?.contentWindow !== frame) return;
      frame.postMessage({ __breeze: 1, id: d.id, result, error: err || undefined }, '*');
    };
    window.addEventListener('message', onMessage);
    return () => window.removeEventListener('message', onMessage);
  }, [client, slug, channel, shared, title, reload, version, still, notes, state?.about_me]);

  if (error) {
    return <div className="flex flex-1 items-center justify-center p-8 text-sm text-danger">{error}</div>;
  }
  if (!page) {
    return (
      <div className="flex flex-1 items-center justify-center text-faint">
        <Loader2 className="h-5 w-5 animate-spin" />
      </div>
    );
  }
  const { html } = page;
  // Artifacts from before there was a light theme expect a dark page.
  const look = html.includes('data-theme') ? theme : 'dark';
  const srcdoc = buildSrcdoc(html, look, still).replace('BREEZE_CHANNEL', channel);
  const usesTasks = /getTasks|setTaskDone/.test(html);
  return (
    <>
      {usesTasks && !still && (
        <div className="flex min-h-11 shrink-0 items-center gap-2 border-b border-line px-4 py-1.5 text-xs text-dim">
          {eligible.length ? (
            <>
              Tasks from
              <Select
                size="small"
                aria-label="Task list to share with this artifact"
                className="min-w-0"
                value={shared?.id || ''}
                onChange={(e) => {
                  const n = eligible.find((n) => n.id === e.target.value);
                  if (
                    n &&
                    !window.confirm(
                      `Share ${n.tasks.length} task(s) from “${n.title}” with “${title}” for this view? Apps may retain a copy. It can also check them off. Only share with apps you trust.`,
                    )
                  )
                    return;
                  setGrant({ id: n?.id || '', revision: n?.revision || '', html: page.html });
                }}
              >
                <option value="">Choose a list</option>
                {eligible.map((n) => (
                  <option key={n.id} value={n.id}>
                    {noteTitle(n)}
                  </option>
                ))}
              </Select>
            </>
          ) : (
            <span>To show a checklist here, set its note to “When it’s relevant” in Notes.</span>
          )}
        </div>
      )}
      <iframe
        ref={frameRef}
        tabIndex={still ? -1 : undefined}
        key={(shared?.revision ?? 'closed') + look + page.load}
        title={title}
        srcDoc={srcdoc}
        sandbox="allow-scripts"
        referrerPolicy="no-referrer"
        className="h-full w-full flex-1 border-0 bg-page"
        style={{ colorScheme: look }}
      />
    </>
  );
}
