// The messages at the lower edge of the window: which there are, and how long each of them stays. How they look is in components/feedback.jsx.

export const UNDO = 10_000;      // ms in which something that was done can be undone
const LEAST = 1600;              // ms a message has left at least once nobody points at it any more
export const LEAVING = 260;      // ms until one that goes is gone, as in the style sheet

let toasts = [];                 // [{ id, message, tone, icon, action, onDismiss, undo, round, state: 'in' | 'out' }], the last one is the newest
let seq = 0, held = false;
const subs = new Set();
const set = (next) => { toasts = next; for (const fn of subs) fn(); };
export const toastList = { subscribe(fn) { subs.add(fn); return () => subs.delete(fn); }, getSnapshot: () => toasts };

// ------------------------------------------------------------------ their clocks
const clocks = new Map();        // toast → { left (ms), since, timer: null while it is stopped }
const run = (id, left) => { clearTimeout(clocks.get(id)?.timer); clocks.set(id, { left, since: Date.now(), timer: setTimeout(() => leave([id]), left) }); };
const leftOf = (id) => { const c = clocks.get(id); return !c ? 0 : c.timer == null ? c.left : Math.max(0, c.left - (Date.now() - c.since)); };
/** A toast stays while it is pointed at, or its button is focused. */
export const stop = (id) => { const c = clocks.get(id); if (c?.timer != null) { const left = leftOf(id); clearTimeout(c.timer); clocks.set(id, { left, timer: null }); } };
export const goOn = (id) => { const c = clocks.get(id); if (c?.timer === null) run(id, Math.max(LEAST, c.left)); };
/** How much of the time of an undo is over, in ms. */
export const spentOf = (id) => UNDO - leftOf(id);

const undos = () => toasts.filter((t) => t.undo && t.state === 'in');
/** Those that can be undone wait together: whoever looks for one of them would lose the others meanwhile. */
export function holdUndos(on) {
  if (held === on) return;
  held = on;
  for (const { id } of undos()) (on ? stop : goOn)(id);
}
const runUndo = (id) => { run(id, UNDO); if (held) stop(id); };

// ------------------------------------------------------------------ coming and going
/** action: { label, onClick }: what can be done about it · onDismiss(): it is gone, and its button was not pressed */
export function toast(message, { tone = 'info', icon, action, duration = 3800, onDismiss } = {}) {
  const id = ++seq;
  set([...toasts, { id, message, tone, icon, action, onDismiss, state: 'in' }]);
  run(id, duration);
  return id;
}
/** Something was done without asking first, and for a while it can be undone. Each has a countdown of its own. */
export function undoToast(message, { icon, label, onUndo, onDismiss }) {
  const id = ++seq;
  set([...toasts, { id, message, tone: 'info', icon, action: { label, onClick: onUndo }, onDismiss, undo: true, round: 0, state: 'in' }]);
  runUndo(id);
  return id;
}

function leave(ids, acted) {
  const gone = toasts.filter((t) => ids.includes(t.id) && t.state === 'in');
  if (!gone.length) return;
  for (const { id } of gone) { clearTimeout(clocks.get(id)?.timer); clocks.delete(id); }
  set(toasts.map((t) => (gone.includes(t) ? { ...t, state: 'out' } : t)));
  if (!acted) for (const t of gone) t.onDismiss?.();
  setTimeout(() => set(toasts.filter((t) => t.state === 'in' || !gone.some((x) => x.id === t.id))), LEAVING);
}
/** Put away by hand, or with its button (`acted`). Of those that can be undone only the newest is seen, so the one before it comes to light, and has its whole time again. */
export function dismiss(id, acted) {
  const newest = undos().at(-1);
  leave([id], acted);
  const next = undos().at(-1);
  if (newest?.id !== id || !next) return;
  runUndo(next.id);
  set(toasts.map((t) => (t === next ? { ...t, round: t.round + 1 } : t)));
}
export const dismissUndos = () => leave(undos().map((t) => t.id));
export function clearToasts() {
  for (const c of clocks.values()) clearTimeout(c.timer);
  clocks.clear();
  const previous = toasts;
  set([]);
  for (const t of previous) if (t.state === 'in') t.onDismiss?.();
}
