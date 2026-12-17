import type { ChatMessage } from './api';

// A run of tool calls belongs to one step in the conversation. Never merge
// across a message, and keep each receipt even when several update one item.
export function conversationRows(messages: ChatMessage[]) {
  const rows: (ChatMessage | ChatMessage[])[] = [];
  for (const m of messages) {
    const previous = rows.at(-1);
    if (m.role !== 'activity') rows.push(m);
    else if (Array.isArray(previous)) previous.push(m);
    else rows.push([m]);
  }
  return rows;
}

export function activityTargets(calls: ChatMessage[]) {
  const goals = new Set<string>(),
    dashboards = new Set<string>();
  for (const call of calls) {
    if (call.tool_error || !call.target) continue;
    if (call.tool_name === 'goal_create' || call.tool_name === 'goal_update') goals.add(call.target);
    if (call.tool_name === 'artifact_write' || call.tool_name === 'artifact_data_write') dashboards.add(call.target);
  }
  return { goals, dashboards };
}
