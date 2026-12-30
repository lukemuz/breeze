import type { ChatFollow, ChatThread } from './api';

/** "14:05", "tomorrow 08:00", "Monday 09:00" or "3 Feb 09:00". */
export function lookTime(iso: string, now = new Date()): string {
  const at = new Date(iso);
  const time = at.toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' });
  const day = (d: Date) => Date.UTC(d.getFullYear(), d.getMonth(), d.getDate());
  const days = Math.round((day(at) - day(now)) / 86400000);
  if (days <= 0) return time;
  if (days === 1) return 'tomorrow ' + time;
  if (days < 7) return at.toLocaleDateString(undefined, { weekday: 'long' }) + ' ' + time;
  return at.toLocaleDateString(undefined, { day: 'numeric', month: 'short' }) + ' ' + time;
}

/** Says in a few words what a chat is doing on its own. */
export function followStatus(f: ChatFollow, asking = false, now = new Date()): string {
  if (asking) return 'Needs your OK';
  if (f.checking) return 'Looking now…';
  if (f.paused) return 'Paused';
  if (!f.next) return 'Waiting for your reply';
  const next = Date.parse(f.next) <= now.getTime() ? 'soon' : lookTime(f.next, now);
  return (f.failing ? 'Having trouble · trying again ' : 'Next look ') + next;
}

/** The same for a narrow sidebar row: "08:00" within a day, then "Mon" or "3 Feb". */
export function followShort(f: ChatFollow, now = new Date()): string {
  if (f.checking) return 'now';
  if (f.paused) return 'Paused';
  if (!f.next) return 'Your turn';
  const at = new Date(f.next);
  const days = (at.getTime() - now.getTime()) / 86400000;
  if (days <= 0) return 'soon';
  if (days <= 1) return at.toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' });
  if (days <= 6) return at.toLocaleDateString(undefined, { weekday: 'short' });
  return at.toLocaleDateString(undefined, { day: 'numeric', month: 'short' });
}

/** Chats that keep going, with the ones that need the user first. */
export function ongoing(threads: ChatThread[]): ChatThread[] {
  const rank = (t: ChatThread) => (t.asking ? 0 : t.follow!.paused ? 3 : t.follow!.next ? 2 : 1);
  return threads.filter((t) => t.follow).sort((a, b) => rank(a) - rank(b) || (a.follow!.next ?? '').localeCompare(b.follow!.next ?? ''));
}
