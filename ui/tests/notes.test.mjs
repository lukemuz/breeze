import test from 'node:test';
import assert from 'node:assert/strict';
import { chatTitle, inChat, ownChats, sharing, sharingOptions, topNotes } from '../src/lib/notes.ts';

test('older access values show as a sharing choice', () => {
  assert.equal(sharing('selected'), 'private');
  assert.equal(sharing('always'), 'always');
  assert.equal(sharing('local'), 'local');
  assert.ok(!sharingOptions.some((o) => o.id === 'local'), 'no longer offered');
  assert.deepEqual(
    ['private', 'selected', 'local', 'general', 'always'].filter((access) => inChat({ access })),
    ['general', 'always'],
  );
});

test('the chat list leaves out background tasks, unless they need the user', () => {
  const threads = [
    { id: 'a', title: 'Trip' },
    { id: 'b', title: 'Find trains', parent: 'a' },
    { id: 'c', title: 'Find hotels', parent: 'a', asking: true },
    { id: 'd', title: 'Its chat is gone', parent: 'x' },
  ];
  const listed = (active) => ownChats(threads, active).map((t) => t.id).join('');
  assert.equal(listed('a'), 'acd');
  assert.equal(listed('b'), 'abcd');
});

test('About me comes before the latest notes, wherever it is kept', () => {
  const notes = [
    { id: 'a', project: 'Trip' },
    { id: 'b', project: '' },
    { id: 'me', project: 'Home' },
    { id: 'c', project: '' },
  ];
  const listed = (...args) => topNotes(notes, ...args).map((n) => n.id).join(' ');
  assert.equal(listed('me', 2), 'me a b');
  assert.equal(listed('me', 3, ''), 'me b c');
  assert.equal(listed('', 1, ''), 'b');
});

test('untitled chats have a name', () => {
  assert.equal(chatTitle({ id: 'b', title: 'New chat', empty: true }), 'New chat');
  assert.equal(chatTitle({ id: 'a', title: 'Trip' }), 'Trip');
  assert.equal(chatTitle(undefined), 'New chat');
});
