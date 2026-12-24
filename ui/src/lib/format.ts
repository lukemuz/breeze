export function dayKey(d = new Date()) {
  return [d.getFullYear(), String(d.getMonth() + 1).padStart(2, '0'), String(d.getDate()).padStart(2, '0')].join('-');
}

/** "Today", "Tomorrow", "Sat, Dec 26", or "Mar 3, 2028" when it is far away. */
export function dayLabel(key: string, now = new Date()): string {
  const m = /^(\d{4})-(\d\d)-(\d\d)$/.exec(key);
  if (!m) return key;
  const day = new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]));
  if (dayKey(day) !== key) return key;
  const at = (d: Date) => Date.UTC(d.getFullYear(), d.getMonth(), d.getDate());
  const days = Math.round((at(day) - at(now)) / 86400000);
  if (days === 0) return 'Today';
  if (days === 1) return 'Tomorrow';
  if (days === -1) return 'Yesterday';
  return day.toLocaleDateString(
    undefined,
    Math.abs(days) < 300 ? { weekday: 'short', month: 'short', day: 'numeric' } : { year: 'numeric', month: 'short', day: 'numeric' },
  );
}

/** A daily note is titled with its date. */
export function noteTitle(n: { title: string; project?: string }, now = new Date()): string {
  const day = n.project === 'Daily' ? dayLabel(n.title, now) : n.title;
  if (day === n.title) return day;
  return day === 'Today' || day === 'Yesterday' || day === 'Tomorrow' ? day + '’s note' : 'Note for ' + day;
}

export type DatedText = { text: string; day?: string };

/** Splits "Call movers @2026-12-26" so the date can be shown in words. */
export function splitDates(text: string): DatedText[] {
  const parts: DatedText[] = [];
  let from = 0;
  for (const m of text.matchAll(/(^|\s)@(\d{4}-\d\d-\d\d)(?![\w-])/g)) {
    if (dayLabel(m[2]) === m[2]) continue;
    const at = m.index + m[1].length;
    if (at > from) parts.push({ text: text.slice(from, at) });
    parts.push({ text: '@' + m[2], day: m[2] });
    from = at + m[2].length + 1;
  }
  if (from < text.length) parts.push({ text: text.slice(from) });
  return parts;
}

/** A note's checklist without its Markdown, for a line or two of preview. */
export function plainPreview(body: string): string {
  const lines = body.replace(/^(\s*)[-*] \[( |x|X)\] /gm, (_, indent, done) => indent + (done === ' ' ? '○ ' : '✓ '));
  return splitDates(lines)
    .map((p) => (p.day ? '· ' + dayLabel(p.day) : p.text))
    .join('');
}

export function relativeTime(iso?: string): string {
  if (!iso || iso.startsWith('0001-')) return '';
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return '';
  const diff = Math.floor((Date.now() - t) / 1000);
  const abs = Math.abs(diff);
  let s: string;
  if (abs < 45) s = 'just now';
  else if (abs < 3600) s = `${Math.round(abs / 60)}m`;
  else if (abs < 86400) s = `${Math.round(abs / 3600)}h`;
  else s = `${Math.round(abs / 86400)}d`;
  if (s === 'just now') return s;
  return diff >= 0 ? `${s} ago` : `in ${s}`;
}

export function formatApprovalDetail(raw: string): string {
  try {
    const obj = JSON.parse(raw);
    if (obj && typeof obj === 'object' && typeof obj.prompt === 'string') {
      return obj.work_dir ? `${obj.prompt}\n\nFolder: ${obj.work_dir}` : obj.prompt;
    }
    return JSON.stringify(obj, null, 2);
  } catch {
    return raw;
  }
}

function argumentText(value: unknown): string {
  if (typeof value === 'string') return value || '(empty)';
  // A short list of words reads better without brackets.
  if (Array.isArray(value) && value.length && value.every((v) => typeof v === 'string' && v && !/[,\n]/.test(v))) return value.join(', ');
  return JSON.stringify(value, null, 2);
}

/** Lists every argument of a tool call for review, or nothing if it is no object. */
export function argumentRows(raw: string): { name: string; value: string }[] {
  try {
    const args = JSON.parse(raw);
    if (!args || typeof args !== 'object' || Array.isArray(args)) return [];
    return Object.entries(args).map(([name, value]) => ({
      name: name.replaceAll('_', ' '),
      value: argumentText(value),
    }));
  } catch {
    return [];
  }
}

export function errorMessage(err: unknown, fallback: string): string {
  const text = (err instanceof Error && err.message) || fallback;
  return text[0].toUpperCase() + text.slice(1);
}
