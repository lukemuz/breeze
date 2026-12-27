// Only the live reply subscribes to token changes. Positions count UTF-16
// code units and can overlap the snapshot taken when a device reconnects.
// They start again when Breeze reads a message sent while it was working.
export function createReply() {
  let text = '';
  const listeners = new Set<() => void>();
  const set = (next: string) => {
    if (text === next) return;
    text = next;
    for (const notify of listeners) notify();
  };
  return {
    subscribe(notify: () => void) {
      listeners.add(notify);
      return () => listeners.delete(notify);
    },
    get: () => text,
    set,
    append(delta: string, position?: number) {
      if (!position) return set(text + delta);
      if (position === delta.length) return set(delta);
      const missing = position - text.length;
      if (missing > 0 && missing <= delta.length) set(text + delta.slice(-missing));
    },
  };
}
