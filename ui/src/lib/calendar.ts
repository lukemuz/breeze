// A calendar file is an explicit snapshot. Preserve dates as written in the
// source timezone. Do not guess how to expand recurrences or modify a calendar.
type Deadline = { due: string; text: string };

function validDate(value: string) {
  const m = /^(\d{4})(\d{2})(\d{2})(?:T(?:[01]\d|2[0-3])[0-5]\d[0-5]\dZ?)?$/.exec(value);
  if (!m) return '';
  const key = m[1] + '-' + m[2] + '-' + m[3];
  const day = new Date(key + 'T12:00:00Z');
  return Number.isFinite(day.getTime()) && day.toISOString().startsWith(key) ? key : '';
}

export function fromCalendar(raw: string) {
  const deadlines: Deadline[] = [];
  let skipped = 0;
  const lines = raw
    .replace(/\r\n?/g, '\n')
    .replace(/\n[ \t]/g, '')
    .split('\n');
  let fields: Map<string, string> | undefined;
  let nested = 0;
  for (const line of lines) {
    const colon = line.indexOf(':');
    if (colon < 0) continue;
    const key = line.slice(0, colon).split(';')[0].toUpperCase(),
      value = line.slice(colon + 1);
    if (key === 'BEGIN') {
      if (fields) nested++;
      else if (value.toUpperCase() === 'VEVENT') fields = new Map();
    } else if (fields && key === 'END') {
      if (nested) {
        nested--;
        continue;
      }
      if (value.toUpperCase() !== 'VEVENT') continue;
      const due = validDate(fields.get('DTSTART') || '');
      const text = (fields.get('SUMMARY') || '').replace(/\\([,;\\nN])/g, (_, s) => (s.toLowerCase() === 'n' ? ' ' : s)).trim();
      if (
        !due ||
        !text ||
        fields.get('STATUS')?.toUpperCase() === 'CANCELLED' ||
        ['RRULE', 'RDATE', 'RECURRENCE-ID'].some((k) => fields!.has(k))
      )
        skipped++;
      else deadlines.push({ due, text });
      fields = undefined;
    } else if (fields && !nested) fields.set(key, value);
  }
  return { deadlines, skipped };
}

// Fold by UTF-8 octets, never in the middle of a code point.
function fold(line: string) {
  let count = 0,
    out = '';
  const enc = new TextEncoder();
  for (const c of line) {
    const size = enc.encode(c).length;
    if (count + size > 75) {
      out += '\r\n ';
      count = 1;
    }
    out += c;
    count += size;
  }
  return out;
}

export function toCalendar(tasks: Deadline[], now = new Date()) {
  const stamp = now.toISOString().replace(/[-:]/g, '').slice(0, 15) + 'Z';
  const lines = ['BEGIN:VCALENDAR', 'VERSION:2.0', 'PRODID:-//Breeze//Week//EN'];
  for (const [i, t] of tasks.entries()) {
    const day = t.due.replaceAll('-', '');
    if (validDate(day) !== t.due || day.length !== 8) throw new Error('Invalid date');
    const summary = t.text.replace(/[\\;,]/g, '\\$&').replace(/[\r\n]+/g, '\\n');
    lines.push(
      'BEGIN:VEVENT',
      'UID:' + now.getTime() + '-' + i + '@breeze.local',
      'DTSTAMP:' + stamp,
      'DTSTART;VALUE=DATE:' + day,
      'SUMMARY:' + summary,
      'END:VEVENT',
    );
  }
  lines.push('END:VCALENDAR', '');
  return lines.map(fold).join('\r\n');
}
