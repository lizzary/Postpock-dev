// One event bus for server snapshots, invalidations and local completions.
const listeners = new Set();
export const events = {
  subscribe(fn) {
    listeners.add(fn);
    return () => listeners.delete(fn);
  },
};
export function emit(topic, data) {
  for (const fn of [...listeners]) fn(topic, data);
}

export function store(initial) {
  let value = initial;
  const subscribers = new Set();
  return {
    getSnapshot: () => value,
    subscribe(fn) {
      subscribers.add(fn);
      return () => subscribers.delete(fn);
    },
    set(next) {
      if (Object.is(next, value)) return;
      value = next;
      for (const fn of subscribers) fn();
    },
  };
}

const TOPICS = ['access', 'settings', 'connections', 'tasks', 'models', 'gpu', 'index', 'library',
  'favorites', 'indexStatus', 'checklists', 'snapshots', 'stats', 'mcpKeys', 'databases', 'reset'];

// EventSource doesn't expose 401 or reconnect on every HTTP failure. Probe the session
// on failure and after a hidden interval, and invalidate topics missed while offline.
export function connectEvents(probe) {
  let source, retry, sleep, stopped = false, paused = false, failures = 0, attempt = 0;
  const close = () => {
    clearTimeout(retry);
    source?.close();
    source = null;
  };
  const reconnect = async () => {
    if (stopped || paused) return;
    const id = ++attempt;
    try {
      if (await probe() && id === attempt && !stopped && !paused) open();
    } catch {
      if (id === attempt) schedule();
    }
  };
  const schedule = () => {
    if (stopped || paused) return;
    close();
    retry = setTimeout(reconnect, Math.min(30_000, 1000 * 2 ** failures++));
  };
  const open = () => {
    close();
    const stream = source = new EventSource('/api/events');
    stream.onopen = () => { failures = 0; };
    stream.onerror = () => { if (stream === source) schedule(); };
    for (const topic of TOPICS) stream.addEventListener(topic, (e) => {
      if (stream !== source) return;
      let data;
      try { data = JSON.parse(e.data); } catch { schedule(); return; }
      emit(topic, data);
    });
  };
  const hide = () => { paused = true; close(); };
  const visibility = () => {
    clearTimeout(sleep);
    if (document.hidden) sleep = setTimeout(hide, 60_000);
    else if (paused) { paused = false; reconnect(); }
  };
  document.addEventListener('visibilitychange', visibility);
  window.addEventListener('pagehide', hide);
  window.addEventListener('pageshow', visibility);
  open();
  visibility();
  return () => {
    stopped = true;
    close();
    clearTimeout(sleep);
    document.removeEventListener('visibilitychange', visibility);
    window.removeEventListener('pagehide', hide);
    window.removeEventListener('pageshow', visibility);
  };
}
