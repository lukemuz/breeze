import test from 'node:test';
import assert from 'node:assert/strict';
import { manageUsage, openSignIn } from '../src/lib/signin.ts';

test('sign-in and usage links stay on the expected destinations', async (t) => {
  const opened = [];
  globalThis.window = { open: (...args) => opened.push(args) };
  t.after(() => delete globalThis.window);
  const login = 'https://auth.openai.com/api/accounts/authorize?state=test';
  openSignIn(login);
  assert.deepEqual(opened, [[login, '_blank', 'noopener,noreferrer']]);

  window.__TAURI_INTERNALS__ = { invoke: async (...args) => opened.push(args) };
  await openSignIn(manageUsage);
  assert.deepEqual(opened[1], ['open_sign_in', { url: 'https://chatgpt.com/settings/usage' }]);
  for (const url of [
    'https://auth.openai.com.example.test/api/accounts/authorize',
    'https://wrong@auth.openai.com/api/accounts/authorize',
    'https://auth.openai.com/api/accounts/other',
    'http://auth.openai.com/api/accounts/authorize',
    manageUsage + '?redirect=other',
  ]) {
    assert.throws(() => openSignIn(url), /Invalid sign-in destination/);
  }
  assert.equal(opened.length, 2);
});
