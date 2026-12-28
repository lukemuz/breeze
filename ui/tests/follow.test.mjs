import test from 'node:test';
import assert from 'node:assert/strict';
import { followShort, followStatus, lookTime, ongoing } from '../src/lib/follow.ts';
import { answerVersions } from '../src/lib/chat.ts';

const now = new Date(2026, 0, 14, 22, 0); // A Wednesday.
const at = (day, hour) => new Date(2026, 0, day, hour, 5).toISOString();
const clock = (day, hour) => new Date(2026, 0, day, hour, 5).toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' });

test('the next look names the day only when it is not today', () => {
  assert.equal(lookTime(at(14, 23), now), clock(14, 23));
  assert.equal(lookTime(at(15, 1), now), 'tomorrow ' + clock(15, 1));
  assert.equal(lookTime(at(19, 9), now), new Date(2026, 0, 19).toLocaleDateString(undefined, { weekday: 'long' }) + ' ' + clock(19, 9));
  assert.match(lookTime(at(28, 9), now), /28/);
});

test('status covers every state a chat can be in', () => {
  const f = { what: 'x', since: at(1, 1), next: at(15, 1) };
  assert.equal(followStatus(f, false, now), 'Next look tomorrow ' + clock(15, 1));
  assert.equal(followStatus({ ...f, next: at(14, 1) }, false, now), 'Next look soon');
  assert.equal(followStatus({ ...f, failing: true }, false, now), 'Having trouble · trying again tomorrow ' + clock(15, 1));
  assert.equal(followStatus({ ...f, next: undefined }, false, now), 'Waiting for your reply');
  assert.equal(followStatus({ ...f, next: undefined, paused: true }, false, now), 'Paused');
  assert.equal(followStatus({ ...f, checking: true }, false, now), 'Looking now…');
  assert.equal(followStatus({ ...f, checking: true }, true, now), 'Needs your OK');
});

test('a sidebar row says when a chat looks next', () => {
  const f = { what: 'x', since: at(1, 1), next: at(15, 1) };
  assert.equal(followShort(f, now), clock(15, 1));
  assert.equal(followShort({ ...f, next: at(19, 9) }, now), new Date(2026, 0, 19).toLocaleDateString(undefined, { weekday: 'short' }));
  assert.match(followShort({ ...f, next: at(28, 9) }, now), /28/);
  assert.equal(followShort({ ...f, next: at(14, 1) }, now), 'soon');
  assert.equal(followShort({ ...f, next: undefined }, now), 'Your turn');
  assert.equal(followShort({ ...f, next: undefined, paused: true }, now), 'Paused');
  assert.equal(followShort({ ...f, checking: true }, now), 'now');
});

test('ongoing chats list what needs the user first and paused ones last', () => {
  const chat = (id, follow, asking) => ({ id, title: id, follow, asking });
  const list = ongoing([
    chat('none'),
    chat('paused', { paused: true }),
    chat('later', { next: at(20, 1) }),
    chat('sooner', { next: at(15, 1) }),
    chat('waiting', {}),
    chat('asking', { next: at(20, 1) }, true),
  ]);
  assert.deepEqual(
    list.map((t) => t.id),
    ['asking', 'waiting', 'sooner', 'later', 'paused'],
  );
});

test('a message Breeze started does not count as an answer', () => {
  const replies = { ids: ['a', 'b'], current: 0 };
  const found = answerVersions(
    [
      { id: 'q', role: 'user', replies },
      { id: 'a', role: 'assistant' },
      { id: 'w', role: 'wake' },
      { id: 'news', role: 'assistant' },
    ],
    new Set(),
  );
  assert.deepEqual([...found], [['a', replies]]);
});
