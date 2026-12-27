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
if [ "$1" = --print ]; then
  echo '{"type":"control_response","response":{"request_id":"models","response":{"models":[{"value":"sonnet","displayName":"Sonnet"},{"value":"opus","displayName":"Opus"}]}}}'
  exit 0
fi
echo "$@" > "$HOME/claude.args"
IFS= read -r line
printf '%s' "$line" > "$HOME/claude.input"
pwd > "$HOME/claude.cwd"
case "$line" in
  *'project probe'*)
    echo '{"type":"control_request","request_id":"p","request":{"subtype":"can_use_tool","tool_name":"Read","input":{"file_path":"../beta/test.md"}}}'
    IFS= read -r result
    printf '%s' "$result" > "$HOME/claude.decision"
    ;;
esac
echo '{"type":"result","subtype":"success","session_id":"claude-chat","result":"A train to Kyoto."}'
`,
  { mode: 0o700 },
);
await fs.writeFile(
  home + '/agy',
  `#!/bin/sh
[ "$1" = acp ] || exit 1
exec "${process.execPath}" "$HOME/acp.cjs"
`,
  { mode: 0o700 },
);
await fs.writeFile(home + '/acp.cjs', `
const fs = require('node:fs');
const send = (o) => console.log(JSON.stringify({ jsonrpc: '2.0', ...o }));
const sessionId = 'gemini-chat';
let prompt;
require('node:readline').createInterface({ input: process.stdin }).on('line', (line) => {
  const { id, method, params, result } = JSON.parse(line);
  fs.appendFileSync(process.env.HOME + '/agy.input', line + '\\n');
  if (method === 'session/new') return send({ id, result: { sessionId, models: { availableModels: [{ modelId: 'example-high', name: 'Example (High)' }] } } });
  if (method === 'session/prompt') {
    prompt = id;
    return send({ id: 'review', method: 'session/request_permission', params: {
      sessionId, toolCall: { title: 'Read itinerary', kind: 'read', rawInput: { path: 'itinerary.md' } },
      options: [{ kind: 'allow_always', optionId: 'always' }, { kind: 'allow_once', optionId: 'one' }, { kind: 'reject_once', optionId: 'no' }]
    }});
  }
  if (id === 'review') {
    if (result.outcome.optionId !== 'one') process.exit(1);
    send({ method: 'session/update', params: { sessionId, update: { sessionUpdate: 'agent_message_chunk', content: { type: 'text', text: 'Visit Kyoto in May.' } } } });
    return send({ id: prompt, result: { stopReason: 'end_turn' } });
  }
  send({ id, result: {} });
});
`);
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
  const errors = [];
  page.on('pageerror', (e) => { errors.push(e.message); console.error(e.stack); });
  page.setDefaultTimeout(8000);
  const button = (name) => page.getByRole('button', { name }).filter({ visible: true }).first();
  await page.goto(url);
  await page.getByRole('dialog', { name: 'Welcome to Breeze' }).waitFor();
  assert.equal(page.url(), 'http://' + host + '/');
  assert.equal((await fetch(page.url() + 'api/desktop/launch', { method: 'POST', body: JSON.stringify({ ticket }) })).status, 403);
  if (process.env.BREEZE_TEST_SCREENSHOTS)
    await page.screenshot({ path: process.env.BREEZE_TEST_SCREENSHOTS + '/desktop-install.png', animations: 'disabled' });
  await button(/Antigravity/).click();
  await button('All options').click();
  assert.equal(await page.getByText(/demo/i).count(), 0);
  await button('Set up later').click();
  await page.getByRole('textbox', { name: 'Message Breeze' }).waitFor();
  if (process.env.BREEZE_TEST_SCREENSHOTS)
    await page.screenshot({ path: process.env.BREEZE_TEST_SCREENSHOTS + '/desktop-start.png', animations: 'disabled' });
  await fs.mkdir(home + '/git_repos/alpha', { recursive: true });
  await fs.mkdir(home + '/git_repos/beta');
  await fs.writeFile(home + '/git_repos/alpha/one.md', 'first');
  await fs.writeFile(home + '/git_repos/readme.md', 'Already here');
  const reveal = async (name, expected) => {
    const response = page.waitForResponse((r) => r.url().endsWith('/api/desktop/reveal'));
    await button(name).click();
    assert.equal((await response).status(), 200);
    assert.match(await fs.readFile(home + '/opened', 'utf8'), expected);
  };
  // The first launch is in the unified layout, which tests/calm.mjs covers. The rest is about the classic one.
  await button('Settings').click();
  await button('Switch to classic layout').click();
  await page.locator('header').getByRole('button', { name: 'Library' }).click();
  await reveal('Open in file manager', /\/Documents\/Breeze$/);
  await page.getByRole('main').getByRole('button', { name: 'Add existing folder' }).click();
  await button('Enter path').click();
  await page.getByLabel('Directory path').fill('~/git_repos');
  await button('Add to Library').click();
  await button('readme.md').waitFor();
  await reveal('Open in file manager', /\/git_repos$/);
  await reveal('Show notes on disk', /\/Documents\/Breeze\/git_repos$/);
  assert.deepEqual((await fs.readdir(home + '/git_repos')).sort(), ['alpha', 'beta', 'readme.md']);
  await button('Work in alpha').click();
  await button('one.md').waitFor();
  await reveal('Open in file manager', /\/git_repos\/alpha$/);
  const sidebar = page.locator('aside').first();
  await sidebar.getByRole('button', { name: 'alpha', exact: true }).waitFor();
  assert.equal(await sidebar.getByText('beta').count(), 0);
  await button('Folder options').click();
  await page.getByRole('menuitem', { name: 'Close project' }).click();
  await button('Work in beta').waitFor();
  await sidebar.getByRole('button', { name: 'alpha', exact: true }).waitFor({ state: 'hidden' });
  await button('Work in alpha').click();
  await button('one.md').waitFor();
  await page.reload();
  await button(/Claude Code/).click();
  await button('Start chatting').click();
  await button('New chat').click();
  const composer = page.getByRole('textbox', { name: 'Message Breeze' });
  await composer.fill('/');
  await page.getByRole('listbox', { name: 'Slash commands' }).waitFor();
  await composer.press('ArrowDown');
  await composer.press('Escape');
  await page.getByRole('listbox', { name: 'Slash commands' }).waitFor({ state: 'hidden' });
  await composer.fill('/model');
  await composer.press('Enter');
  await button(/^Sonnet Claude Code/).click();
  await button('Change model. Now using Claude Code · sonnet').waitFor();
  assert.equal(await composer.inputValue(), '');
  const permissions = page.getByRole('combobox', { name: /^Permission to change files/ });
  assert.equal(await permissions.count(), 0, 'general chats cannot change files');
  await composer.fill('First trip');
  await button('Send message').click();
  await page.getByText('A train to Kyoto.', { exact: true }).first().waitFor();
  assert.equal((await once(open(), 'exit'))[0], 0);
  const next = await fs.readFile(home + '/opened', 'utf8');
  assert(next !== url && !next.includes(token));
  await page.goto(next);
  await page.getByText('A train to Kyoto.', { exact: true }).first().waitFor();
  await button('Settings').click();
  await button(/^Model · /).click();
  await button(/^Opus Claude Code/).click();
  await button('Model · opus').waitFor();
  await page.getByRole('checkbox', { name: 'Antigravity', exact: true }).click();
  await button('Model · its own default').click();
  await button(/^Example .*Antigravity/).click();
  await button('Model · example-high').waitFor();
  await button(/First trip/).click();
  await button('Change model. Now using Claude Code · sonnet').click();
  await button(/^Example .*Antigravity/).click();
  await button('Change model. Now using Antigravity · example-high').waitFor();
  assert.match(await fs.readFile(home + '/claude.input', 'utf8'), /git_repos/);
  await composer.fill('What next?');
  await button('Send message').click();
  await page.getByText('Antigravity wants to read a file').waitFor();
  await button('Allow once').click();
  await page.getByText('Visit Kyoto in May.', { exact: true }).first().waitFor();
  const acp = await fs.readFile(home + '/agy.input', 'utf8');
  assert.match(acp, /"modelId":"example-high"/);
  assert.match(acp, /"modeId":"plan"/);
  assert.match(await fs.readFile(home + '/claude.args', 'utf8'), /--model sonnet/);
  assert((await fs.readFile(home + '/agy.input', 'utf8')).includes('A train to Kyoto.'));
  await button('Options for First trip').click();
  page.once('dialog', (d) => d.dismiss());
  await page.getByRole('menuitem', { name: 'Delete chat' }).click();
  await button('Options for First trip').click();
  await page.getByRole('menuitem', { name: 'Archive' }).click();
  await button('Archived chats').click();
  const archives = page.getByRole('dialog', { name: 'Archived chats' });
  await archives.getByText('First trip', { exact: true }).first().click();
  page.once('dialog', (d) => d.accept());
  await archives.getByRole('button', { name: 'Delete chat' }).click();
  await archives.getByText('Chats you archive appear here.').waitFor();
  await button('Close archived chats').click();
  await button('New chat').click();
  await composer.fill('Remove this');
  await button('Send message').click();
  await page.getByText('A train to Kyoto.', { exact: true }).first().waitFor();
  await button('Options for Remove this').click();
  page.once('dialog', (d) => d.accept());
  await page.getByRole('menuitem', { name: 'Delete chat' }).click();
  await button('Options for Remove this').waitFor({ state: 'hidden' });
  await button('Show contents of git_repos').click();
  await sidebar.getByRole('button', { name: 'alpha', exact: true }).click();
  await page.getByRole('main').getByRole('button', { name: 'New chat' }).click();
  await permissions.waitFor();
  assert.equal(await permissions.inputValue(), 'ask');
  await page.getByText('git_repos / alpha', {exact: true}).first().waitFor();
  await permissions.selectOption('auto');
  await composer.fill('project probe');
  await button('Send message').click();
  await page.getByText('Claude Code wants to read a file').waitFor();
  await button('Don’t allow').click();
  await page.getByText('A train to Kyoto.', {exact: true}).first().waitFor();
  assert.equal((await fs.readFile(home + '/claude.cwd','utf8')).trim(), home + '/git_repos/alpha');
  assert.match(await fs.readFile(home + '/claude.args','utf8'), /--permission-mode auto/);
  assert.equal(JSON.parse(await fs.readFile(home + '/claude.decision','utf8')).response.response.behavior, 'deny');
  await button('Settings').click();
  const update = page.getByRole('link', { name: /How to update/ });
  assert.equal(await update.getAttribute('href'), 'https://github.com/lukemuz/breeze/blob/main/docs/install.md#update');
  page.once('dialog', (d) => d.accept());
  await button('Quit Breeze').click();
  await Promise.race([done, delay(5000, null, { ref: false })]);
  assert.equal(app.exitCode, 0);
  assert.deepEqual(errors, []);
  console.log('First launch, single-use login, project hierarchy, file manager, slash commands, agent switching, deletion and quit passed');
} finally {
  if (app.exitCode === null) app.kill();
  await browser?.close();
  await done;
  await fs.rm(home, { recursive: true, force: true });
}
