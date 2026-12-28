// Run after make all. Use a temporary home, local test provider and loopback only.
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
(async () => {
  const tmp = await fs.mkdtemp(path.join(os.tmpdir(), 'breeze-test-'));
  const reserve = net.createServer();
  await new Promise((r) => reserve.listen(0, '127.0.0.1', r));
  const port = reserve.address().port;
  await new Promise((r) => reserve.close(r));
  const host = '127.0.0.1:' + port,
    url = 'http://' + host,
    token = crypto.randomUUID() + crypto.randomUUID();
  const requests = [];
  // Tool calls the test model makes next, one for each request.
  const plan = [];
  const model = http.createServer(async (req, res) => {
    if (req.method !== 'POST') return res.writeHead(404).end(); // Only llama.cpp says how much it can read.
    let data = '';
    for await (const part of req) data += part;
    requests.push(JSON.parse(data));
    res.writeHead(200, { 'Content-Type': 'text/event-stream' });
    const next = plan.shift();
    if (next) {
      const [name, args] = next;
      const call = { index: 0, id: 'call-' + requests.length, type: 'function', function: { name, arguments: JSON.stringify(args) } };
      res.write('data: ' + JSON.stringify({ choices: [{ index: 0, delta: { role: 'assistant', tool_calls: [call] } }] }) + '\n\n');
      return res.end('data: {"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}\n\ndata: [DONE]\n\n');
    }
    res.write('data: {"choices":[{"index":0,"delta":{"role":"assistant","content":"I have the updated itinerary."}}]}\n\n');
    res.end('data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}\n\ndata: [DONE]\n\n');
  });
  await new Promise((r) => model.listen(0, '127.0.0.1', r));
  await fs.writeFile(tmp + '/claude', `#!/bin/sh
IFS= read -r line
echo '{"type":"result","subtype":"success","session_id":"test-chat","result":"Here is a plan."}'
`, { mode: 0o700 });
  const proc = spawn(
    process.env.BREEZE_TEST_HOST || path.join(root, 'bin/breezed'),
    [
      '-addr',
      host,
      '-static',
      process.env.BREEZE_TEST_UI || path.join(root, 'ui/dist'),
      '-provider',
      'local',
    ],
    {
      cwd: tmp,
      env: {
        PATH: tmp + ':/usr/bin',
        HOME: tmp,
        BREEZE_TOKEN: token,
        BREEZE_LOCAL_URL: 'http://127.0.0.1:' + model.address().port,
        BREEZE_LOCAL_MODEL: 'Test model',
      },
      stdio: 'ignore',
    },
  );
  const exited = once(proc, 'exit');
  const folder = path.join(tmp, 'Sample');
  await fs.mkdir(folder);
  const sample = path.join(folder, 'brief.md');
  await fs.writeFile(sample, 'First version');
  let browser;
  const errors = [];
  try {
    for (let i = 0; i < 100; i++) {
      if (proc.exitCode !== null) throw Error('test daemon exited');
      if (
        await fetch(url + '/api/health').then(
          (r) => r.ok,
          () => false,
        )
      )
        break;
      await wait(50);
    }
    const call = async (api, body) => {
      const res = await fetch(url + api, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Authorization: 'Bearer ' + token },
        body: JSON.stringify(body),
      });
      if (!res.ok) throw Error(api + ' ' + res.status);
      return res.json();
    };
    await call('/api/settings', { notify: { app_url: 'https://phone.example' } });
    const { code } = await call('/api/phone/code', {});
    browser = await chromium.launch({
      executablePath: process.env.CHROMIUM || '/usr/bin/chromium',
      chromiumSandbox: true,
      args: ['--disable-background-networking', '--no-first-run'],
    });
    const d = await browser.newContext(),
      m = await browser.newContext({ ...devices['iPhone 13'], defaultBrowserType: 'chromium' });
    // These are the screens from before the calm ones, which tests/calm.mjs covers.
    for (const ctx of [d, m])
      await ctx.addInitScript(() => {
        if (self === top && !localStorage.getItem('breeze.screens')) localStorage.setItem('breeze.screens', 'classic');
      });
    const computer = await d.newPage(),
      phone = await m.newPage();
    for (const page of [computer, phone]) {
      page.setDefaultTimeout(10000);
      page.on('pageerror', (e) => errors.push(e.message));
    }
    const box = (p) => p.getByRole('textbox', { name: 'Message Breeze' }),
      send = async (p, text) => {
        await box(p).fill(text);
        await p.getByRole('button', { name: 'Send message' }).click();
      };
    await computer.goto(url + '/#token=' + token);
    await phone.goto(url + '/#phone=' + code);
    await phone.getByRole('heading', { name: 'Add Breeze to your Home Screen' }).waitFor();
    await phone.getByRole('button', { name: /Use it in the browser/ }).click();
    await box(phone).waitFor();
    const again = await fetch(url + '/api/pair', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ code }),
    });
    assert.equal(again.status, 403);
    if (process.env.BREEZE_TEST_SCREENSHOTS) {
      await phone.getByRole('button', { name: 'Surprise me' }).waitFor();
      await phone.screenshot({
        path: path.join(process.env.BREEZE_TEST_SCREENSHOTS, 'start-phone.png'),
        scale: 'css',
        animations: 'disabled',
      });
    }
    await send(computer, 'What can I make with leftover rice?');
    await phone.getByText('What can I make with leftover rice?', { exact: true }).filter({ visible: true }).first().waitFor();
    await phone.getByText('I have the updated itinerary.', { exact: false }).filter({ visible: true }).first().waitFor();
    const photo = path.join(root, 'ui/public/icon-192.png');
    await phone.locator('input[type=file]').last().setInputFiles(photo);
    await phone.getByRole('button', { name: 'Remove icon-192.png' }).waitFor();
    await send(phone, 'Reply while away');
    const received = computer.getByRole('img', { name: 'Image', exact: true });
    await received.waitFor();
    assert.equal(
      await received.evaluate(async (img) => {
        await img.decode();
        return img.naturalWidth;
      }),
      192,
    );
    assert.match(await received.getAttribute('src'), /^blob:/);
    const photoBytes = await received.evaluate(async (img) => Array.from(new Uint8Array(await (await fetch(img.src)).arrayBuffer())));
    assert.deepEqual(Buffer.from(photoBytes), await fs.readFile(photo));
    const preview = await received.getAttribute('src');
    await computer.getByText('Reply while away', { exact: true }).filter({ visible: true }).first().waitFor();
    await phone.getByText('Reply while away', { exact: true }).filter({ visible: true }).first().waitFor();
    await wait(500);
    assert.equal(await received.getAttribute('src'), preview, 'refresh should reuse the authenticated preview');
    await received.click();
    await computer.getByRole('button', { name: 'Show thumbnail' }).getByRole('img').waitFor();
    assert.notEqual(await received.getAttribute('src'), preview);
    await box(phone).pressSequentially('draft while interrupted');
    await phone.reload();
    await box(phone).waitFor();
    await phone.getByText('What can I make with leftover rice?', { exact: true }).filter({ visible: true }).first().waitFor();
    assert.equal(await box(phone).inputValue(), 'draft while interrupted');
    await phone.evaluate(() => navigator.serviceWorker.ready.then(() => true));
    await m.setOffline(true);
    await box(phone).fill('Saved for later');
    await phone.reload();
    await box(phone).waitFor();
    await phone
      .getByText(/Desktop unavailable/)
      .first()
      .waitFor();
    assert.equal(await box(phone).inputValue(), 'Saved for later');
    await wait(750);
    await m.setOffline(false);
    await box(phone).waitFor();
    await phone.getByText('Reply while away', { exact: true }).filter({ visible: true }).first().waitFor();
    assert.equal(await box(phone).inputValue(), 'Saved for later');
    await phone.evaluate(() => {
      const set = Storage.prototype.setItem;
      Storage.prototype.setItem = function (key, value) {
        if (key.includes('.draft.') && JSON.parse(value).pending) {
          Storage.prototype.setItem = set;
          throw new DOMException('Storage full', 'QuotaExceededError');
        }
        set.call(this, key, value);
      };
    });
    await send(phone, 'Hold this until delivery can be tracked');
    await phone.getByText(/Free some browser storage/).waitFor();
    assert.equal(await box(phone).inputValue(), 'Hold this until delivery can be tracked');
    await send(phone, 'Back online');
    await computer.getByText('Back online', { exact: true }).filter({ visible: true }).first().waitFor();
    await phone.route(
      '**/api/chat',
      async (route) => {
        await route.fetch();
        await route.abort('connectionreset');
      },
      { times: 1 },
    );
    await phone.getByText('Back online', { exact: true }).filter({ visible: true }).first().waitFor();
    await wait(400);
    await send(phone, 'Message with a lost acknowledgement');
    await computer.getByText('Message with a lost acknowledgement', { exact: true }).filter({ visible: true }).first().waitFor();

    await phone.waitForFunction(() =>
      Object.keys(localStorage)
        .filter((k) => k.includes('.draft.'))
        .every((k) => !JSON.parse(localStorage[k]).pending),
    );
    assert.equal(await box(phone).inputValue(), '');
    assert.equal(await computer.getByText('Message with a lost acknowledgement', { exact: true }).count(), 1);
    console.log('Passed pairing, two-way chat, photo delivery, offline reload and lost acknowledgment');
    const button = (p, name) => p.getByRole('button', { name, exact: true }).filter({ visible: true }).first();
    const click = (p, name) => button(p, name).click();

    await call('/api/settings', { provider: 'claude', agent: { id: 'claude', on: true } });
    await computer.reload();
    await button(computer, 'Change model. Now using Claude Code').waitFor();
    requests.length = 0;
    await computer.emulateMedia({ colorScheme: 'dark' });
    await click(computer, 'New chat');
    await computer.getByRole('heading', { name: 'What’s on your mind?' }).waitFor();
    const newChat = await computer.evaluate(() => localStorage[Object.keys(localStorage).find((k) => k.endsWith('.chat'))]);
    await call('/api/chat/model', { session_id: newChat, provider: 'local' });
    await button(computer, 'Change model. Now using Test model').waitFor();
    if (process.env.BREEZE_TEST_SCREENSHOTS) {
      await computer.getByRole('button', { name: 'Surprise me' }).waitFor();
      await computer.evaluate(() =>
        Promise.all(
          document
            .getAnimations()
            .filter((a) => a.effect.getTiming().iterations !== Infinity)
            .map((a) => a.finished.catch(() => {})),
        ),
      );
      await computer.screenshot({
        path: path.join(process.env.BREEZE_TEST_SCREENSHOTS, 'start.png'),
        scale: 'css',
        animations: 'disabled',
      });
    }
    await click(computer, 'Surprise me');
    assert((await box(computer).inputValue()).length > 20);
    assert(await box(computer).evaluate((el) => el === document.activeElement));
    await click(computer, 'Change model. Now using Test model');
    await click(computer, 'Use the default from Settings');
    await button(computer, 'Change model. Now using Test model').waitFor({ state: 'hidden' });
    assert((await box(computer).inputValue()).length > 20);
    await send(computer, 'Plan a trip to Lisbon');
    // The folder is a button like the model, and a conversation can change it too.
    await click(computer, 'Change folder. Now in No folder');
    await computer.getByRole('menuitem', { name: 'New folder…' }).click();
    await computer.getByLabel('Folder name').fill('Lisbon trip');
    await click(computer, 'Mint');
    await click(computer, 'Create folder');
    await button(computer, 'Change folder. Now in Lisbon trip').waitFor();
    await button(computer, 'Lisbon trip').last().waitFor();
    await wait(400);
    await computer.locator('header').getByRole('button', { name: 'Lisbon trip' }).click();
    await click(computer, 'New note');
    await computer.getByLabel('Title', { exact: true }).fill('Itinerary');
    await computer
      .getByLabel('Note text', { exact: true })
      .fill(
        '## Friday · Arrive in Alfama\nDinner by the waterfront at 7 pm.\n\n## Saturday · National Tile Museum\nVisit at 2 pm, then walk along the river.\n\n## Sunday · A day to wander\nLeave the day open.\n\n- [ ] Reserve dinner',
      );
    await click(computer, 'Save');
    await button(computer, 'Edit').waitFor();
    await click(computer, 'Edit');
    await computer
      .getByLabel('Note text', { exact: true })
      .fill(
        '## Friday · Arrive in Alfama\nDinner by the waterfront at 6 pm.\n\n## Saturday · National Tile Museum\nVisit at 2 pm, then walk along the river.\n\n## Sunday · A day to wander\nLeave the day open.\n\n- [ ] Reserve dinner',
      );
    await click(computer, 'Save changes');
    await computer.getByText('Dinner by the waterfront at 6 pm.').first().waitFor();
    await computer.getByRole('dialog', { name: 'Edit note' }).waitFor({ state: 'hidden' });
    await wait(150);
    await box(computer).fill('Move the museum to Sunday and leave Saturday open.');
    await click(computer, 'History');
    await computer
      .getByText(/^Before /)
      .first()
      .waitFor();
    await click(computer, 'Close');
    await computer.reload();
    await button(computer, 'Edit').waitFor();
    assert((await box(computer).inputValue()).startsWith('Move'));
    await phone.getByRole('button', { name: /Continue .*Itinerary/ }).click();
    await button(phone, 'Edit').waitFor();
    await phone.locator('header svg[data-color="Mint"]:visible').waitFor();
    await box(phone).fill('Hello');
    await box(phone).press('Enter');
    assert.equal(await box(phone).inputValue(), 'Hello\n');
    await click(phone, 'Back to chat');
    assert.equal(await box(phone).inputValue(), 'Hello\n');
    await click(phone, 'Open note');
    await phone.getByRole('checkbox', { name: 'Reserve dinner' }).click();
    await computer.getByRole('checkbox', { name: 'Reserve dinner', checked: true }).waitFor();
    await computer.getByText('All done', { exact: true }).first().waitFor();
    // A switch from the other device must keep the document and draft.
    const session = await computer.evaluate(() => localStorage[Object.keys(localStorage).find((k) => k.endsWith('.chat'))]);
    await call('/api/chat/model', { session_id: session, provider: 'local' });
    await button(computer, 'Change model. Now using Test model').waitFor();
    assert((await box(computer).inputValue()).startsWith('Move'));
    if (process.env.BREEZE_TEST_SCREENSHOTS) {
      await button(phone, 'Change model. Now using Test model').waitFor();
      await phone.getByText(/Free some browser storage/).waitFor({ state: 'hidden' });
      await box(phone).fill('Can we walk to dinner from the hotel?');
      for (const [name, page] of [
        ['desktop', computer],
        ['phone', phone],
      ]) {
        await page.screenshot({
          path: path.join(process.env.BREEZE_TEST_SCREENSHOTS, name + '.png'),
          scale: 'css',
          animations: 'disabled',
        });
      }
    }
    await click(computer, 'Send message');
    await click(phone, 'Back to chat');
    await phone.getByText('I have the updated itinerary.', { exact: true }).first().waitFor();
    assert.equal(requests.length, 1);
    const history = JSON.stringify(requests[0].messages);
    for (const expected of ['Plan a trip to Lisbon', '6 pm', 'Reserve dinner', 'Move the museum'])
      assert.ok(history.includes(expected), expected);
    assert.ok(!history.includes('Reply while away'));
    await click(phone, 'Change model. Now using Test model');
    await click(phone, 'Use the default from Settings');
    await button(computer, 'Change model. Now using Test model').waitFor({ state: 'hidden' });
    console.log('Passed cross-device model switch and current document handoff');
    await call('/api/settings', { provider: 'local' });
    const openChat = (p) => p.evaluate(() => localStorage[Object.keys(localStorage).find((k) => k.endsWith('.chat'))]);
    const startsIn = async (p, title) => {
      await p.waitForFunction(
        (title) =>
          document.activeElement?.ariaLabel === 'Message Breeze' &&
          !!document.querySelector('.welcome') &&
          !!document.querySelector(`[aria-label="Change folder. Now in ${title || 'No folder'}"]`),
        title,
      );
      return openChat(p);
    };
    await computer.keyboard.press('Control+Shift+O');
    const moved = await startsIn(computer, 'Lisbon trip');
    await computer.keyboard.type('Unsent words');
    await computer.locator('input[type=file]').last().setInputFiles(photo);
    await button(computer, 'Remove icon-192.png').waitFor();
    await click(computer, 'Change folder. Now in Lisbon trip');
    await computer.getByRole('menuitemradio', { name: 'No folder' }).click();
    assert.equal(await startsIn(computer, ''), moved);
    assert.equal(await box(computer).inputValue(), 'Unsent words');
    await button(computer, 'Remove icon-192.png').waitFor();
    await computer.keyboard.press('Control+k');
    await computer.keyboard.press('Control+Shift+O');
    await wait(300);
    await computer.getByRole('button', { name: 'Close search' }).click();
    assert.equal(await openChat(computer), moved, 'the shortcut waits for an open dialog');
    await click(computer, 'New chat in Lisbon trip');
    assert.notEqual(await startsIn(computer, 'Lisbon trip'), moved);
    await box(computer).fill('/new');
    await box(computer).press('Enter');
    await startsIn(computer, 'Lisbon trip');
    await click(computer, 'Library');
    await click(computer, 'New chat');
    await startsIn(computer, '');
    await click(phone, 'New chat');
    await startsIn(phone, 'Lisbon trip');
    console.log('Passed starting a chat in the folder on screen and taking an empty one out');
    await click(computer, 'Add existing folder');
    await click(computer, 'Sample');
    await click(computer, 'Add to Library');
    // A phone can end the permission to work without asking, and give it.
    const start = (p) => p.getByLabel('New chats and tasks start with');
    await start(computer).selectOption('auto');
    await click(phone, 'Show chats');
    await click(phone, 'Sample');
    await phone.waitForFunction(() => document.querySelector('main option[value="auto"]')?.selected);
    await start(phone).selectOption('ask');
    await computer.waitForFunction(() => document.querySelector('main option[value="ask"]').selected);
    await start(phone).selectOption('auto');
    await computer.waitForFunction(() => document.querySelector('main option[value="auto"]').selected);
    await start(phone).selectOption('ask');
    await computer.waitForFunction(() => document.querySelector('main option[value="ask"]').selected);
    await click(phone, 'Back to chat');
    await click(computer, 'brief.md');
    await computer.getByText('First version').waitFor();
    await box(computer).fill('Review this');
    await fs.writeFile(sample, 'Second version');
    await click(computer, 'Send message');
    await computer
      .getByText(/this file changed/i)
      .first()
      .waitFor();
    await click(computer, 'Refresh');
    await computer.getByText('Second version').waitFor();
    assert.equal(await box(computer).inputValue(), 'Review this');
    await click(computer, 'Send message');
    await computer.getByText('I have the updated itinerary.', { exact: false }).filter({ visible: true }).first().waitFor();
    console.log('Passed directory browser, stale file rejection and refresh');

    // A chat that began without a folder picks one up, from the phone.
    await click(phone, 'Show chats');
    await click(phone, 'Library');
    await click(phone, 'New chat');
    await startsIn(phone, '');
    assert.equal(await phone.getByLabel('Permission to change files and run commands').count(), 0);
    plan.push(
      ['work_in', { folder: 'Sample', why: 'Shorten the brief' }],
      ['write_file', { path: 'brief.md', content: 'Third version' }],
    );
    await send(phone, 'Shorten the brief in Sample');
    await phone.getByText('Work in Sample?').waitFor();
    await phone.getByText('Shorten the brief', { exact: false }).last().waitFor();
    await button(phone, 'Approve for me').waitFor();
    if (process.env.BREEZE_TEST_SCREENSHOTS)
      await phone.screenshot({ path: path.join(process.env.BREEZE_TEST_SCREENSHOTS, 'pick-up-phone.png'), scale: 'css', animations: 'disabled' });
    await click(phone, 'Allow');
    await phone.getByText('Change brief.md').waitFor();
    assert.equal(await fs.readFile(sample, 'utf8'), 'Second version');
    await click(phone, 'Approve for me');
    await button(phone, 'Change folder. Now in Sample').waitFor();
    await phone.waitForFunction(() => document.querySelector('[aria-label="Permission to change files and run commands"]')?.value === 'auto');
    await phone.getByText('I have the updated itinerary.').filter({ visible: true }).first().waitFor();
    assert.equal(await fs.readFile(sample, 'utf8'), 'Third version');
    if (process.env.BREEZE_TEST_SCREENSHOTS)
      await phone.screenshot({ path: path.join(process.env.BREEZE_TEST_SCREENSHOTS, 'picked-up-phone.png'), scale: 'css', animations: 'disabled' });
    await click(phone, 'Change folder. Now in Sample');
    await phone.getByRole('menuitemradio', { name: 'No folder' }).click();
    await button(phone, 'Change folder. Now in No folder').waitFor();
    assert.equal(await phone.getByLabel('Permission to change files and run commands').count(), 0);
    console.log('Passed picking up a folder in the middle of a chat, and letting it go');

    await call('/api/notes', { title: 'About me', body: 'Likes trains.', access: 'always' });
    const sidebar = computer.locator('aside').first();
    const library = computer.getByRole('main');
    await box(computer).fill('Unsent question');
    await click(computer, 'Notes');
    await click(computer, 'New');
    await computer.getByRole('textbox', { name: 'Note title' }).fill('Packing');
    await computer.goBack();
    assert.equal(await box(computer).inputValue(), 'Unsent question');
    await click(computer, 'Notes');
    assert.equal(await computer.getByRole('textbox', { name: 'Note title' }).inputValue(), 'Packing');
    await click(computer, 'Save');
    await sidebar.getByRole('button', { name: 'Packing', exact: true }).waitFor();
    await computer.locator('header').getByRole('button', { name: 'Library' }).click();
    await library.getByRole('button', { name: /^Itinerary.*Lisbon trip/ }).waitFor();
    assert.match(await library.getByRole('button', { name: /^(About me|Packing|Itinerary)/ }).first().innerText(), /^About me/);
    // Following a link must not add a step on the way back.
    await computer.getByRole('link', { name: 'Search' }).filter({ visible: true }).click();
    const search = computer.getByRole('dialog', { name: 'Conversation search' });
    await search.waitFor();
    await computer.waitForFunction(() => !location.hash);
    await click(computer, 'Close search');
    await library.getByRole('heading', { name: 'Library' }).waitFor();
    await computer.goBack();
    assert.equal(await box(computer).inputValue(), 'Unsent question');
    // Back must not close a note someone is writing.
    await click(computer, 'Library');
    await click(computer, 'New note');
    await computer.getByLabel('Note text', { exact: true }).fill('Half a thought');
    await computer.goBack();
    await wait(200);
    assert.equal(await computer.getByLabel('Note text', { exact: true }).inputValue(), 'Half a thought');
    await click(computer, 'Cancel');
    await library.getByRole('heading', { name: 'Library' }).waitFor();
    await click(computer, 'Back to chat');
    assert.equal(await box(computer).inputValue(), 'Unsent question');
    await click(computer, 'Show contents of Lisbon trip');
    await sidebar.getByRole('button', { name: 'About me', exact: true }).click();
    await computer.getByText('Likes trains.').filter({ visible: true }).waitFor();
    // The note opened with another chat. Back returns to the one before it.
    await computer.goBack();
    await computer.getByText('Likes trains.').filter({ visible: true }).waitFor({ state: 'hidden' });
    assert.equal(await box(computer).inputValue(), 'Unsent question');
    await click(phone, 'Show chats');
    await click(phone, 'Notes');
    await phone.getByRole('heading', { name: 'Notes', exact: true }).waitFor();
    const [menu, back] = await Promise.all(['Show chats', 'Back to chat'].map((name) => button(phone, name).boundingBox()));
    assert(menu.width >= 40 && menu.x + menu.width <= back.x && back.x < 80, 'both buttons fit at the top left');
    await click(phone, 'Back to chat');
    await box(phone).waitFor();
    console.log('Passed notes in the sidebar and Library, and going back to the chat');
    await click(computer, 'Settings');
    computer.once('dialog', (d) => d.accept());
    await click(computer, 'Sign out');
    await phone.getByRole('heading', { name: 'Sign in to Breeze' }).waitFor();
    assert.equal(await phone.evaluate(() => Object.keys(localStorage).some((k) => k.startsWith('breeze.work.'))), false);

    assert.deepEqual(errors, []);
    console.log('Passed filing, editing, version history, draft restoration, phone handoff, task sync and revocation');
  } finally {
    await browser?.close();
    model.close();
    proc.kill('SIGTERM');
    await exited;
    await fs.rm(tmp, { recursive: true, force: true });
  }
})().catch((e) => {
  console.error(String(e).split('http:')[0].slice(0, 550));
  process.exitCode = 1;
});
