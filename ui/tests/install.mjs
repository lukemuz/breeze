// Linux smoke test. Start the real packaged executable with no existing settings.
import { chromium } from 'playwright-core';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { fileURLToPath } from 'node:url';
import fs from 'node:fs/promises';
import os from 'node:os';
import net from 'node:net';
import assert from 'node:assert/strict';
import { setTimeout as delay } from 'node:timers/promises';

const home = await fs.mkdtemp(os.tmpdir() + '/breeze-install-');
const exe = process.env.BREEZE_TEST_APP || fileURLToPath(new URL('../../bin/Breeze', import.meta.url));
await fs.writeFile(home + '/xdg-open', '#!/bin/sh\nprintf %s "$1" > "$HOME/opened"\n', { mode: 0o700 });
// Stub both protocols. No external accounts or model traffic.
await fs.writeFile(
  home + '/claude',
  `#!/bin/sh
cat > "$HOME/claude.input"
echo '{"type":"result","subtype":"success","session_id":"claude-chat","result":"A train to Kyoto."}'
`,
  { mode: 0o700 },
);
await fs.writeFile(
  home + '/agy',
  `#!/bin/sh
cat > "$HOME/agy.input"
echo '{"event":"result","result":{"conversation_id":"gemini-chat","status":"SUCCESS","response":"Visit Kyoto in May."}}'
`,
  { mode: 0o700 },
);
const socket = net.createServer().listen(0, '127.0.0.1');
await once(socket, 'listening');
const host = '127.0.0.1:' + socket.address().port;
await new Promise((r) => socket.close(r));
let logs = '';
function open() {
  const p = spawn(exe, [], { cwd: home, env: { HOME: home, PATH: home + ':/usr/bin', BREEZE_ADDR: host } });
  p.stderr.on('data', (d) => (logs += d));
  p.stdout.on('data', (d) => (logs += d));
  return p;
}
const app = open();
const done = once(app, 'exit');
let browser;
try {
  for (let i = 0; i < 100 && !(await fs.readFile(home + '/opened', 'utf8').catch(() => '')); i++) await delay(60);
  const url = await fs.readFile(home + '/opened', 'utf8');
  const ticket = new URLSearchParams(new URL(url).hash.slice(1)).get('launch');
  const token = (await fs.readFile(home + '/.breeze/token', 'utf8')).trim();
  assert(ticket && token && !url.includes(token) && !logs.includes(token) && !logs.includes(ticket));
  browser = await chromium.launch({ executablePath: process.env.CHROMIUM || '/usr/bin/chromium', chromiumSandbox: true });
  const page = await browser.newPage();
  page.on('pageerror', (e) => console.error(e.message));
  page.setDefaultTimeout(8000);
  const button = (name) => page.getByRole('button', { name }).filter({ visible: true }).first();
  await page.goto(url);
  await page.getByRole('dialog', { name: 'Welcome to Breeze' }).waitFor();
  assert.equal(page.url(), 'http://' + host + '/');
  assert.equal((await fetch(page.url() + 'api/desktop/launch', { method: 'POST', body: JSON.stringify({ ticket }) })).status, 403);
  if (process.env.BREEZE_TEST_SCREENSHOTS)
    await page.screenshot({ path: process.env.BREEZE_TEST_SCREENSHOTS + '/desktop-install.png', animations: 'disabled' });
  await button(/Antigravity CLI/).click();
  await button('All options').click();
  await button(/Try the demo/).click();
  await page.getByText(/Demo mode · Replies/).waitFor();
  await page.getByRole('textbox', { name: 'Message Breeze' }).fill('First trip');
  await button('Send message').click();
  await page
    .getByText(/Demo mode reply/)
    .first()
    .waitFor();
  assert.equal((await once(open(), 'exit'))[0], 0);
  const next = await fs.readFile(home + '/opened', 'utf8');
  assert(next !== url && !next.includes(token));
  await page.goto(next);
  await page
    .getByText(/Demo mode reply/)
    .first()
    .waitFor();
  await button('Settings').click();
  for (const name of ['Claude Code', 'Antigravity CLI']) {
    const allow = page.getByRole('checkbox', { name: 'Show ' + name + ' in chat' });
    await allow.click();
    await page.getByRole('checkbox', { name: 'Show ' + name + ' in chat', checked: true }).waitFor();
  }
  await button(/First trip/).click();
  for (const [from, to, reply] of [
    ['Demo', 'Claude Code', 'A train to Kyoto.'],
    ['Claude Code', 'Antigravity CLI', 'Visit Kyoto in May.'],
  ]) {
    await button('Change model. Now using ' + from).click();
    await button(new RegExp('^' + to + ' CLI default')).click();
    await button('Change model. Now using ' + to.split(' CLI')[0]).waitFor();
    await page.getByRole('textbox', { name: 'Message Breeze' }).fill('What next?');
    await button('Send message').click();
    await button('Share and send').click();
    await page.getByText(reply, { exact: true }).first().waitFor();
  }
  assert((await fs.readFile(home + '/agy.input', 'utf8')).includes('A train to Kyoto.'));
  await button('Settings').click();
  page.once('dialog', (d) => d.accept());
  await button('Quit Breeze').click();
  await Promise.race([done, delay(5000, null, { ref: false })]);
  assert.equal(app.exitCode, 0);
  console.log('First launch, single-use login, demo, reopen, agent handoff and quit passed');
} finally {
  if (app.exitCode === null) app.kill();
  await browser?.close();
  await done;
  await fs.rm(home, { recursive: true, force: true });
}
