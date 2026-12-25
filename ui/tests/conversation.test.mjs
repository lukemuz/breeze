import test from 'node:test';
import assert from 'node:assert/strict';
import { conversationJobs, nearLatest } from '../src/lib/chat.ts';

test('follow within 80px, including short conversations and fractional scroll offsets', () => {
  const view = { scrollHeight: 1000, clientHeight: 600 };
  assert.equal(nearLatest({ ...view, scrollTop: 320 }), true);
  assert.equal(nearLatest({ ...view, scrollTop: 319.5 }), false);
  assert.equal(nearLatest({ ...view, scrollTop: 400 }), true);
  assert.equal(nearLatest({ ...view, scrollHeight: 600, scrollTop: 0 }), true);
});

const job = { id: 'job_abcdef123456', worker: 'codex', status: 'running', last_log: 'One' };
const call = { role: 'activity', id: 'tool-1', tool_name: 'delegate_codex', target: job.id };

test('link one card per real dispatch in this conversation and refresh its data', () => {
  const other = { ...job, id: 'job_123456abcdef' };
  for (const message of [
    { ...call, tool_error: true },
    { ...call, tool_name: 'delegate_claude' },
    { ...call, tool_name: 'notebook_read' },
    { ...call, target: undefined },
    { role: 'assistant', body: 'Dispatched background job ' + job.id },
  ]) {
    assert.equal(conversationJobs([message], [job, other]).cards.size, 0);
  }
  const messages = [call, { ...call, id: 'tool-2' }];
  assert.deepEqual([...conversationJobs(messages, [other, job]).cards.values()], [job]);
  const updated = { ...job, last_log: 'Two' };
  assert.equal(conversationJobs(messages, [other, updated]).cards.get(call.id), updated);
  assert.equal(conversationJobs(messages, []).cards.size, 0);
});

test('standalone reports retain the full output even after job history expires', () => {
  const body = '**Findings**\n\n- First\n- Last';
  const report = {
    id: 'old', role: 'assistant',
    body: '[Background job report: Claude Code finished, job_1]\n\n' + body,
  };
  const { cards, reports, visible } = conversationJobs([report], []);
  assert.equal(cards.size, 0);
  assert.deepEqual(visible, [report]);
  assert.deepEqual(reports.get(report.id), { worker: 'Claude Code', status: 'finished', jobId: 'job_1', body });
});

test('only standalone assistant report headers trigger a disclosure', () => {
  const body = '[Background job report: Codex CLI failed, job_abcdef123456]\n\nError';
  const messages = [
    { role: 'user', body },
    { role: 'activity', body },
    { role: 'assistant', body: 'Here is an example:\n' + body },
    { role: 'assistant', body: body.replace('failed', 'started') },
    { role: 'assistant', body: body.replace('job_', 'task_') },
    { role: 'assistant', body: body.replace('\n\n', ' ') },
  ];
  const { reports, visible } = conversationJobs(messages, []);
  assert.equal(reports.size, 0);
  assert.deepEqual(visible, messages);
});

test('only hide an exact completion report when a matching card contains the outcome', () => {
  for (const [status, label, text] of [
    ['done', 'finished', 'Output'],
    ['failed', 'failed', 'Problem'],
    ['canceled', 'canceled', 'Job was canceled.'],
  ]) {
    const finished = { ...job, status, summary: 'Output', error: 'Problem' };
    const report = { id: 'report', role: 'assistant', body: '[Background job report: Codex ' + label + ', ' + job.id + ']\n\n' + text };
    const user = { ...report, id: 'user', role: 'user' };
    const reply = { ...report, id: 'reply', body: report.body + ' with added context' };
    const messages = [call, user, report, reply];
    const linked = conversationJobs(messages, [finished]);
    assert.deepEqual(linked.visible, [call, user, reply]);
    assert.deepEqual([...linked.reports.keys()], [reply.id]);
    assert.equal(linked.reports.get(reply.id).body, text + ' with added context');
    assert.deepEqual(conversationJobs(messages, []).visible, messages);
    assert.deepEqual(conversationJobs(messages, [job]).visible, messages);
    const standalone = conversationJobs([report], [finished]);
    assert.deepEqual(standalone.visible, [report]);
    assert.equal(standalone.reports.get(report.id).status, label);
  }
});
