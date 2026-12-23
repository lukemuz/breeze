export function dayKey(d = new Date()) {
  return [d.getFullYear(), String(d.getMonth() + 1).padStart(2, '0'), String(d.getDate()).padStart(2, '0')].join('-');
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
  return err instanceof Error && err.message ? err.message : fallback;
}
