import test from 'node:test';
import assert from 'node:assert/strict';
import { createReply } from '../src/lib/reply.ts';

test('live replies reconcile overlapping snapshots and deltas within a session', () => {
  const reply = createReply();
  const seen = [];
  const stop = reply.subscribe(() => seen.push(reply.get()));
  reply.set('Hi 🌱');
  reply.append('🌱', 5);
  reply.append('🌱!', 6);
  reply.append('gap', 15);
  reply.append('ok');
  stop();
  reply.set('');
  assert.deepEqual(seen, ['Hi 🌱', 'Hi 🌱!', 'Hi 🌱!ok']);
  assert.equal(reply.get(), '');
});

test('a new part of the reply replaces the one before it', () => {
  const reply = createReply();
  reply.append('Look', 4);
  reply.append('ing.', 8);
  // Breeze read a message sent meanwhile, so positions start again.
  reply.append('Blue', 4);
  reply.append(' then.', 10);
  assert.equal(reply.get(), 'Blue then.');
});
