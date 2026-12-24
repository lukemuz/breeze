import { inChat } from '../lib/notes';
import { useEffect, useRef, useState } from 'react';
import { Loader2 } from 'lucide-react';
import type { BreezeClient } from '../lib/api';
import { useWorkspace } from '../lib/workspace';
import { errorMessage, noteTitle } from '../lib/format';
import { useShownTheme } from '../lib/theme';
import { Select } from './Fields';

// Artifacts are model-written HTML. They run in an iframe with an opaque
// origin (sandbox without allow-same-origin), loaded via srcdoc, under a CSP
// that restricts network requests. They never see the API token. The only way
// out is this postMessage bridge, which is scoped to the artifact's own data
// and host-approved task and memory access.

export const ARTIFACT_CSP = [
  "default-src 'none'",
  "script-src 'unsafe-inline'",
  "style-src 'unsafe-inline'",
  'img-src data: blob:',
  'font-src data:',
  'media-src data: blob:',
  "connect-src 'none'",
  "form-action 'none'",
  "base-uri 'none'",
].join('; ');

const BRIDGE = `(function(){
  var pending = {}, seq = 0;
  function call(op, payload) {
    return new Promise(function(resolve, reject) {
      var id = 'b' + (++seq);
      pending[id] = { resolve: resolve, reject: reject };
      parent.postMessage({ __breeze: 1, channel:"BREEZE_CHANNEL", id: id, op: op, payload: payload }, '*');
      setTimeout(function() {
        if (pending[id]) { delete pending[id]; reject(new Error('Breeze did not answer')); }
      }, 15000);
    });
  }
  window.addEventListener('message', function(e) {
    if (e.source !== parent) return;
    var d = e.data;
    if (!d || d.__breeze !== 1 || !pending[d.id]) return;
    var p = pending[d.id]; delete pending[d.id];
    if (d.error) p.reject(new Error(d.error)); else p.resolve(d.result);
  });
  window.breeze = Object.freeze({
    getData: function() { return call('getData'); },
    setData: function(data) { return call('setData', data); },
    getTasks: function() { return call('getTasks'); },
    setTaskDone: function(line, done) { return call('setTaskDone', {line:line,done:done}); },
    readMemory: function(key) {
      return call('readMemory', String(key || '')).then(function(doc) { return (doc && doc.content) || ''; });
    }
  });
  try {
    var mem = {};
    var store = {
      getItem: function(k) { return Object.prototype.hasOwnProperty.call(mem, k) ? mem[k] : null; },
      setItem: function(k, v) { mem[k] = String(v); },
      removeItem: function(k) { delete mem[k]; },
      clear: function() { mem = {}; },
      key: function(i) { return Object.keys(mem)[i] || null; },
      get length() { return Object.keys(mem).length; }
    };
    Object.defineProperty(window, 'localStorage', { value: store, configurable: true });
    Object.defineProperty(window, 'sessionStorage', { value: store, configurable: true });
  } catch (e) {}
  window.fetch = function() {
    return Promise.reject(new TypeError('Artifacts cannot use the network. Use breeze.getData/setData/getTasks/setTaskDone/readMemory.'));
  };
})();`;

const HEAD_INJECT = `<meta http-equiv="Content-Security-Policy" content="${ARTIFACT_CSP}"><script>${BRIDGE}</script>`;

// The generated document can contain scripts before a head tag. Put the
// policy and bridge ahead of every user-controlled byte.
export function buildSrcdoc(html: string, theme: 'light' | 'dark'): string {
  return `<!doctype html><html data-theme="${theme}">` + HEAD_INJECT + `<style>:root{color-scheme:${theme}}</style>` + html;
}

type BridgeRequest = { __breeze: 1; channel: string; id: string; op: string; payload?: unknown };

type FrameProps = { client: BreezeClient; slug: string; title: string; rev: number };
export function ArtifactFrame(props: FrameProps) {
  return <ScopedFrame key={JSON.stringify([props.slug, props.rev])} {...props} />;
}

function ScopedFrame({ client, slug, title, rev }: FrameProps) {
  const { notes, reload, problem } = useWorkspace();
  const [grant, setGrant] = useState({ id: '', revision: '' });
  const eligible = notes.filter((n) => inChat(n) && n.tasks.length > 0);
  const shared = problem ? undefined : eligible.find((n) => n.id === grant.id && n.revision === grant.revision);
  const [channel] = useState(() => Array.from(crypto.getRandomValues(new Uint32Array(4))).join('-'));
  const frameRef = useRef<HTMLIFrameElement | null>(null);
  const [html, setHtml] = useState<string>();
  const theme = useShownTheme();
  const [error, setError] = useState('');

  useEffect(() => {
    let cancelled = false;
    setError('');
    client
      .getArtifact(slug)
      .then((a) => {
        if (!cancelled) setHtml(a.html);
      })
      .catch((err) => {
        if (!cancelled) setError(errorMessage(err, 'Could not load artifact'));
      });
    return () => {
      cancelled = true;
    };
  }, [client, slug, rev]);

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
            result = await client.getArtifactData(slug);
            break;
          case 'setData':
            await client.putArtifactData(slug, d.payload);
            result = { ok: true };
            break;
          case 'getTasks':
            result = shared?.tasks ?? [];
            break;
          case 'setTaskDone': {
            const p = d.payload as { line?: number; done?: boolean } | null;
            const t = shared?.tasks.find((t) => t.line === p?.line);
            if (!shared || !t || typeof p?.done !== 'boolean') throw new Error('Share a current task list first');
            const next = await client.toggleTask(shared, t.line, p.done);
            setGrant({ id: next.id, revision: next.revision });
            void reload();
            result = { ok: true };
            break;
          }
          case 'readMemory':
            if (typeof d.payload !== 'string' || !/^[a-z0-9_-]{1,64}$/i.test(d.payload)) {
              throw new Error('invalid memory key');
            }
            if (!window.confirm(`Share the entire ${d.payload} memory document with “${title}”? Only share with apps you trust.`))
              throw new Error('Access declined');
            result = await client.getMemory(d.payload);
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
  }, [client, slug, channel, shared, title, reload]);

  if (error) {
    return <div className="flex flex-1 items-center justify-center p-8 text-sm text-danger">{error}</div>;
  }
  if (html === undefined) {
    return (
      <div className="flex flex-1 items-center justify-center text-faint">
        <Loader2 className="h-5 w-5 animate-spin" />
      </div>
    );
  }
  // Dashboards from before there was a light theme expect a dark page.
  const look = html.includes('data-theme') ? theme : 'dark';
  const srcdoc = buildSrcdoc(html, look).replace('BREEZE_CHANNEL', channel);
  const usesTasks = /getTasks|setTaskDone/.test(html);
  return (
    <>
      {usesTasks && (
        <div className="flex min-h-11 shrink-0 items-center gap-2 border-b border-line px-4 py-1.5 text-xs text-dim">
          {eligible.length ? (
            <>
              Tasks from
              <Select
                size="small"
                aria-label="Task list to share with this dashboard"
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
                  setGrant({ id: n?.id || '', revision: n?.revision || '' });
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
        key={(shared?.revision ?? 'closed') + look}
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
