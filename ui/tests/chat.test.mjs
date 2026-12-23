import test from 'node:test';
import assert from 'node:assert/strict';
import { answerVersions, conversationRows, activityTargets, inlineSurfaces } from '../src/lib/chat.ts';

test('keep a single activity row per group and one link per saved result', () => {
  const first = { role: 'activity', tool_name: 'artifact_write', target: 'week' };
  const second = { role: 'activity', tool_name: 'artifact_data_write', target: 'week' };
  const denied = { role: 'activity', tool_name: 'goal_create', target: 'denied', tool_error: true };
  const answer = { role: 'assistant', body: 'The dashboard is ready.' };
  const last = { role: 'activity', tool_name: 'goal_create', target: 'follow-up' };
  const rows = conversationRows([first, second, denied, answer, last]);
  assert.deepEqual(rows, [[first, second, denied], answer, [last]]);
  assert.deepEqual([...activityTargets(rows[0]).dashboards], ['week']);
  assert.equal(activityTargets(rows[0]).goals.size, 0);
  assert.deepEqual([...activityTargets(rows[2]).goals], ['follow-up']);
});

test('inline surfaces attach to the latest turn per item without stacking duplicates', () => {
  const rows = conversationRows([
    { role: 'user', body: 'show my checklist and today' },
    { role: 'activity', tool_name: 'notebook_read', target: 'n1' },
    { role: 'activity', tool_name: 'briefing_read' },
    { role: 'activity', tool_name: 'goal_read', target: 'g1' },
    { role: 'assistant', body: 'First reply.' },
    { role: 'user', body: 'check my checklist and dashboard again' },
    { role: 'activity', tool_name: 'notebook_propose', target: 'n1' },
    { role: 'activity', tool_name: 'artifact_read', target: 'focus-board' },
    { role: 'activity', tool_name: 'goal_run', target: 'g2', tool_error: true },
    { role: 'assistant', body: 'Second reply.' },
  ]);
  const surfaces = inlineSurfaces(rows);
  // Row 2 is first assistant reply: keeps briefing + g1, while n1 moved to latest turn (row 5).
  assert.deepEqual(surfaces.get(2), { notes: [], goals: ['g1'], dashboards: [], briefing: true });
  // Row 5 is second assistant reply: gets latest n1 + focus-board; errored g2 is omitted.
  assert.deepEqual(surfaces.get(5), { notes: ['n1'], goals: [], dashboards: ['focus-board'], briefing: false });
});

test('the last reply to a question carries its versions', () => {
  const replies = { ids: ['a', 'c'], current: 1 };
  const found = answerVersions(
    [
      { id: 'q1', role: 'user', replies },
      { id: 'c', role: 'assistant' },
      { id: 'tool', role: 'activity' },
      { id: 'd', role: 'assistant' },
      { id: 'job', role: 'assistant' },
      { id: 'q2', role: 'user' },
      { id: 'e', role: 'assistant' },
    ],
    new Set(['job']),
  );
  assert.deepEqual([...found], [['d', replies]]);
});
