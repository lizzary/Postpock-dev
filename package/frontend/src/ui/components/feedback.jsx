import { useLayoutEffect, useSyncExternalStore } from 'react';
import { Icon } from '../icons/Icon.jsx';
import { Portal } from './overlay.jsx';
import s from './feedback.module.css';

export function Spinner({ size = 16, className }) {
  return (
    <svg className={`${s.spinner} ${className ?? ''}`} width={size} height={size} viewBox="0 0 20 20" aria-hidden="true">
      <circle cx="10" cy="10" r="7.5" fill="none" stroke="currentColor" strokeOpacity=".22" strokeWidth="2" />
      <circle cx="10" cy="10" r="7.5" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeDasharray="14 40" />
    </svg>
  );
}

export function ProgressBar({ value, max = 1, tone = 'star', className, indeterminate }) {
  const p = indeterminate ? null : Math.max(0, Math.min(1, value / (max || 1)));
  return (
    <div className={`${s.bar} ${s[`tone_${tone}`]} ${indeterminate ? s.indeterminate : ''} ${className ?? ''}`} role="progressbar" aria-valuemin={0} aria-valuemax={max} aria-valuenow={indeterminate ? undefined : value}>
      <div className={s.fill} style={p == null ? undefined : { transform: `scaleX(${p})` }} />
    </div>
  );
}

export function ProgressRing({ value, size = 34, stroke = 2, className, children }) {
  const r = (size - stroke) / 2, c = 2 * Math.PI * r;
  return (
    <span className={`${s.ring} ${className ?? ''}`} style={{ width: size, height: size }}>
      <svg width={size} height={size} aria-hidden="true">
        <circle cx={size / 2} cy={size / 2} r={r} fill="none" stroke="currentColor" strokeOpacity=".16" strokeWidth={stroke} />
        <circle className={s.ringArc} cx={size / 2} cy={size / 2} r={r} fill="none" stroke="var(--star)" strokeWidth={stroke} strokeLinecap="round"
          strokeDasharray={c} strokeDashoffset={c * (1 - Math.max(0, Math.min(1, value)))} transform={`rotate(-90 ${size / 2} ${size / 2})`} />
      </svg>
      {children && <span className={s.ringIn}>{children}</span>}
    </span>
  );
}

export const Skeleton = ({ className, style }) => <div className={`${s.skeleton} ${className ?? ''}`} style={style} aria-hidden="true" />;

/** A small vignette: an empty frame on the wall under a crescent moon. */
export function EmptyArt({ size = 132 }) {
  return (
    <svg width={size} height={size * 0.72} viewBox="0 0 132 95" fill="none" aria-hidden="true" className={s.emptyArt}>
      <path d="M96 10.5a8.5 8.5 0 1 0 6.9 13.4 6.9 6.9 0 1 1-6.9-13.4Z" fill="var(--star)" opacity=".85" />
      <circle cx="30" cy="16" r="1.4" fill="var(--ink-4)" /><circle cx="114" cy="40" r="1.1" fill="var(--ink-4)" /><circle cx="18" cy="44" r="1" fill="var(--ink-4)" />
      <path d="M66 22 52 34M66 22l14 12" stroke="var(--ink-4)" strokeWidth="1.3" strokeLinecap="round" />
      <circle cx="66" cy="21" r="2" fill="var(--ink-3)" />
      <rect x="40" y="34" width="52" height="40" rx="2.5" stroke="var(--ink-3)" strokeWidth="1.6" />
      <rect x="46.5" y="40.5" width="39" height="27" rx="1" stroke="var(--line-2)" strokeWidth="1.2" strokeDasharray="2.4 2.6" />
      <path d="M20 86h92" stroke="var(--line-2)" strokeWidth="1.4" strokeLinecap="round" />
    </svg>
  );
}

export function Empty({ title, children, action, compact }) {
  return (
    <div className={`${s.empty} ${compact ? s.emptyCompact : ''}`}>
      <EmptyArt size={compact ? 104 : 132} />
      <div className={s.emptyTitle}>{title}</div>
      {children && <div className={s.emptyBody}>{children}</div>}
      {action && <div className={s.emptyAction}>{action}</div>}
    </div>
  );
}

/** Connection status dot. Unsupported built-ins have no login action. */
export function StatusDot({ status, className }) {
  const tone = status === 'preparing' ? 'verifying' : status === 'unsupported' ? 'disconnected' : status;
  return <span className={`${s.dot} ${s[`dot_${tone}`] ?? ''} ${className ?? ''}`} aria-hidden="true" />;
}

// ------------------------------------------------------------------ toasts
let toasts = [];
let seq = 0;
const subs = new Set();
const set = (next) => { toasts = next; for (const fn of subs) fn(); };
const clocks = new Map();        // toast → { timer, until, left (ms, while it is stopped) }
const run = (id, ms) => clocks.set(id, { timer: setTimeout(() => dismiss(id), ms), until: Date.now() + ms, left: null });
/** A toast stays while it is pointed at, or its button is focused. */
const stop = (id) => { const c = clocks.get(id); if (c && c.left == null) { clearTimeout(c.timer); c.left = Math.max(1600, c.until - Date.now()); } };
const goOn = (id) => { const c = clocks.get(id); if (c?.left != null) run(id, c.left); };
/** Those of the same pile that lie under a toast, the uppermost first. */
const under = (t) => (t.undo ? toasts.filter((x) => x.undo && x.state === 'in' && x.id < t.id).reverse() : []);

