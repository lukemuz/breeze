import test from 'node:test';
import assert from 'node:assert/strict';
import { coalesceRefresh } from '../src/lib/refresh.ts';

test('one state read per burst, one trailing read and no stale timers', async (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  let reads = 0;
  const pending = Promise.withResolvers();
  const queue = coalesceRefresh(() => {
    reads++;
    return pending.promise;
  });
  for (let i = 0; i < 12; i++) queue.request();
  t.mock.timers.tick(119);
  assert.equal(reads, 0);
  t.mock.timers.tick(1);
  queue.request();
  queue.request();
  t.mock.timers.tick(500);
  assert.equal(reads, 1);
  pending.resolve();
  await pending.promise;
  t.mock.timers.tick(120);
  assert.equal(reads, 2);
  await pending.promise;
  queue.request();
  queue.close();
  t.mock.timers.tick(120);
  assert.equal(reads, 2);
});

test('connecting flushes the pending first read and cancels its timer', async (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  let reads = 0;
  const queue = coalesceRefresh(async () => { reads++; });
  queue.request();
  await queue.flush();
  assert.equal(reads, 1);
  t.mock.timers.tick(500);
  assert.equal(reads, 1);
  queue.close();
  await queue.flush();
  assert.equal(reads, 1);
});

test('connecting during a slow fallback schedules one trailing read', async (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  let reads = 0;
  const pending = Promise.withResolvers();
  const queue = coalesceRefresh(async () => {
    reads++;
    await pending.promise;
  });
  queue.request();
  t.mock.timers.tick(120);
  await queue.flush();
  queue.request();
  assert.equal(reads, 1);
  pending.resolve();
  await Promise.resolve();
  await Promise.resolve();
  t.mock.timers.tick(120);
  assert.equal(reads, 2);
  queue.close();
});
