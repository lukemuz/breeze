import test from 'node:test';
import assert from 'node:assert/strict';
import { briefingSections, greeting, daySummary, preview } from '../src/lib/today.ts';

test('greeting uses local time including noon, evening and midnight', () => {
  const local = (hour) => new Date(2026, 0, 15, hour);
  assert.equal(greeting(local(0)), 'Good morning');
  assert.equal(greeting(local(11)), 'Good morning');
  assert.equal(greeting(local(12)), 'Good afternoon');
  assert.equal(greeting(local(18)), 'Good evening');
});

test('Today keeps history, job receipts and dedicated decisions out of the daily rows', () => {
  const job = { kind: 'update', title: 'Codex finished' };
  const chat = { kind: 'update', section: 'news', title: 'Watched item changed', chat: 'chat-1' };
  const task = { kind: 'task', section: 'agenda', due: '2026-01-15' };
  const warning = { kind: 'warning', section: 'health' };
  const reviewed = { ...chat, review: 'reviewed' };
  const snoozed = { ...task, review: 'snoozed' };
  const blocker = { kind: 'blocked', section: 'needs' };
  const decision = { kind: 'decision', section: 'needs' };
  const groups = briefingSections([warning, task, job, chat, reviewed, snoozed, decision, blocker]);
  assert.deepEqual(groups, {
    agenda: [task], needs: [blocker], health: [warning], hidden: [reviewed, snoozed], news: [chat],
  });
});

test('summary prioritizes decisions and overdue work, ignoring reviewed work', () => {
  const day = '2026-01-15';
  const overdue = { section: 'agenda', kind: 'task', due: '2026-01-14' };
  const groups = briefingSections([overdue, { ...overdue, review: 'reviewed' }]);
  assert.equal(daySummary(groups, 1, day), 'One thing needs your attention. 1 item is overdue.');
  assert.equal(daySummary(briefingSections([]), 0, day), 'Nothing needs your attention right now.');
  assert.equal(preview('## **Price drop**\n[Flight](https://example.org) now $248'), 'Price drop Flight now $248');
});
