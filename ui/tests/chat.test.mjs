import test from 'node:test';
import assert from 'node:assert/strict';
import { answerVersions, conversationRows, activityTargets, hasReceipt, inlineSurfaces, savedTargets } from '../src/lib/chat.ts';
import { argumentRows } from '../src/lib/format.ts';

test('keep a single activity row per group and one link per saved result', () => {
  const first = { role: 'activity', tool_name: 'artifact_write', target: 'week' };
  const second = { role: 'activity', tool_name: 'artifact_data_write', target: 'week' };
  const denied = { role: 'activity', tool_name: 'notebook_propose', target: 'denied', tool_error: true };
  const answer = { role: 'assistant', body: 'The dashboard is ready.' };
  const last = { role: 'activity', tool_name: 'notebook_propose', target: 'plan' };
  const rows = conversationRows([first, second, denied, answer, last]);
  assert.deepEqual(rows, [[first, second, denied], answer, [last]]);
  assert.deepEqual([...activityTargets(rows[0]).dashboards], ['week']);
  assert.equal(activityTargets(rows[0]).notes.size, 0);
  assert.deepEqual([...activityTargets(rows[2]).notes], ['plan']);
});

test('inline surfaces attach to the latest turn per item without stacking duplicates', () => {
  const rows = conversationRows([
    { role: 'user', body: 'show my checklist and today' },
    { role: 'activity', tool_name: 'notebook_read', target: 'n1' },
    { role: 'activity', tool_name: 'briefing_read' },
    { role: 'assistant', body: 'First reply.' },
    { role: 'user', body: 'check my checklist and dashboard again' },
    { role: 'activity', tool_name: 'notebook_propose', target: 'n1' },
    { role: 'activity', tool_name: 'artifact_read', target: 'focus-board' },
    { role: 'activity', tool_name: 'artifact_read', target: 'other', tool_error: true },
    { role: 'assistant', body: 'Second reply.' },
  ]);
  const surfaces = inlineSurfaces(rows);
  // Row 2 is first assistant reply: keeps briefing, while n1 moved to latest turn (row 5).
  assert.deepEqual(surfaces.get(2), { notes: [], dashboards: [], briefing: true });
  // Row 5 is second assistant reply: gets latest n1 + focus-board; a failed read is omitted.
  assert.deepEqual(surfaces.get(5), { notes: ['n1'], dashboards: ['focus-board'], briefing: false });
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

test('a saved change shows its receipt instead of a tool row', () => {
  const call = (tool_name, target, tool_error) => ({ id: tool_name + target, role: 'activity', body: '', tool_name, target, tool_error });
  const receipts = savedTargets([{ id: 'a', role: 'assistant', body: 'Done', saved: [{ id: 's', kind: 'note', action: 'Created', target: 'n1', title: 'List' }] }, { id: 'b', role: 'user', body: '' }]);
  assert.equal(hasReceipt(call('notebook_save', 'n1'), receipts), true);
  assert.equal(hasReceipt(call('notebook_save', 'n1', true), receipts), false);
  assert.equal(hasReceipt(call('notebook_read', 'n1'), receipts), false);
  assert.equal(hasReceipt(call('artifact_write', 'old'), receipts), false);
});

test('approval shows every argument', () => {
  assert.deepEqual(argumentRows('{"to":["a@example.org","b@example.org"],"tags":["a, b"],"body_text":"Hi\\nthere","cc":"","urgent":false}'), [
    { name: 'to', value: 'a@example.org, b@example.org' },
    { name: 'tags', value: '[\n  "a, b"\n]' },
    { name: 'body text', value: 'Hi\nthere' },
    { name: 'cc', value: '(empty)' },
    { name: 'urgent', value: 'false' },
  ]);
  assert.deepEqual(argumentRows('[1]'), []);
  assert.deepEqual(argumentRows('no json'), []);
});
