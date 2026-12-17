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

/** Formats a Go duration string ("6h0m0s", "30m0s", "168h0m0s") as "6h", "30m", "1w". */
export function formatInterval(goDuration: string): string {
  const m = /^(?:(\d+)h)?(?:(\d+)m)?(?:(\d+(?:\.\d+)?)s)?$/.exec(goDuration || '');
  if (!m) return goDuration;
  const total = (Number(m[1] || 0) * 3600 + Number(m[2] || 0) * 60 + Number(m[3] || 0)) | 0;
  if (total <= 0) return goDuration;
  const units: [number, string][] = [
    [604800, 'w'],
    [86400, 'd'],
    [3600, 'h'],
    [60, 'm'],
  ];
  for (const [secs, u] of units) {
    if (total % secs === 0) return `${total / secs}${u}`;
  }
  return `${Math.round(total / 60)}m`;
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

export function errorMessage(err: unknown, fallback: string): string {
  return err instanceof Error && err.message ? err.message : fallback;
}
