import type { BriefItem } from './api';

export function greeting(now: Date) {
  const hour = now.getHours();
  return hour < 12 ? 'Good morning' : hour < 18 ? 'Good afternoon' : 'Good evening';
}

export function briefingSections(items: BriefItem[]) {
  const groups: Record<'needs' | 'agenda' | 'news' | 'health' | 'hidden', BriefItem[]> = {
    needs: [], agenda: [], news: [], health: [], hidden: [],
  };
  for (const item of items) {
    // The daemon uses the same selection for Chat. Decisions have their own
    // interactive cards, and records without a section are history only.
    if (!item.section || item.kind === 'decision') continue;
    groups[item.review ? 'hidden' : item.section].push(item);
  }
  groups.agenda.sort((a, b) => (a.due ?? '').localeCompare(b.due ?? ''));
  return groups;
}

export function clockTime(at: string) {
  return new Date(at).toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' });
}

export function daySummary(groups: ReturnType<typeof briefingSections>, decisions: number, day: string) {
  const { agenda, needs, news, health, hidden } = groups;
  const due = agenda.filter((it) => it.due);
  const overdue = due.filter((it) => it.due! < day).length;
  const count = decisions + needs.length;
  const lines = [];
  if (count) lines.push(count === 1 ? 'One thing needs your attention.' : `${count} things need your attention.`);
  if (overdue) lines.push(`${overdue} ${overdue === 1 ? 'item is' : 'items are'} overdue.`);
  else if (due.length) lines.push(`${due.length} ${due.length === 1 ? 'item is' : 'items are'} due today.`);
  if (!lines.length && news.length) lines.push(news.length === 1 ? 'One chat has news.' : `${news.length} chats have news.`);
  if (!lines.length && health.length) lines.push('Some checks need a closer look.');
  if (!lines.length && hidden.some((it) => it.until)) lines.push('Nothing needs you right now. You have reminders snoozed.');
  return lines.join(' ') || 'Nothing needs your attention right now.';
}

// A plain preview keeps long Markdown reports readable in a single row.
// The original report and its links are always available on expansion.
export function preview(text: string) {
  return text.replace(/^\s*#{1,6}\s+/gm, '').replace(/\[([^\]]+)\]\([^)]+\)/g, '$1')
    .replace(/\*\*|__|`/g, '').replace(/\s+/g, ' ').trim();
}
