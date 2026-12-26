/** Only unsent text belongs in browser storage. A pending send is distinct
 * from whatever the person types next. Binary attachments stay in memory. */
export type Pending = { id: string; text: string; files: string[] };
export type Draft = { text?: string; files?: string[]; pending?: Pending; recovered?: Pending };
export const prefix = (host: string) => 'breeze.work.' + encodeURIComponent(host) + '.';

export function clearWork(host: string) {
  for (const key of Object.keys(localStorage)) if (key.startsWith(prefix(host))) localStorage.removeItem(key);
}

export const draftKey = (host: string, id: string) => prefix(host) + 'draft.' + id;

export function settle(d: Draft, received: boolean): Draft {
  const { pending, ...next } = d;
  if (received || !pending) return next;
  if (next.text || next.files?.length) return { ...next, recovered: pending };
  return { ...next, text: pending.text, files: pending.files };
}
