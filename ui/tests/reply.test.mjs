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
