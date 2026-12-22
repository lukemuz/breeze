import test from 'node:test';
import assert from 'node:assert/strict';
import { briefingSections, greeting, daySummary, clockTime, preview } from '../src/lib/today.ts';

test('greeting uses local time including noon, evening and midnight', () => {
  const local = (hour) => new Date(2026, 0, 15, hour);
  assert.equal(greeting(local(0)), 'Good morning');
  assert.equal(greeting(local(11)), 'Good morning');
  assert.equal(greeting(local(12)), 'Good afternoon');
  assert.equal(greeting(local(18)), 'Good evening');
});

test('Today keeps history, job receipts and dedicated decisions out of the daily rows', () => {
  const job = { kind: 'update', title: 'Codex finished' };
  const goal = { kind: 'update', section: 'news', title: 'Watched item changed', goal: 'goal-1' };
  const task = { kind: 'task', section: 'agenda', due: '2026-01-15' };
  const meeting = { kind: 'meeting', section: 'agenda', at: '2026-01-15T10:00:00' };
  const warning = { kind: 'warning', section: 'health' };
  const reviewed = { ...goal, review: 'reviewed' };
  const snoozed = { ...task, review: 'snoozed' };
  const later = { kind: 'possible', section: 'later' };
  const blocker = { kind: 'blocked', section: 'needs' };
  const decision = { kind: 'decision', section: 'needs' };
  const groups = briefingSections([warning, task, job, goal, reviewed, snoozed, decision, meeting, blocker, later]);
  assert.deepEqual(groups, {
    agenda: [meeting, task], needs: [blocker], health: [warning], hidden: [reviewed, snoozed], later: [later], news: [goal],
  });
});

test('summary prioritizes decisions and the next timed meeting, ignoring reviewed work and all-day events', () => {
  const day = '2026-01-15';
  const asOf = day + 'T09:00:00';
  const meetings = ['14', '11', '08', '00'].map((hour) => ({
    kind: 'meeting', title: 'Planning', section: 'agenda', at: day + 'T' + hour + ':00:00', all_day: hour === '00',
  }));
  const overdue = { section: 'agenda', kind: 'task', due: '2026-01-14' };
  const groups = briefingSections([...meetings, overdue, { ...overdue, review: 'reviewed' }]);
  assert.equal(daySummary(groups, 1, day, asOf),
    'One thing needs your attention. Planning starts at ' + clockTime(meetings[1].at) + '. 1 item is overdue.');
  assert.equal(daySummary(briefingSections([]), 0, day, asOf), 'Nothing needs your attention right now.');
  assert.equal(preview('## **Price drop**\n[Flight](https://example.org) now $248'), 'Price drop Flight now $248');
});
