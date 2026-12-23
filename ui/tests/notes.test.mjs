import test from 'node:test';
import assert from 'node:assert/strict';
import { aboutLines, accessFor, chatTitle, editAbout, inChat, sharing, visibleChats } from '../src/lib/notes.ts';

const about = '# About\n\n- Vegetarian\n* Lives in Lisbon\nPlain line\n';

test('About me shows one row per fact', () => {
  assert.deepEqual(aboutLines(about), [
    { line: 0, heading: true, text: 'About' },
    { line: 2, heading: false, text: 'Vegetarian' },
    { line: 3, heading: false, text: 'Lives in Lisbon' },
    { line: 4, heading: false, text: 'Plain line' },
  ]);
  assert.deepEqual(aboutLines(''), []);
});

test('editing one fact leaves the others as written', () => {
  assert.equal(editAbout(about, 3, ' Lives in\nPorto '), '# About\n\n- Vegetarian\n* Lives in Porto\nPlain line\n');
  assert.equal(editAbout(about, 4, 'Changed'), '# About\n\n- Vegetarian\n* Lives in Lisbon\nChanged\n');
  assert.equal(editAbout(about, 2, ''), '# About\n\n* Lives in Lisbon\nPlain line\n');
  assert.equal(editAbout(about, undefined, 'Has a dog'), about + '- Has a dog\n');
  assert.equal(editAbout('', undefined, 'Has a dog'), '- Has a dog\n');
  assert.equal(editAbout('- Has a dog\n', 0, ' '), '');
  assert.equal(editAbout(about, undefined, '  '), about);
});

test('goal links do not show up as a sharing choice', () => {
  assert.equal(sharing('selected'), 'private');
  assert.equal(sharing('always'), 'always');
  assert.equal(accessFor('private', true), 'selected');
  assert.equal(accessFor('private', false), 'private');
  assert.equal(accessFor('general', true), 'general');
  assert.deepEqual(
    ['private', 'selected', 'local', 'general', 'always'].filter((access) => inChat({ access })),
    ['general', 'always'],
  );
});

test('unused chats stay hidden until opened', () => {
  const threads = [
    { id: 'a', title: 'Trip', preview: '' },
    { id: 'b', title: 'New chat', preview: '', empty: true },
  ];
  assert.deepEqual(
    visibleChats(threads, 'a').map((t) => t.id),
    ['a'],
  );
  assert.deepEqual(
    visibleChats(threads, 'b').map((t) => t.id),
    ['a', 'b'],
  );
  assert.equal(chatTitle(threads[1]), 'New chat');
  assert.equal(chatTitle(threads[0]), 'Trip');
  assert.equal(chatTitle(undefined), 'New chat');
});
