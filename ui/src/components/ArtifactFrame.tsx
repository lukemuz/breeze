import { useEffect, useRef, useState } from 'react';
import { Loader2 } from 'lucide-react';
import type { BreezeClient } from '../lib/api';
import { useWorkspace } from '../lib/workspace';
import { errorMessage } from '../lib/format';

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
  var legacyData = /\\/api\\/artifacts\\/[^\\/?#]+\\/data\\/?(\\?.*)?$/;
  var legacyMem = /\\/api\\/memory\\/([a-z0-9_-]+)\\/?(\\?.*)?$/i;
  function json(v) {
    return new Response(JSON.stringify(v === undefined ? {} : v), { status: 200, headers: { 'Content-Type': 'application/json' } });
  }
  window.fetch = function(input, init) {
    var url = typeof input === 'string' ? input : (input && input.url) || '';
    var method = ((init && init.method) || 'GET').toUpperCase();
    if (legacyData.test(url)) {
      if (method === 'GET') return call('getData').then(json);
      var parsed = {};
      try { parsed = JSON.parse((init && init.body) || '{}'); } catch (e) {}
      return call('setData', parsed).then(function() { return json({ ok: true }); });
    }
    var m = legacyMem.exec(url);
    if (m && method === 'GET') return call('readMemory', m[1]).then(json);
    return Promise.reject(new TypeError('Artifacts cannot use the network. Use breeze.getData/setData/readMemory.'));
  };
})();`;

const HEAD_INJECT = `<meta http-equiv="Content-Security-Policy" content="${ARTIFACT_CSP}"><script>${BRIDGE}</script>`;

// The generated document can contain scripts before a head tag. Put the
// policy and bridge ahead of every user-controlled byte.
export function buildSrcdoc(html: string): string {
  return '<!doctype html>' + HEAD_INJECT + html;
}

type BridgeRequest = { __breeze: 1; channel: string; id: string; op: string; payload?: unknown };

type FrameProps = { client: BreezeClient; slug: string; title: string; rev: number };
export function ArtifactFrame(props: FrameProps) {
  return <ScopedFrame key={JSON.stringify([props.slug, props.rev])} {...props} />;
}

function ScopedFrame({ client, slug, title, rev }: FrameProps) {
  const { notes, reload, problem } = useWorkspace();
  const [grant, setGrant] = useState({ id: '', revision: '' });
  const eligible = notes.filter((n) => n.access === 'general' && n.tasks.length > 0);
  const shared = problem ? undefined : eligible.find((n) => n.id === grant.id && n.revision === grant.revision);
  const [channel] = useState(() => Array.from(crypto.getRandomValues(new Uint32Array(4))).join('-'));
  const frameRef = useRef<HTMLIFrameElement | null>(null);
  const [srcdoc, setSrcdoc] = useState<string | null>(null);
  const [error, setError] = useState('');

  useEffect(() => {
    let cancelled = false;
    setError('');
    client
      .getArtifact(slug)
      .then((a) => {
        if (!cancelled) setSrcdoc(buildSrcdoc(a.html).replace('BREEZE_CHANNEL', channel));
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
            if (!window.confirm(`Allow “${title}” to ${p.done ? 'complete' : 'reopen'} this task in “${shared.title}”?\n\n${t.text}`))
              throw new Error('Change declined');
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
    return <div className="flex flex-1 items-center justify-center p-8 text-sm text-rose-300">{error}</div>;
  }
  if (srcdoc === null) {
    return (
      <div className="flex flex-1 items-center justify-center text-zinc-500">
        <Loader2 className="h-5 w-5 animate-spin" />
      </div>
    );
  }
  return (
    <>
      <label className="flex items-center gap-3 border-b border-zinc-800 px-4 py-2 text-xs text-zinc-400">
        Task access
        <select
          className="max-w-[45%] rounded-lg bg-zinc-900 px-2 py-1 text-zinc-200"
          value={shared?.id || ''}
          onChange={(e) => {
            const n = eligible.find((n) => n.id === e.target.value);
            if (
              n &&
              !window.confirm(
                `Share ${n.tasks.length} task(s) from “${n.title}” with “${title}” for this view? Apps may retain a copy. Only share with apps you trust. Changes require approval.`,
              )
            )
              return;
            setGrant({ id: n?.id || '', revision: n?.revision || '' });
          }}
        >
          <option value="">No tasks shared</option>
          {eligible.map((n) => (
            <option key={n.id} value={n.id}>
              {n.title}
            </option>
          ))}
        </select>
        <span>{shared ? 'Each edit needs your approval.' : 'Choose “Chat and linked goals” in Notes to share a checklist.'}</span>
      </label>
      <iframe
        ref={frameRef}
        key={shared?.revision ?? 'closed'}
        title={title}
        srcDoc={srcdoc}
        sandbox="allow-scripts"
        referrerPolicy="no-referrer"
        className="h-full w-full flex-1 border-0 bg-[#0d0e11]"
      />
    </>
  );
}
