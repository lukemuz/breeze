// Collapse a burst into one read. During a slow read remember one trailing
// refresh, so the last event is never lost and requests never overlap.
export function coalesceRefresh(load: () => Promise<void>, delay = 120) {
  let timer: ReturnType<typeof setTimeout> | undefined;
  let running = false;
  let pending = false;
  let closed = false;
  const request = () => {
    if (closed) return;
    pending = true;
    if (running || timer !== undefined) return;
    timer = setTimeout(async () => {
      timer = undefined;
      running = true;
      pending = false;
      try {
        await load();
      } finally {
        running = false;
        if (pending) request();
      }
    }, delay);
  };
  return {
    request,
    close() {
      closed = true;
      clearTimeout(timer);
    },
  };
}
