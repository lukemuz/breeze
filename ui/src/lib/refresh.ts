// Preserve one trailing refresh when changes arrive during a load.
export function coalesceRefresh(load: () => Promise<void>, delay = 120) {
  let timer: ReturnType<typeof setTimeout> | undefined;
  let running = false;
  let pending = false;
  let closed = false;
  const flush = async () => {
    if (closed) return;
    if (running) {
      pending = true;
      return;
    }
    clearTimeout(timer);
    timer = undefined;
    running = true;
    pending = false;
    try {
      await load();
    } finally {
      running = false;
      if (pending) request();
    }
  };
  const request = () => {
    if (closed) return;
    pending = true;
    if (!running && timer === undefined) timer = setTimeout(flush, delay);
  };
  return {
    request,
    flush,
    close() {
      closed = true;
      clearTimeout(timer);
    },
  };
}
