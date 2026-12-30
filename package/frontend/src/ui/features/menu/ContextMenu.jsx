import { Fragment, useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore } from 'react';
import { useT } from '../../../i18n/index.jsx';
import { askAnywhere, closeMenu, whatIsAsked } from '../../lib/about.js';
import { Icon } from '../../icons/Icon.jsx';
import { DatabaseTag } from '../../components/database.jsx';
import { Portal, useEscape, usePresence } from '../../components/overlay.jsx';
import { useContents } from './contents.jsx';
import s from './ContextMenu.module.css';

const EDGE = 8;                  // px it keeps from the edges of the window
const TYPED = 700;               // ms in which letters that are typed belong to one word

/** The menu of the right mouse button: what can be done with what it was opened on. Once for the whole app. */
export function ContextMenu() {
  const asked = useSyncExternalStore(whatIsAsked.subscribe, whatIsAsked.getSnapshot);
  useEffect(askAnywhere, []);
  const last = useRef(null);                              // still there while it goes
  if (asked) last.current = asked;
  const { mounted, state } = usePresence(!!asked, 130);
  return mounted && last.current && <Open key={last.current.n} {...last.current} state={state} />;
}

function Open({ x, y, byKey, subject, el, state }) {
  const t = useT();
  const { head, groups } = useContents(subject);
  const items = groups.flat(), open = state !== 'exit';
  const menu = useRef(null), before = useRef(document.activeElement);
  const [at, setAt] = useState(byKey ? 0 : -1);           // the item that is pointed at
  const close = () => { closeMenu(); if (menu.current?.contains(document.activeElement)) before.current?.focus?.({ preventScroll: true }); };
  useEscape(open, close);

  // ---------------------------------------------------------------- where it is
  useLayoutEffect(() => {
    const m = menu.current, w = m.offsetWidth, h = m.offsetHeight, toLeft = x + w > innerWidth - EDGE, up = y + h > innerHeight - EDGE;
    const left = Math.max(EDGE, toLeft ? x - w : x), top = up ? (y - h > EDGE ? y - h : Math.max(EDGE, innerHeight - EDGE - h)) : y;
    Object.assign(m.style, { left: `${left}px`, top: `${top}px`, transformOrigin: `${x - left}px ${y - top}px` });
  }, [x, y, groups.length, items.length]);
  useEffect(() => { menu.current.focus({ preventScroll: true }); }, []);
  // what it is about is marked for as long as it is there
  useEffect(() => {
    if (!el || !open) return undefined;
    el.setAttribute('data-asked', '');
    return () => el.removeAttribute('data-asked');
  }, [el, open]);
  useEffect(() => {
    if (!open) return undefined;
    const gone = () => closeMenu();
    for (const type of ['resize', 'blur', 'hashchange']) window.addEventListener(type, gone);
    return () => { for (const type of ['resize', 'blur', 'hashchange']) window.removeEventListener(type, gone); };
  }, [open]);

  // ---------------------------------------------------------------- choosing
  const light = useRef(null);
  useLayoutEffect(() => {
    const on = menu.current.querySelectorAll('[role="menuitem"]')[at];
    light.current.style.opacity = on ? 1 : 0;
    if (on) { light.current.style.transform = `translateY(${on.offsetTop}px)`; light.current.style.height = `${on.offsetHeight}px`; }
  }, [at]);
  const choose = (item, e) => {
    const r = e.currentTarget.getBoundingClientRect(), point = e.detail ? { x: e.clientX, y: e.clientY } : { x: r.left + 20, y: r.top + r.height / 2 };
    close();
    // once the menu is out of the way
    requestAnimationFrame(() => item.onClick(point));
  };
  const typed = useRef({ text: '', at: 0 });
  const onKey = (e) => {
    const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
    if (step) setAt((i) => (i < 0 ? (step > 0 ? 0 : items.length - 1) : (i + step + items.length) % items.length));
    else if (e.key === 'Home') setAt(0);
    else if (e.key === 'End') setAt(items.length - 1);
    else if (e.key === 'Tab') close();
    else if ((e.key === 'Enter' || e.key === ' ') && at >= 0) menu.current.querySelectorAll('[role="menuitem"]')[at].click();
    else if (e.key.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey) {
      const { text, at: when } = typed.current, word = (e.timeStamp - when < TYPED ? text : '') + e.key.toLowerCase();
      typed.current = { text: word, at: e.timeStamp };
      const from = word.length > 1 ? at : at + 1, order = [...items.slice(from), ...items.slice(0, from)], hit = order.find((x) => x.label.toLowerCase().startsWith(word));
      if (hit) setAt(items.indexOf(hit));
    } else return;
    e.preventDefault();
    e.stopPropagation();
  };
  /** Pressed again somewhere else it is opened for that. */
  const again = (e) => {
    e.preventDefault();
    close();
    const { clientX, clientY } = e, layer = e.currentTarget.parentElement;
    layer.style.pointerEvents = 'none';
    document.elementFromPoint(clientX, clientY)?.dispatchEvent(new PointerEvent('contextmenu', { bubbles: true, cancelable: true, button: 2, pointerType: 'mouse', clientX, clientY }));
    layer.style.pointerEvents = '';
  };

  let n = -1;
  return (
    <Portal>
      <div className={s.layer} data-state={state} data-layer-keep="">
        {/* a press on it takes neither the focus nor a selected text away */}
        <div className={s.curtain} onPointerDown={(e) => { if (e.button !== 2) close(); }} onMouseDown={(e) => e.preventDefault()} onContextMenu={again} onWheel={close} />
        <div ref={menu} className={s.menu} role="menu" aria-label={head?.title ?? t('menu.label')} tabIndex={-1} onKeyDown={onKey} onPointerLeave={() => setAt(-1)} onContextMenu={(e) => e.preventDefault()}>
          {head && (
            <div className={s.head}>
              {head.look}
              <span className={s.names}><b>{head.title}</b>{head.sub && <small>{head.sub}</small>}{head.database && <small><DatabaseTag id={head.database} /></small>}</span>
            </div>
          )}
          <span ref={light} className={s.light} aria-hidden="true" />
          {groups.map((group, g) => (
            <Fragment key={g}>
              {(g > 0 || head) && <i className={s.seam} aria-hidden="true" />}
              {group.map((item) => {
                const i = ++n;
                return (
                  <button key={item.label} type="button" role="menuitem" tabIndex={-1} className={s.item} data-on={i === at} data-danger={item.danger} data-star={item.star} style={{ '--i': i }}
                    onPointerMove={() => { if (i !== at) setAt(i); }} onClick={(e) => choose(item, e)}>
                    <Icon name={item.icon} size={17} /><span>{item.label}</span>{item.keys && <kbd>{item.keys}</kbd>}
                  </button>
                );
              })}
            </Fragment>
          ))}
        </div>
      </div>
    </Portal>
  );
}
