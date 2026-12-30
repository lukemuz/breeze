// The unified studio screens, on a computer and a phone. Run after make all.
// Uses a temporary home, made-up data, a scripted model and loopback only.
import { chromium, devices } from 'playwright-core';
import { spawn } from 'node:child_process';
import fs from 'node:fs/promises';
import path from 'node:path';
import os from 'node:os';
import crypto from 'node:crypto';
import net from 'node:net';
import http from 'node:http';
import assert from 'node:assert/strict';
import { once } from 'node:events';
import { fileURLToPath } from 'node:url';

const root = fileURLToPath(new URL('../../', import.meta.url));
const wait = (ms) => new Promise((r) => setTimeout(r, ms));
const shots = process.env.BREEZE_TEST_SCREENSHOTS;
const PAGE = `<!doctype html><title>Money</title><style>
:root{--bg:#0f1b1d;--ink:#f3f3ec;--bar:#7fd1b9}[data-theme=light]{--bg:#fbf8f0;--ink:#1d2624;--bar:#2f8f75}
body{margin:0;padding:40px;background:var(--bg);color:var(--ink);font:22px system-ui}h1{font-size:44px;margin:0 0 24px}
div{height:34px;border-radius:17px;background:var(--bar);margin:0 0 16px}</style>
<h1 id="left">€560 left</h1><div style="width:90%"></div><div style="width:42%"></div><div style="width:21%"></div>
<button onclick="breeze.setData({n:1}).then(()=>{document.getElementById('left').textContent='€500 left'})">Spend 60</button>`;

const tmp = await fs.mkdtemp(path.join(os.tmpdir(), 'breeze-studio-'));
const reserve = net.createServer();
await new Promise((r) => reserve.listen(0, '127.0.0.1', r));
const port = reserve.address().port;
await new Promise((r) => reserve.close(r));
const host = '127.0.0.1:' + port;
const url = 'http://' + host;
const token = crypto.randomUUID() + crypto.randomUUID();
const plans = new Map();
const model = http.createServer(async (req, res) => {
  if (req.method !== 'POST') return res.writeHead(404).end();
  let raw = '';
  for await (const part of req) raw += part;
  const { messages } = JSON.parse(raw);
  const words = (m) => (typeof m.content === 'string' ? m.content : JSON.stringify(m.content));
  const at = messages.findLastIndex((m) => m.role === 'user');
  const plan = [...plans].find(([text]) => words(messages[at]).includes(text))?.[1] ?? [];
  const next = plan[messages.slice(at).filter((m) => m.role === 'tool').length] ?? 'All done.';
  res.writeHead(200, { 'Content-Type': 'text/event-stream' });
  const say = (delta, finish_reason = null) =>
    res.write('data: ' + JSON.stringify({ choices: [{ index: 0, delta, finish_reason }] }) + '\n\n');
  if (typeof next === 'string') {
    say({ role: 'assistant', content: next });
    say({}, 'stop');
  } else {
    const [name, args] = next;
    say({
      role: 'assistant',
      tool_calls: [{ index: 0, id: 'call-' + crypto.randomUUID(), type: 'function', function: { name, arguments: JSON.stringify(args) } }],
    });
    say({}, 'tool_calls');
  }
  res.end('data: [DONE]\n\n');
});
await new Promise((r) => model.listen(0, '127.0.0.1', r));

