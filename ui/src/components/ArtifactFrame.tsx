import { useEffect, useRef, useState } from 'react';
import { Loader2 } from 'lucide-react';
import type { BreezeClient } from '../lib/api';
import { errorMessage } from '../lib/format';

// Artifacts are model-written HTML. They run in an iframe with an opaque
// origin (sandbox without allow-same-origin), loaded via srcdoc, under a CSP
// that blocks all network access. They never see the API token. The only way
// out is this postMessage bridge, which is scoped to the artifact's own data
// and read-only memory.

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
      parent.postMessage({ __breeze: 1, id: id, op: op, payload: payload }, '*');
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

/** Inserts the CSP and bridge as early in the document as the parser allows. */
export function buildSrcdoc(html: string): string {
  const head = /<head(\s[^>]*)?>/i.exec(html);
  if (head) {
    const at = head.index + head[0].length;
    return html.slice(0, at) + HEAD_INJECT + html.slice(at);
  }
  const root = /<html(\s[^>]*)?>/i.exec(html);
  if (root) {
    const at = root.index + root[0].length;
    return html.slice(0, at) + '<head>' + HEAD_INJECT + '</head>' + html.slice(at);
  }
  const doctype = /^\s*<!doctype[^>]*>/i.exec(html);
  if (doctype) {
    const at = doctype[0].length;
    return html.slice(0, at) + '<head>' + HEAD_INJECT + '</head>' + html.slice(at);
  }
  return '<!doctype html><head>' + HEAD_INJECT + '</head>' + html;
}

type BridgeRequest = { __breeze: 1; id: string; op: string; payload?: unknown };

export function ArtifactFrame({
  client,
  slug,
  title,
  rev,
}: {
  client: BreezeClient;
  slug: string;
  title: string;
  rev: number;
}) {
  const frameRef = useRef<HTMLIFrameElement | null>(null);
  const [srcdoc, setSrcdoc] = useState<string | null>(null);
  const [error, setError] = useState('');

  useEffect(() => {
    let cancelled = false;
    setError('');
    client
      .getArtifact(slug)
      .then((a) => {
        if (!cancelled) setSrcdoc(buildSrcdoc(a.html));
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
      if (!d || d.__breeze !== 1 || typeof d.id !== 'string') return;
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
          case 'readMemory':
            if (typeof d.payload !== 'string' || !/^[a-z0-9_-]{1,64}$/i.test(d.payload)) {
              throw new Error('invalid memory key');
            }
            result = await client.getMemory(d.payload);
            break;
          default:
            throw new Error(`unknown bridge call: ${String(d.op)}`);
        }
      } catch (ex) {
        err = errorMessage(ex, 'bridge error');
      }
      frame.postMessage({ __breeze: 1, id: d.id, result, error: err || undefined }, '*');
    };
    window.addEventListener('message', onMessage);
    return () => window.removeEventListener('message', onMessage);
  }, [client, slug]);

  if (error) {
    return (
      <div className="flex flex-1 items-center justify-center p-8 text-sm text-rose-300">{error}</div>
    );
  }
  if (srcdoc === null) {
    return (
      <div className="flex flex-1 items-center justify-center text-zinc-500">
        <Loader2 className="h-5 w-5 animate-spin" />
      </div>
    );
  }
  return (
    <iframe
      ref={frameRef}
      key={`${slug}-${rev}`}
      title={title}
      srcDoc={srcdoc}
      sandbox="allow-scripts allow-forms allow-modals"
      referrerPolicy="no-referrer"
      className="h-full w-full flex-1 border-0 bg-[#0d0e11]"
    />
  );
}
