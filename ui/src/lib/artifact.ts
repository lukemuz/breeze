// Artifacts are model-written HTML. They run in an iframe with an opaque
// origin (sandbox without allow-same-origin), loaded via srcdoc, under a CSP
// that restricts network requests. They never see the API token. The only way
// out is this postMessage bridge, which is scoped to the artifact's own data
// and host-approved task and memory access.

const ARTIFACT_CSP = [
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

// The scrollbar takes the color of the page, so that it is no strip beside it.
const SCROLLBAR = `<script>addEventListener('load', function() {
  var root = document.documentElement, clear = 'rgba(0, 0, 0, 0)';
  var color = [root, document.body].map(function(el) { return el && getComputedStyle(el).backgroundColor; }).find(function(c) { return c && c !== clear; });
  if (color) root.style.scrollbarColor = '#8886 ' + color;
});</script>`;

// The generated document can contain scripts before a head tag. Put the
// policy and bridge ahead of every user-controlled byte.
export function buildSrcdoc(html: string, theme: 'light' | 'dark', still = false): string {
  return `<!doctype html><html data-theme="${theme}">` + HEAD_INJECT + `<style>:root{color-scheme:${theme};${still ? 'overflow:hidden' : 'scrollbar-width:thin'}}</style>` + (still ? '' : SCROLLBAR) + html;
}

/** What an artifact's page needs to work without Breeze. Its data stays in the browser. */
const ALONE = `(function(){
  var key = BREEZE_KEY, saved = BREEZE_DATA;
  var no = function(what) { return function() { return Promise.reject(new Error(what + ' only works inside Breeze')); }; };
  // Chrome can show a reloaded file its older storage, so the tab keeps the
  // latest state as well.
  var at = 0;
  var take = function(kept) { if (kept && kept.at > at) { at = kept.at; saved = kept.data; } };
  try { take(JSON.parse(localStorage.getItem(key))); } catch (e) {}
  try { take(history.state && history.state[key]); } catch (e) {}
  window.breeze = Object.freeze({
    getData: function() { return Promise.resolve(saved); },
    setData: function(data) {
      saved = data;
      at = Math.max(Date.now(), at + 1);
      var kept = { at: at, data: data }, state = {};
      state[key] = kept;
      try { localStorage.setItem(key, JSON.stringify(kept)); } catch (e) {}
      try { history.replaceState(state, ''); } catch (e) {}
      return Promise.resolve({ ok: true });
    },
    getTasks: function() { return Promise.resolve([]); },
    setTaskDone: no('Checking off a shared task'),
    readMemory: no('Reading what Breeze knows about you')
  });
})();`;

const FOLLOW_SYSTEM = `(function(){
  var light = matchMedia('(prefers-color-scheme: light)');
  var show = function() { document.documentElement.dataset.theme = light.matches ? 'light' : 'dark'; };
  show(); light.addEventListener('change', show);
})();`;

/** One HTML file with the artifact and its data, for any browser. */
export function standalone({ slug, title, html }: { slug: string; title: string; html: string }, data: unknown, now = Date.now()): string {
  const literal = (value: unknown) => JSON.stringify(value ?? null).replace(/</g, '\\u003c');
  // Each copy starts from the data it was saved with, not from an older copy's.
  const key = `artifact:${slug}:${now}`;
  // One pass, so that text in the data cannot be mistaken for a placeholder.
  const script = ALONE.replace(/BREEZE_KEY|BREEZE_DATA/g, (name) => literal(name === 'BREEZE_KEY' ? key : data));
  const themed = html.includes('data-theme');
  const name = title.replace(/&/g, '&amp;').replace(/</g, '&lt;');
  return (
    '<!doctype html><html data-theme="dark"><meta charset="utf-8">' +
    '<meta name="viewport" content="width=device-width, initial-scale=1">' +
    `<meta http-equiv="Content-Security-Policy" content="${ARTIFACT_CSP}">` +
    '<style>:root{color-scheme:dark}:root[data-theme=light]{color-scheme:light}</style>' +
    `<script>${themed ? FOLLOW_SYSTEM : ''}${script}</script>` +
    (/<title[\s>]/i.test(html) ? '' : `<title>${name}</title>`) +
    html
  );
}