const shop = path.join(tmp, 'code', 'shop');
await fs.mkdir(path.join(shop, 'tests'), { recursive: true });
await fs.writeFile(path.join(shop, 'basket.py'), 'def total(items):\n    return 0\n');
await fs.writeFile(path.join(shop, 'README.md'), '# Shop\n');
const proc = spawn(
  process.env.BREEZE_TEST_HOST || path.join(root, 'bin/breezed'),
  ['-addr', host, '-static', process.env.BREEZE_TEST_UI || path.join(root, 'ui/dist'), '-provider', 'local'],
  {
    cwd: tmp,
    env: {
      PATH: '/usr/bin',
      HOME: tmp,
      BREEZE_TOKEN: token,
      BREEZE_LOCAL_URL: 'http://127.0.0.1:' + model.address().port,
      BREEZE_LOCAL_MODEL: 'Test model',
    },
    stdio: 'ignore',
  },
);
const exited = once(proc, 'exit');
const files = path.join(tmp, 'Documents', 'Breeze');
const call = async (api, body, method = body ? 'POST' : 'GET') => {
  const res = await fetch(url + api, {
    method,
    headers: { 'Content-Type': 'application/json', Authorization: 'Bearer ' + token },
    body: body && JSON.stringify(body),
  });
  if (!res.ok) throw Error(`${method} ${api} ${res.status} ${await res.text()}`);
  return res.json();
};
const until = async (what, check) => {
  for (let i = 0; i < 100; i++) {
    if (await check()) return;
    await wait(60);
  }
  throw Error('Timed out: ' + what);
};
const errors = [];
let browser;
try {
  await until('start', () =>
    fetch(url + '/api/health').then(
      (r) => r.ok,
      () => false,
    ),
  );
  // Notes and pages are ordinary files that people can find.
  await until('files', () =>
    fs.readdir(files).then(
      (all) => all.includes('Project progress.html'),
      () => false,
    ),
  );
  for (const slug of ['focus-board', 'week-planner']) await call('/api/artifacts/' + slug, undefined, 'DELETE');
  const about = await call('/api/notes', { title: 'About me', body: 'Likes short answers', access: 'always', project: '' });
  assert.equal(about.file, 'About me.md');
  await call('/api/projects', { name: 'Lisbon trip', title: 'Lisbon trip' });
  await call('/api/projects', { name: 'shop', title: 'shop', root: shop });
  await call('/api/notes', {
    title: 'Hotels',
    body: '# Hotels\n\nFour so far, all near the tram.\n',
    access: 'general',
    project: 'Lisbon trip',
  });
  await call('/api/artifacts', { slug: 'money', title: 'Money', html: PAGE, pinned: true });
  await fs.writeFile(path.join(files, 'Lisbon trip', 'Tram map.jpg'), 'x');
  const talk = async (title, text, ...answers) => {
    const { thread } = await call('/api/chat/threads', { title: '' });
    plans.set(text, answers);
    await call('/api/chat', { session_id: thread.id, message: text, sync: true });
    await call('/api/chat/threads/' + thread.id, { title }, 'PATCH');
    return thread.id;
  };
  const budget = await talk(
    'Can I afford the trip?',
    'Can I afford the Lisbon trip?',
    'Not quite. The trip comes to €570 and you have €560 left.',
  );
  await call('/api/chat/follow', { session_id: budget, action: 'read' }).catch(() => {});

  browser = await chromium.launch({
    executablePath: process.env.CHROMIUM || '/usr/bin/chromium',
    chromiumSandbox: true,
    args: ['--disable-background-networking', '--no-first-run'],
  });
  const wide = await browser.newContext({ viewport: { width: 1280, height: 800 }, colorScheme: 'dark' });
  const small = await browser.newContext({ ...devices['iPhone 13'], defaultBrowserType: 'chromium', colorScheme: 'dark' });
  const screen = async (context, name) => {
    const page = await context.newPage();
    page.setDefaultTimeout(8000);
    page.on('pageerror', (e) => errors.push(name + ': ' + e.message));
    page.on('console', (m) => m.type() === 'error' && !/Failed to load resource/.test(m.text()) && errors.push(name + ': ' + m.text()));
    const by = (role, label, exact = false) => page.getByRole(role, { name: label, exact }).filter({ visible: true }).first();
    let n = 0;
    return {
      page,
      by,
      name,
      box: page.getByRole('textbox', { name: 'Message Breeze' }),
      title: page.locator('h1.studio-title'),
      async say(text, ...answers) {
        plans.set(text, answers);
        await this.box.fill(text);
        await by('button', 'Send message').click();
      },
      async look(what) {
        await wait(shots ? 400 : 120);
        const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
        assert.ok(over <= 0, `${name} ${what} is ${over}px too wide`);
        if (shots) await page.screenshot({ path: path.join(shots, `${name}-${String(n++).padStart(2, '0')}-${what}.png`) });
      },
    };
  };

  const onComputer = async () => {
    const computer = await screen(wide, 'wide');
    const { page, by } = computer;
    const side = page.locator('#side');
    await page.goto(url + '/#token=' + token);
    await computer.title.filter({ hasText: /Good (morning|afternoon|evening)/ }).waitFor();
    await page.getByText(/caught up|need|new/).first().waitFor();
    // Desktop opens with the workspace sidebar visible by default, with unified Files (no separate Notes/Pages nav).
    await side.waitFor();
    for (const nav of ['Today', 'Settings']) await side.getByRole('button', { name: nav, exact: true }).waitFor();
    for (const nav of ['Notes', 'Pages', 'Ongoing'])
      assert.equal(await side.getByRole('button', { name: nav, exact: true }).count(), 0);
    await side.getByRole('button', { name: 'Search chats, notes and files' }).waitFor();
    await computer.look('start');

    // The model is inside the composer, and can be changed there.
    await by('button', 'Change model. Now using Test model').click();
    const models = page.getByRole('dialog', { name: 'Model for this chat' });
    // A provider that is no longer paid for can be put away, and brought back.
    await models.getByRole('button', { name: 'Hide On your computer' }).click();
    await models.getByRole('button', { name: 'Show On your computer' }).waitFor();
    assert.equal(await models.getByRole('button', { name: /^Test model/ }).count(), 0);
    await computer.look('models-hidden');
    await models.getByRole('button', { name: 'Show On your computer' }).click();
    await models.getByRole('button', { name: /^Test model/ }).waitFor();
    await computer.look('models');
    await page.keyboard.press('Escape');
    // The list shows at once the next time, even while the providers are slow.
    await page.route('**/api/models', () => {});
    await by('button', 'Change model. Now using Test model').click();
    await models.getByRole('button', { name: /^Test model/ }).waitFor();
    await page.unroute('**/api/models');
    await page.keyboard.press('Escape');

    // A photo straight from a camera is shrunk instead of refused.
    const photo = await page.evaluate(async () => {
      const c = Object.assign(document.createElement('canvas'), { width: 4032, height: 3024 });
      const p = c.getContext('2d');
      const noise = p.createImageData(4032, 3024);
      for (let i = 0; i < noise.data.length; i++) noise.data[i] = i % 4 === 3 ? 255 : Math.random() * 255;
      p.putImageData(noise, 0, 0);
      return c.toDataURL('image/jpeg', 0.95).split(',')[1];
    });
    const camera = Buffer.from(photo, 'base64');
    assert.ok(camera.length > 4 * 1024 * 1024, 'the test photo is over the old limit');
    await page.locator('input[type=file]').last().setInputFiles({ name: 'IMG_1.jpeg', mimeType: 'image/jpeg', buffer: camera });
    await page.getByText('IMG_1.jpg').first().waitFor({ state: 'attached' });
    const sent = page.waitForRequest((r) => r.url().endsWith('/api/chat') && r.method() === 'POST');
    await computer.say('What is in this photo?', 'Just noise.');
    const [picture] = (await sent).postDataJSON().attachments;
    assert.equal(picture.media_type, 'image/jpeg');
    assert.ok(picture.data.length < 4 * 1024 * 1024, 'the photo was shrunk');
    await page.getByText('Just noise.').first().waitFor();
    await side.getByRole('button', { name: /New chat/ }).click();
    await computer.title.waitFor();

    // The file explorer opens Breeze by default, showing real notes (.md) and pages (.html) alongside linked folders.
    const row = (name) => side.locator('.studio-tree-row').filter({ has: page.getByTitle(name, { exact: true }) });
    await side.getByText('Can I afford the trip?', { exact: true }).waitFor();
    await row('About me.md').getByText('always').waitFor();
    await side.getByTitle('Money.html', { exact: true }).waitFor();
    await side.getByTitle('Lisbon trip', { exact: true }).click();
    for (const name of ['Hotels.md', 'Tram map.jpg']) await side.getByTitle(name, { exact: true }).waitFor();
    await side.getByTitle('~/code/shop', { exact: true }).click();
    await side.getByTitle('tests', { exact: true }).waitFor();
    await computer.look('sidebar');
    // The whole list folds away and stays so. One click closes every folder.
    const heading = side.getByRole('button', { name: 'Files', exact: true });
    const tree = side.getByRole('region', { name: 'Files' }).locator('.studio-tree-row');
    await heading.click();
    assert.equal(await tree.count(), 0);
    await page.reload();
    await heading.waitFor();
    assert.equal(await heading.getAttribute('aria-expanded'), 'false');
    await heading.click();
    await side.getByTitle('tests', { exact: true }).waitFor();
    await side.getByRole('button', { name: 'Collapse all folders' }).click();
    assert.equal(await tree.count(), 2);
    await computer.look('sidebar-collapsed');
    await tree.locator('.name').first().click();
    await side.getByTitle('Lisbon trip', { exact: true }).click();
    await side.getByTitle('~/code/shop', { exact: true }).click();

    // Any file pins with one click, stays at the top, and unpins from there.
    const pinned = side.getByRole('region', { name: 'Pinned' });
    for (const name of ['Hotels.md', 'README.md']) {
      await row(name).hover();
      await row(name).getByRole('button', { name: 'Pin ' + name }).click();
      await pinned.getByText(name).waitFor();
    }
    await computer.look('pinned');
    await pinned.getByRole('button', { name: 'Pin README.md' }).click();
    await pinned.getByText('README.md').waitFor({ state: 'detached' });

    await row('Lisbon trip').hover();
    await row('Lisbon trip').getByRole('button', { name: 'Options for Lisbon trip' }).click();
    await page.getByRole('menuitem', { name: 'Browse folder' }).click();
    await computer.title.filter({ hasText: 'Lisbon trip' }).waitFor();
    for (const name of ['Hotels.md', 'Tram map.jpg']) await page.getByText(name, { exact: false }).first().waitFor();
    await computer.look('folder');

    // External disk edits and renames update live on focus.
    await fs.writeFile(path.join(files, 'Lisbon trip', 'Hotels.md'), '# Hotels\n\nChanged in another app.\n');
    await fs.rename(path.join(files, 'Lisbon trip', 'Hotels.md'), path.join(files, 'Lisbon trip', 'Places to stay.md'));
    await page.evaluate(() => window.dispatchEvent(new Event('focus')));
    await by('button', /Places to stay\.md/).click();
    await page.getByText('Changed in another app.').first().waitFor();
    await computer.look('note');
    await row('Places to stay.md').getByText('in use').waitFor();
    assert.equal(await side.getByTitle('Hotels.md', { exact: true }).count(), 0, 'a renamed file is not listed twice');

    // Opening a code file in a linked folder, and detaching it right from the composer strip.
    await side.getByTitle('basket.py', { exact: true }).click();
    await page.getByText('def total(items)').first().waitFor();
    await computer.look('code-file');
    await page.getByRole('button', { name: 'Stop using basket.py' }).last().click();
    await by('button', 'Permission to change files and run commands').waitFor();
    await side.getByRole('button', { name: /New chat/ }).click();
    await computer.title.waitFor();
    await page.keyboard.press('Control+b');
    await side.waitFor({ state: 'detached' });

    // Multi-turn chat keeps readable prose, folded steps, and interactive pages.
    await computer.say('How much is left?', 'You have €560 left for this month.');
    await page.getByText('You have €560 left for this month.').first().waitFor();
    await computer.look('answer');
    await computer.say('Read my hotels', ['read_file', { path: 'nothing.txt' }], 'You have four hotels.');
    await page.getByText('You have four hotels.').first().waitFor();
    const work = page.locator('details.work').last();
    assert.equal((await work.innerText()).trim(), 'Took 1 step');
    await computer.look('steps');
    await computer.say('Show me my money', ['show', { kind: 'artifact', id: 'money' }], 'Here it is.');
    const frame = page.frameLocator('iframe[title="Money"]:visible').first();
    await frame.getByText('€560 left').waitFor();
    await computer.look('page');
    await frame.getByRole('button', { name: 'Spend 60' }).click();
    await until('saved data', () =>
      fs.readFile(path.join(files, 'Money.json'), 'utf8').then(
        (t) => /"n":\s*1/.test(t),
        () => false,
      ),
    );

    // Long answers start at their question, and detaching the page clears its context pill.
    const long = Array.from({ length: 40 }, (_, i) => `Paragraph ${i + 1} of a longer answer that takes some room.`).join('\n\n');
    await by('button', 'Back to chat').click();
    await by('button', 'Stop using Money.html').click();
    await computer.say('Tell me everything', long);
    await page.getByText('Paragraph 40 of').waitFor({ state: 'attached' });
    await wait(500);
    assert.ok(
      await page
        .getByText('Tell me everything', { exact: true })
        .first()
        .evaluate((el) => {
          const top = el.getBoundingClientRect().top;
          return top > 0 && top < innerHeight / 3;
        }),
      'a long answer starts at its question',
    );
    await computer.look('long');

    await computer.page.reload();
    await computer.title.filter({ hasText: /Good (morning|afternoon|evening)/ }).waitFor();
  };

  const onPhone = async () => {
    const phone = await screen(small, 'phone');
    await phone.page.goto(url + '/#token=' + token);
    const inBrowser = phone.page.getByRole('button', { name: /Use it in the browser/ });
    await inBrowser.or(phone.title).first().waitFor();
    if (await inBrowser.isVisible()) await inBrowser.click();
    await phone.title.filter({ hasText: /\w/ }).waitFor();
    await phone.look('start');
    await phone.by('button', 'Show sidebar').click();
    await phone.page.locator('#side').getByText('shop', { exact: true }).waitFor();
    await phone.look('sidebar');
    // A pinned page opens from the top of the phone's sidebar even with the files folded away.
    await phone.by('button', 'Files', true).tap();
    await phone.page.getByRole('region', { name: 'Pinned' }).getByText('Money.html').waitFor();
    await phone.look('sidebar-folded');
    await phone.by('button', 'Files', true).tap();
    await phone.page.locator('#side').getByTitle('Lisbon trip', { exact: true }).tap();
    await phone.by('button', 'Options for Lisbon trip').tap();
    await phone.page.getByRole('menuitem', { name: 'Browse folder' }).tap();
    await phone.page.locator('#side').waitFor({ state: 'detached' });
    await phone.look('folder');
    await phone.by('button', /Back/).click();
    await phone.by('button', 'Change model. Now using Test model').waitFor();
    await phone.by('button', /^Money/).click();
    await phone.page
      .frameLocator('iframe[title="Money"]:visible')
      .first()
      .getByText(/€5\d0 left/)
      .waitFor();
    await phone.look('page');
    await phone.say('Is that enough for the trip?', 'Almost. You are €10 short.');
    await phone.page.getByText('Almost. You are €10 short.').first().waitFor();
    await phone.look('answer');
    // A wide table scrolls inside its own box and keeps its words whole.
    await phone.say(
      'Compare the hotels',
      '| Hotel | Neighbourhood | Breakfast | Cancellation | Price |\n|---|---|---|---|---|\n| Alfama House | Near the tram and the river | Included on weekdays | Free until Thursday | €140 |\n| Bairro Rooms | Uphill and lively at night | Not available | Nonrefundable | €95 |',
    );
    const table = phone.page.locator('.breeze-md table').last();
    await table.waitFor();
    assert.ok(await table.evaluate((el) => el.parentElement.scrollWidth > el.parentElement.clientWidth), 'a wide table scrolls');
    await phone.look('table');
  };

  // Both light and dark themes work cleanly, and classic layout stays one click away.
  const themesAndSwitch = async () => {
    const computer = await screen(await browser.newContext({ viewport: { width: 1280, height: 800 }, colorScheme: 'light' }), 'themes');
    const { page, by } = computer;
    const side = page.locator('#side');
    await page.goto(url + '/#token=' + token);
    await computer.title.waitFor();
    await computer.look('light-start');
    await side.getByRole('button', { name: 'Settings', exact: true }).click();
    await computer.look('light-settings');
    await page.getByRole('button', { name: 'Dark', exact: true }).click();
    await computer.look('dark-settings');
    await page.getByRole('button', { name: 'Switch to classic layout' }).click();
    await by('button', 'Use the unified layout').waitFor();
    await by('button', 'Use the unified layout').click();
    await side.waitFor();
  };

  // A message from one device leaves another device's start screen alone.
  const waiting = await screen(await browser.newContext({ viewport: { width: 1280, height: 800 }, colorScheme: 'dark' }), 'waiting');
  await waiting.page.goto(url + '/#token=' + token);
  await waiting.title.waitFor();
  await Promise.all([onComputer(), onPhone(), themesAndSwitch()]);
  assert.ok(await waiting.title.isVisible(), 'the start screen stays');
  assert.equal(await waiting.page.locator('iframe[title="Money"]:not([inert] *)').count(), 0, 'no page opens by itself');

  // Pending approvals and unread proactive updates appear live on every start screen.
  plans.set('Breeze woke itself', ['Flights to Lisbon are €38 cheaper than yesterday.']);
  await Promise.all([
    talk(
      'Flight prices',
      'Watch the flights',
      ['follow_up', { what: 'Watch the flight price', next: '24h', asked: true }],
      'I will look every day.',
    ).then((id) => call('/api/chat/follow', { session_id: id, action: 'check' })),
    call('/api/chat/threads', { title: 'Tidy the shop' }).then(({ thread }) => {
      plans.set('Tidy the shop', [['work_in', { folder: 'shop', why: 'Tidy the code' }], 'The shop is tidy.']);
      return call('/api/chat', { session_id: thread.id, message: 'Tidy the shop' });
    }),
  ]);
  const again = await screen(small, 'phone-later');
  await again.page.goto(url);
  for (const s of [waiting, again]) await s.page.getByText('One thing needs you, and one is new.').waitFor();
  // Sidebar groups chats by live state (Waiting, Ongoing, Idle).
  const wSide = waiting.page.locator('#side');
  await wSide.getByRole('button', { name: /^Waiting/ }).waitFor();
  await wSide.getByRole('button', { name: /^Ongoing/ }).waitFor();
  await wSide.getByRole('button', { name: /Flight prices.*Next look tomorrow.*\d:\d\d/ }).waitFor();
  await wSide.getByRole('button', { name: /^Idle/ }).waitFor();
  // Today shows tasks, scheduled checks, and 1-tap dismissible updates.
  await wSide.getByRole('button', { name: /^Today/ }).click();
  await waiting.page.getByRole('textbox', { name: 'New task' }).waitFor();
  await waiting.page.getByText('Scheduled').first().waitFor();
  await waiting.look('today-before-dismiss');
  await waiting.page.getByRole('button', { name: 'Dismiss Flight prices' }).click();
  // Dismissing clears the unread chat from Start and phone too, with no "Snoozed and reviewed" graveyard.
  await again.page.getByText(/^One thing needs you\.$/).waitFor();
  assert.equal(await waiting.page.getByText(/Snoozed and reviewed/).count(), 0);
  await Promise.all([waiting.look('today-after-dismiss'), again.look('needs')]);
  // The page that manages every schedule opens from Today.
  await waiting.page.getByRole('button', { name: 'Manage' }).click();
  await waiting.page.getByRole('heading', { name: 'Ongoing' }).waitFor();
  await waiting.look('ongoing');
  await again.by('button', /Work in/).click();
  await again.by('button', 'Allow').waitFor();
  await again.look('allow');
  await again.by('button', 'Allow').click();
  await again.page.getByText('The shop is tidy.').first().waitFor();
  await again.look('done');
  await again.page.reload();
  await again.page.getByText(/caught up/).waitFor();
  assert.deepEqual(errors, []);
  console.log('Passed the unified studio screens on a computer and a phone');
} catch (err) {
  if (shots && browser)
    for (const c of browser.contexts())
      for (const [i, p] of c.pages().entries())
        await p.screenshot({ path: path.join(shots, `failed-${browser.contexts().indexOf(c)}-${i}.png`) }).catch(() => {});
  if (errors.length) console.error(errors.join('\n'));
  throw err;
} finally {
  await browser?.close();
  proc.kill();
  await exited;
  model.close();
  await fs.rm(tmp, { recursive: true, force: true });
}
