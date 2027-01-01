import { useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore } from 'react';
import { useT } from '../../i18n/index.jsx';
import { Icon } from '../icons/Icon.jsx';
import { LEAVING, UNDO, dismiss, dismissUndos, goOn, holdUndos, spentOf, stop, toastList } from '../lib/toasts.js';
import { Portal, usePresence } from './overlay.jsx';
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
export { clearToasts, dismiss, toast, undoToast } from '../lib/toasts.js';

/** For a window with a bar of buttons at its lower edge: messages stand over it, not on it, for as long as it is there. bar: a ref to it */
export function useToastsAbove(bar) {
  useLayoutEffect(() => {
    const { style } = document.documentElement, el = bar.current, box = el.closest('[role="dialog"]');
    const place = () => { if (bars.at(-1) === place) style.setProperty('--toasts', `${Math.round(innerHeight - el.getBoundingClientRect().top) + 12}px`); };
    bars.push(place);
    // the window may still be on its way to its place
    const settled = (e) => { if (e.target === box) place(); };
    const ro = new ResizeObserver(place);
    ro.observe(el);
    box?.addEventListener('transitionend', settled);
    window.addEventListener('resize', place);
    return () => { ro.disconnect(); box?.removeEventListener('transitionend', settled); window.removeEventListener('resize', place); bars.splice(bars.indexOf(place), 1); if (bars.length) bars.at(-1)(); else style.removeProperty('--toasts'); };
  }, [bar]);
}
const bars = [];                 // of the windows that lie over each other, that of the topmost last
const TONE_ICON = { info: 'info', ok: 'check-circle', warn: 'alert', error: 'x-circle' };
/**
 * A message waits while it is pointed at. One that comes up under a mouse at rest is not: messages come up where the button was that has just
 * been pressed, such as "Delete" for chosen posts, and would stay until somebody happens to move the mouse.
 */
const whilePointedAt = (hold) => {
  const point = (e) => { if (e.pointerType !== 'mouse' || e.movementX || e.movementY) hold(true); };
  return { onPointerEnter: point, onPointerMove: point, onPointerLeave: () => hold(false) };
};

export function Toaster() {
  const list = useSyncExternalStore(toastList.subscribe, toastList.getSnapshot);
  const undos = list.filter((t) => t.undo);
  return (
    <Portal>
      <div className={s.toasts} aria-live="polite">
        {undos.length > 0 && <Undos list={undos} />}
        {list.filter((t) => !t.undo).map((t) => (
          <div key={t.id} className={`${s.toast} ${s[`toast_${t.tone}`]}`} data-state={t.state} inert={t.state === 'out'} onClick={() => dismiss(t.id)}
            {...whilePointedAt((on) => (on ? stop : goOn)(t.id))} onFocus={() => stop(t.id)} onBlur={() => goOn(t.id)}><Message t={t} /></div>
        ))}
      </div>
    </Portal>
  );
}
function Message({ t: { id, icon, tone, message, action } }) {
  return (
    <>
      <Icon name={icon ?? TONE_ICON[tone]} size={18} className={s.toastIcon} />
      <span className={s.toastMsg}>{message}</span>
      {action && <button type="button" className={s.toastAction} onClick={(e) => { e.stopPropagation(); action.onClick(); dismiss(id, true); }}>{action.label}</button>}
    </>
  );
}

/**
 * What can be undone, on one card. Of several only the newest is seen until the others are asked for; then each has its line, which shows how
 * much of its time is left. They wait while they are pointed at, and while all of them are shown.
 */
function Undos({ list }) {
  const t = useT();
  const here = list.filter((x) => x.state === 'in'), newest = here.at(-1) ?? list.at(-1), several = here.length > 1;
  const [over, setOver] = useState(false), [focused, setFocused] = useState(false), [all, setAll] = useState(false);
  const others = usePresence(all && several, LEAVING), held = over || focused || others.mounted;
  const card = useRef(null);
  useEffect(() => { if (!several) setAll(false); }, [several]);
  useEffect(() => { holdUndos(held); }, [held]);
  useEffect(() => () => holdUndos(false), []);             // what is taken away under the pointer is not left by it
  useEffect(() => {
    if (!all) return undefined;
    const away = (e) => { if (!card.current?.contains(e.target)) setAll(false); };
    document.addEventListener('pointerdown', away, true);
    return () => document.removeEventListener('pointerdown', away, true);
  }, [all]);
  const rows = () => [...card.current?.querySelectorAll('[data-id][data-state="in"]') ?? []];
  /** With the keyboard one goes on to the line beside it, or to the one that comes to light: the button that was pressed goes with its own. */
  const follow = (e) => {
    if (e.detail) return;
    const row = e.target.closest('[data-id]'), nr = [...row.querySelectorAll('button')].indexOf(e.target.closest('button')), before = rows(), at = before.indexOf(row);
    requestAnimationFrame(() => (before[at + 1] ?? before[at - 1] ?? rows()[0])?.querySelectorAll('button')[nr]?.focus());
  };
  /** Escape closes the list that is open, and nothing that lies under it. */
  const close = (e) => { if (e.key === 'Escape' && all) { e.stopPropagation(); setAll(false); } };
  const shown = others.mounted ? list : list.filter((x) => x === newest || (x.state === 'out' && x.id > newest.id));
  return (
    <section ref={card} className={s.undos} data-state={newest.state} data-several={several} data-all={others.mounted} data-held={held}
      {...whilePointedAt(setOver)} onFocus={(e) => setFocused(e.target.matches(':focus-visible'))} onBlur={() => setFocused(false)} onKeyDown={close}>
      <div className={s.undosHead} inert={!several} aria-live="off">
        <div>
          <button type="button" aria-expanded={all} onClick={() => setAll(!all)}><span className="num">{t('common.undoSeveral', { n: Math.max(2, here.length) })}</span><Icon name="chevron-up" size={14} /></button>
          <button type="button" onClick={dismissUndos}>{t('common.dismissAll')}</button>
        </div>
      </div>
      {/* the newest comes first, at the lower edge: it stays in view however long the list is */}
      <div className={s.undoRows} onClickCapture={follow}>
        {shown.toReversed().map((x) => (
          <div key={x.id} className={s.undo} data-id={x.id} data-state={x.state} data-other={x !== newest && others.mounted ? others.state : undefined} inert={x.state === 'out'}>
            <div>
              <Message t={x} />
              <button type="button" className={s.toastClose} onClick={() => dismiss(x.id)} aria-label={t('common.dismiss')}><Icon name="close" size={15} /></button>
              <TimeLeft key={x.round} id={x.id} />
            </div>
          </div>
        ))}
      </div>
    </section>
  );
}
/** The time that is left, running out along the lower edge. */
function TimeLeft({ id }) {
  const [spent] = useState(() => spentOf(id));
  return <i className={s.toastTime} style={{ animationDuration: `${UNDO}ms`, animationDelay: `-${spent}ms` }} />;
}
