import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import { buildSrcdoc, standalone } from '../src/lib/artifact.ts';

test('the policy comes before anything an artifact contains', () => {
  const page = buildSrcdoc('<script>x</script>', 'light');
  assert.ok(page.indexOf('Content-Security-Policy') < page.indexOf('<script>x'));
  assert.match(page, /data-theme="light"/);
});

/** Runs a saved copy's own scripts the way a browser would. */
function open(page, kept = new Map(), tab = { state: null }) {
  const store = { getItem: (k) => kept.get(k) ?? null, setItem: (k, v) => kept.set(k, v) };
  const document = { documentElement: { dataset: {} } };
  const history = Object.assign(tab, { replaceState: (state) => (tab.state = structuredClone(state)) });
  const context = vm.createContext({ localStorage: store, history, document, matchMedia: () => ({ matches: true, addEventListener() {} }) });
  context.window = context;
  const scripts = [...page.matchAll(/<script>([\s\S]*?)<\/script>/g)];
  vm.runInContext(scripts[0][1], context);
  return { breeze: context.breeze, theme: document.documentElement.dataset.theme, scripts: scripts.length };
}

test('a saved copy carries its data and works without Breeze', async () => {
  const data = { note: '</script><b>$& BREEZE_KEY BREEZE_DATA' };
  const page = standalone({ slug: 'trip', title: 'A <b> & c', html: '<p data-theme>Trip</p>' }, data, 1);
  assert.match(page, /<title>A &lt;b> &amp; c<\/title>/);
  assert.match(page, /connect-src 'none'/);
  const kept = new Map();
  const first = open(page, kept);
  assert.equal(first.scripts, 1);
  assert.equal(first.theme, 'light');
  assert.deepEqual({ ...(await first.breeze.getData()) }, data);
  await first.breeze.setData({ note: 'mine' });
  assert.equal((await open(page, kept).breeze.getData()).note, 'mine');
  assert.equal((await first.breeze.getTasks()).length, 0);
  await assert.rejects(first.breeze.readMemory('profile'), /inside Breeze/);
  // A copy saved later starts from its own data.
  assert.equal((await open(standalone({ slug: 'trip', title: 'T', html: '' }, { note: 'new' }, 2), kept).breeze.getData()).note, 'new');
});

test('a reloaded copy uses the newest of its two records', async () => {
  const page = standalone({ slug: 'trip', title: 'T', html: '' }, { n: 0 }, 1);
  const kept = new Map(), tab = { state: null };
  await open(page, kept, tab).breeze.setData({ n: 1 });
  const old = new Map(kept), oldTab = structuredClone({ state: tab.state });
  await open(page, kept, tab).breeze.setData({ n: 2 });
  assert.equal((await open(page, old, tab).breeze.getData()).n, 2);
  assert.equal((await open(page, kept, oldTab).breeze.getData()).n, 2);
  assert.equal((await open(page, new Map()).breeze.getData()).n, 0);
});

test('a saved copy keeps its own title and look', () => {
  const page = standalone({ slug: 'a', title: 'B', html: '<title>Mine</title>' }, {}, 1);
  assert.equal(page.match(/<title/g).length, 1);
  assert.equal(open(page).theme, undefined);
  assert.match(page, /data-theme="dark"/);
});
