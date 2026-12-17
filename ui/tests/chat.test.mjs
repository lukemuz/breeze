import test from 'node:test';
import assert from 'node:assert/strict';
import { conversationRows, activityTargets } from '../src/lib/chat.ts';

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
