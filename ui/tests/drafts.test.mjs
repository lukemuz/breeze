import { test } from 'node:test';
import assert from 'node:assert/strict';
import { draftKey, settle } from '../src/lib/drafts.ts';

test('A send receipt never clobbers a newer draft', () => {
  const pending = { id: '1', text: 'first', files: ['ticket.png'] };
  assert.deepEqual(settle({ pending, text: 'next' }, true), { text: 'next' });
  assert.deepEqual(settle({ pending, text: 'next' }, false), { text: 'next', recovered: pending });
  assert.deepEqual(settle({ pending }, false), { text: 'first', files: ['ticket.png'] });
  assert.notEqual(draftKey('https://a', 'main'), draftKey('https://b', 'main'));
  assert.notEqual(draftKey('https://a', '1'), draftKey('https://a', '2'));
});
