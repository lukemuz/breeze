import test from 'node:test';
import assert from 'node:assert/strict';
import { fromCalendar, toCalendar } from '../src/lib/calendar.ts';

test('preserves international titles, line lengths, punctuation and source dates', () => {
  const rows = [{ text: 'Plan; notes, \\ 🏔'.repeat(15), due: '2028-02-29' }];
  const raw = toCalendar(rows, new Date('2026-12-16T18:00:00Z'));
  assert.ok(raw.includes('DTSTAMP:20261216T180000Z'));
  assert.ok(raw.split('\r\n').every((l) => Buffer.byteLength(l) <= 75));
  assert.deepEqual(fromCalendar(raw), { deadlines: rows, skipped: 0 });
});
test('ignores alarms, cancelled, invalid and recurring events', () => {
  const event = (extra) =>
    ['BEGIN:VEVENT', 'SUMMARY:Review', 'DTSTART;TZID=America/New_York:20261218T190000', extra, 'END:VEVENT'].join('\n');
  const items = [
    event('BEGIN:VALARM\nSUMMARY:wrong\nEND:VALARM'),
    event('STATUS:CANCELLED'),
    event('RRULE:FREQ=MONTHLY'),
    event('DTSTART:20260229'),
  ];
  assert.deepEqual(fromCalendar(items.join('\n')), { deadlines: [{ due: '2026-12-18', text: 'Review' }], skipped: 3 });
});
test('line breaks cannot inject a new event', () => {
  const raw = toCalendar([{ text: 'title\nEND:VEVENT\r\nBEGIN:VEVENT', due: '2026-12-16' }]);
  assert.equal(raw.split('\r\n').filter((l) => l === 'BEGIN:VEVENT').length, 1);
});
