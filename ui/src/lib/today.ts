import type { BriefItem } from './api';

export function greeting(now: Date) {
  const hour = now.getHours();
  return hour < 12 ? 'Good morning' : hour < 18 ? 'Good afternoon' : 'Good evening';
}

export function briefingSections(items: BriefItem[]) {
  const groups: Record<'needs' | 'agenda' | 'news' | 'health' | 'later' | 'hidden', BriefItem[]> = {
    needs: [], agenda: [], news: [], health: [], later: [], hidden: [],
  };
  for (const item of items) {
    // The daemon uses the same selection for Chat. Decisions have their own
    // interactive cards, and records without a section are history only.
    if (!item.section || item.kind === 'decision') continue;
    groups[item.review ? 'hidden' : item.section].push(item);
  }
  groups.agenda.sort((a, b) => {
    if (a.kind === 'meeting' && b.kind === 'meeting') return Date.parse(a.at) - Date.parse(b.at);
    if (a.kind === 'meeting' || b.kind === 'meeting') return a.kind === 'meeting' ? -1 : 1;
    return (a.due ?? '').localeCompare(b.due ?? '');
  });
  return groups;
}

export function clockTime(at: string) {
  return new Date(at).toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' });
}

export function nextMeeting(agenda: BriefItem[], asOf: string) {
  const next = agenda.find((it) => it.kind === 'meeting' && !it.all_day && Date.parse(it.at) > Date.parse(asOf));
  if (!next) return '';
  const title = next.title && next.title.length <= 48 ? next.title : 'Your next meeting';
  return `${title} starts at ${clockTime(next.at)}.`;
}

export function daySummary(groups: ReturnType<typeof briefingSections>, decisions: number, day: string, asOf: string) {
  const { agenda, needs, news, health, hidden } = groups;
  const next = nextMeeting(agenda, asOf);
  const due = agenda.filter((it) => it.due);
  const overdue = due.filter((it) => it.due! < day).length;
  const count = decisions + needs.length;
  const lines = [];
  if (count) lines.push(count === 1 ? 'One thing needs your attention.' : `${count} things need your attention.`);
  if (next) lines.push(next);
  if (overdue) lines.push(`${overdue} ${overdue === 1 ? 'item is' : 'items are'} overdue.`);
  else if (due.length && !next) lines.push(`${due.length} ${due.length === 1 ? 'item is' : 'items are'} due today.`);
  if (!lines.length && agenda.length) {
    const allDay = agenda.filter((it) => it.all_day).length;
    lines.push(allDay === agenda.length
      ? (allDay === 1 ? 'You have one all-day event.' : `You have ${allDay} all-day events.`)
      : 'You have an event in progress.');
  }
  if (!lines.length && news.length) lines.push(news.length === 1 ? 'One goal has an update.' : `${news.length} goals have updates.`);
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
