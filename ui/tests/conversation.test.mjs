import test from 'node:test';
import assert from 'node:assert/strict';
import { isDiff, nearLatest, permissionLabel, startedTask, taskReports } from '../src/lib/chat.ts';

test('follow within 80px, including short conversations and fractional scroll offsets', () => {
  const view = { scrollHeight: 1000, clientHeight: 600 };
  assert.equal(nearLatest({ ...view, scrollTop: 320 }), true);
  assert.equal(nearLatest({ ...view, scrollTop: 319.5 }), false);
  assert.equal(nearLatest({ ...view, scrollTop: 400 }), true);
  assert.equal(nearLatest({ ...view, scrollHeight: 600, scrollTop: 0 }), true);
});

const reply = (body, role = 'assistant') => ({ id: 'r', role, body });

test('a task report names the task and links to its chat', () => {
  const body = '**Findings**\n\n- First\n- Last';
  const read = (header) => taskReports([reply(header + '\n\n' + body)]).get('r');
  assert.deepEqual(read('[Background job report: Find trains finished, chat-Ab_1-2]'), {
    title: 'Find trains', status: 'finished', chat: 'chat-Ab_1-2', body,
  });
  assert.equal(read('[Background job report: Find trains ran into a problem, chat-1]').status, 'ran into a problem');
  // Chats from older versions still read well.
  assert.deepEqual(read('[Background job report: Claude Code finished, job_1]'), { title: 'Claude Code', status: 'finished', chat: undefined, body });
});

test('only a reply that starts with a report header is one', () => {
  const body = '[Background job report: Find trains finished, chat-1]\n\nDone';
  const others = [
    reply(body, 'user'),
    reply(body, 'activity'),
    reply('Here is an example:\n' + body),
    reply(body.replace('finished', 'started')),
    reply(body.replace('chat-', 'task-')),
    reply(body.replace('\n\n', ' ')),
  ];
  for (const m of others) assert.equal(taskReports([m]).size, 0, m.body);
});

test('a step links to the task it started', () => {
  const call = { id: 't', role: 'activity', body: 'Started', tool_name: 'start_task', target: 'chat-1' };
  assert.equal(startedTask(call), 'chat-1');
  assert.equal(startedTask({ ...call, tool_error: true }), undefined);
  assert.equal(startedTask({ ...call, tool_name: 'notebook_read' }), undefined);
});

test('only real diffs are colored', () => {
  assert.equal(isDiff('@@ -1,2 +1,2 @@\n a\n-b\n+c\n'), true);
  assert.equal(isDiff('+new file\n+\n'), true);
  assert.equal(isDiff('$ npm test\n- one\n+ two'), false);
  assert.equal(isDiff(' nothing changed'), false);
});

test('permissions for a folder read as actions, and tools are left to their own list', () => {
  assert.equal(permissionLabel('edit_files'), 'Change files');
  assert.equal(permissionLabel('run:npm test'), 'Run npm test');
  assert.equal(permissionLabel('run outside:git push'), 'Run without limits git push');
  assert.equal(permissionLabel('agent run:make\nmake test'), 'Run make\nmake test');
  assert.equal(permissionLabel('mcp_gmail_send'), undefined);
});
