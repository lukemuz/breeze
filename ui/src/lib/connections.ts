import type { MCPServer } from './api';

export function chatDefaults(servers: MCPServer[] | undefined, mainChat: boolean) {
  return mainChat ? (servers?.filter((s) => s.remote).flatMap((s) => s.tools.map((t) => t.id)) ?? []) : [];
}

// Service-level access only adds reads. A write always has its own checkbox.
export function readSelection(server: MCPServer, current: string[]) {
  const reads = new Set(server.tools.filter((t) => t.read_only).map((t) => t.id));
  const rest = current.filter((id) => !reads.has(id));
  const count = current.length - rest.length;
  return {
    count,
    total: reads.size,
    selected: count > 0 && count === reads.size,
    without: rest,
    withReads: [...rest, ...reads],
  };
}