/** action: { label, onClick }: what can be done about it */
export function toast(message, { tone = 'info', icon, action, duration = 3800, onDismiss } = {}) {
  const id = ++seq;
  set([...toasts, { id, message, tone, icon, action, onDismiss, state: 'in' }]);
  run(id, duration);
  return id;
}
/**
 * Something was done without asking first, and for a while it can be undone; a line shows how much of that is left. These lie
 * on a pile: only the last one is seen, and once it was undone, the one before.
 */
export function undoToast(message, { icon, label, onUndo, onDismiss, lasts = 10_000 }) {
  const id = ++seq;
  for (const x of toasts) if (x.undo) clearTimeout(clocks.get(x.id)?.timer);
  set([...toasts, { id, message, tone: 'info', icon, action: { label, onClick: onUndo }, onDismiss, undo: lasts, state: 'in' }]);
  run(id, lasts);
}
export function clearToasts() {
  for (const c of clocks.values()) clearTimeout(c.timer);
  clocks.clear();
  const previous = toasts;
  set([]);
  for (const item of previous) if (item.state === 'in') item.onDismiss?.();
}

/** acted: its button was pressed, so what is under it has its turn; otherwise that goes as well */
export function dismiss(id, acted) {
  const it = toasts.find((t) => t.id === id);
  if (it?.state !== 'in') return;
  const [next, ...rest] = under(it), gone = new Set([id, ...(acted ? [] : [next, ...rest].filter(Boolean).map((t) => t.id))]);
  for (const x of gone) { clearTimeout(clocks.get(x)?.timer); clocks.delete(x); }
  if (acted && next) run(next.id, next.undo);
  set(toasts.map((t) => (gone.has(t.id) ? { ...t, state: 'out' } : t)));
  if (!acted) for (const entry of toasts) if (gone.has(entry.id)) entry.onDismiss?.();
  setTimeout(() => set(toasts.filter((t) => !gone.has(t.id))), 260);
}
/** For a window with a bar of buttons at its lower edge: messages stand over it, not on it, for as long as it is there. bar: a ref to it */
export function useToastsAbove(bar) {
  useLayoutEffect(() => {
    const { style } = document.documentElement, el = bar.current, box = el.closest('[role="dialog"]');
    const place = () => style.setProperty('--toasts', `${Math.round(innerHeight - el.getBoundingClientRect().top) + 12}px`);
    // the window may still be on its way to its place
    const settled = (e) => { if (e.target === box) place(); };
    const ro = new ResizeObserver(place);
    ro.observe(el);
    box?.addEventListener('transitionend', settled);
    window.addEventListener('resize', place);
    return () => { ro.disconnect(); box?.removeEventListener('transitionend', settled); window.removeEventListener('resize', place); style.removeProperty('--toasts'); };
  }, [bar]);
}
const TONE_ICON = { info: 'info', ok: 'check-circle', warn: 'alert', error: 'x-circle' };

export function Toaster() {
  const list = useSyncExternalStore((fn) => { subs.add(fn); return () => subs.delete(fn); }, () => toasts);
  const top = list.findLast((t) => t.undo && t.state === 'in');
  const single = list.filter((t) => !t.undo), pile = list.filter((t) => t.undo && (t === top || (t.state === 'out' && t.id > (top?.id ?? 0))));
  return (
    <Portal>
      <div className={s.toasts} aria-live="polite">
        {pile.length > 0 && <div className={s.pile}>{pile.slice(-2).map((t) => <Toast key={t.id} t={t} more={Math.min(2, under(t).length)} />)}</div>}
        {single.map((t) => <Toast key={t.id} t={t} />)}
      </div>
    </Portal>
  );
}
/** Pressing it anywhere else than on its button puts it away. */
function Toast({ t, more }) {
  const { id, action } = t;
  return (
    <div className={`${s.toast} ${s[`toast_${t.tone}`]}`} data-state={t.state} data-more={more} inert={t.state === 'out'} onClick={() => dismiss(id)}
      onPointerEnter={() => stop(id)} onPointerLeave={() => goOn(id)} onFocus={() => stop(id)} onBlur={() => goOn(id)}>
      <Icon name={t.icon ?? TONE_ICON[t.tone]} size={18} className={s.toastIcon} />
      <span className={s.toastMsg}>{t.message}</span>
      {action && <button type="button" className={s.toastAction} onClick={(e) => { e.stopPropagation(); action.onClick(); dismiss(id, true); }}>{action.label}</button>}
      {t.undo && <i className={s.toastTime} style={{ animationDuration: `${t.undo}ms` }} />}
    </div>
  );
}
