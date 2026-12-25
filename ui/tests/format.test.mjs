import assert from 'node:assert/strict';
import test from 'node:test';
import { dayLabel, noteTitle, plainPreview, splitDates } from '../src/lib/format.ts';

const now = new Date(2026, 11, 24, 23, 30);

test('due dates read like a person wrote them', () => {
  assert.equal(dayLabel('2026-12-24', now), 'Today');
  assert.equal(dayLabel('2026-12-25', now), 'Tomorrow');
  assert.equal(dayLabel('2026-12-23', now), 'Yesterday');
  assert.match(dayLabel('2027-01-02', now), /Sat.*Jan.*2|2.*Jan/);
  assert.doesNotMatch(dayLabel('2027-01-02', now), /2027/);
  assert.match(dayLabel('2028-03-03', now), /2028/);
  // Clocks change between these days.
  assert.equal(dayLabel('2026-03-09', new Date(2026, 2, 8, 1)), 'Tomorrow');
});

test('text that is no date stays as it is', () => {
  for (const text of ['', 'soon', '2026-02-31', '2026-13-01', '26-1-1']) assert.equal(dayLabel(text, now), text);
});

test('daily notes are named after their day', () => {
  assert.equal(noteTitle({ title: '2026-12-24', project: 'Daily' }, now), 'Today’s note');
  assert.match(noteTitle({ title: '2026-12-19', project: 'Daily' }, now), /^Note for .*19/);
  assert.equal(noteTitle({ title: '2026-12-24', project: 'Move' }, now), '2026-12-24');
  assert.equal(noteTitle({ title: 'Ideas', project: 'Daily' }, now), 'Ideas');
});

test('only task dates in text are split off', () => {
  assert.deepEqual(splitDates('Call movers @2026-12-26 early'), [
    { text: 'Call movers ' },
    { text: '@2026-12-26', day: '2026-12-26' },
    { text: ' early' },
  ]);
  assert.deepEqual(splitDates('@2026-12-26, then rest'), [{ text: '@2026-12-26', day: '2026-12-26' }, { text: ', then rest' }]);
  for (const text of ['on 2026-12-26', 'me@2026-12-26', '@2026-02-31', '@2026-12-261', 'plain']) assert.deepEqual(splitDates(text), [{ text }]);
});

test('previews show a checklist without Markdown', () => {
  assert.equal(plainPreview('- [ ] Tacos\n- [x] Soup'), '○ Tacos\n✓ Soup');
  assert.doesNotMatch(plainPreview('- [ ] Call movers @2020-01-02'), /@|2020-01/);
});
