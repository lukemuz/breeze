import test from 'node:test';
import assert from 'node:assert/strict';
import { chatDefaults, readSelection } from '../src/lib/connections.ts';

const gmail = {
  remote: true,
  tools: [
    { id: 'threads', read_only: true },
    { id: 'read', read_only: true },
    { id: 'draft', read_only: false },
  ],
};
const custom = { tools: [{ id: 'custom', read_only: true }] };

test('default access is limited to connected services in main chat', () => {
  assert.deepEqual(chatDefaults([custom, gmail], false), []);
  assert.deepEqual(chatDefaults([custom, gmail], true), ['threads', 'read', 'draft']);
  assert.deepEqual(chatDefaults([custom], true), []);
});

test('a service read checkbox never adds writes or changes another service', () => {
  const partial = readSelection(gmail, ['custom', 'read']);
  assert.equal(partial.selected, false);
  assert.deepEqual(partial.withReads, ['custom', 'threads', 'read']);
  assert.deepEqual(partial.without, ['custom']);
  const full = readSelection(gmail, [...partial.withReads, 'draft']);
  assert.equal(full.selected, true);
  assert.deepEqual(full.without, ['custom', 'draft']);
});
