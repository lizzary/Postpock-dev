// Pointer-driven reordering for a list or grid of elements that carry `data-reorder-id`.
// The dragged element follows the pointer, an insertion marker shows where it will land, and the scroll area
// (an element, or the page) scrolls by itself while the pointer rests near one of its edges.
// A finger has to rest on an element for a moment to take hold of it; before that it scrolls.
import { useCallback, useEffect, useRef, useState } from 'react';
import { rest, scrollsUnlessHeld } from './hold.js';

const THRESHOLD = 5;     // px the pointer travels before a press becomes a drag
const EDGE = 56;         // px from a scroll edge where auto-scroll starts, or a fifth of an area that is narrow
const SPEED = 16;        // px per frame at the very edge

const scrollPos = (el) => (el ? [el.scrollLeft, el.scrollTop] : [window.scrollX, window.scrollY]);

/**
 * @param {object} o
 * @param {React.RefObject<HTMLElement>} o.listRef   container of the items
 * @param {React.RefObject<HTMLElement>} [o.scrollRef] scrolling element (default: the page)
 * @param {'row'|'grid'} [o.mode]   'row': one horizontal line; 'grid': rows that wrap
 * @param {'x'|'y'} [o.axis]        direction that auto-scrolls
 * @param {{top?:() => number}} [o.inset] px of the scroll area that are covered by sticky bars
 * @param {(id: string, index: number) => void} o.onDrop index = position among the other items
 * @returns {{ dragId: string|null, marker: {left:number,top:number,width:number,height:number}|null, handle: (id: string) => object }}
 */
export function useReorder({ listRef, scrollRef, mode = 'grid', axis = 'y', inset, onDrop, disabled }) {
  const [dragId, setDragId] = useState(null);
  const [marker, setMarker] = useState(null);
  const st = useRef(null);
  const drop = useRef(onDrop);
  drop.current = onDrop;

  const items = () => [...(listRef.current?.querySelectorAll('[data-reorder-id]') ?? [])];

  /** Where the pointer would insert the item, and the marker for that gap. */
  const target = (x, y, id) => {
    const others = items().filter((el) => el.dataset.reorderId !== id);
    if (!others.length) return null;
    const rects = others.map((el) => el.getBoundingClientRect());
    let index, ref, after;
    if (mode === 'row') {
      index = rects.filter((r) => r.left + r.width / 2 < x).length;
      after = index === others.length;
      ref = after ? rects[index - 1] : rects[index];
    } else {
      let best = 0, bestD = Infinity;
      rects.forEach((r, i) => {
        const dx = x < r.left ? r.left - x : x > r.right ? x - r.right : 0;
        const dy = y < r.top ? r.top - y : y > r.bottom ? y - r.bottom : 0;
        const d = dy * 4 + dx;
        if (d < bestD) { bestD = d; best = i; }
      });
      ref = rects[best];
      after = x > ref.left + ref.width / 2;
      index = best + (after ? 1 : 0);
    }
    const gap = 4;
    const left = after ? ref.right + gap / 2 : ref.left - gap / 2;
    return { index, marker: { left: left - 1.5, top: ref.top + 2, width: 3, height: ref.height - 4 } };
  };

  const end = useCallback((commit) => {
    const s = st.current;
    if (!s) return;
    st.current = null;
    cancelAnimationFrame(s.raf);
    window.removeEventListener('pointermove', s.move);
    window.removeEventListener('pointerup', s.up);
    window.removeEventListener('pointercancel', s.cancel);
    window.removeEventListener('keydown', s.key, true);
    document.documentElement.style.removeProperty('cursor');
    document.body.style.removeProperty('user-select');
    if (s.el) { s.el.style.removeProperty('transform'); s.el.style.removeProperty('z-index'); s.el.style.removeProperty('transition'); s.el.style.removeProperty('pointer-events'); }
    setDragId(null);
    setMarker(null);
    if (s.active) {
      // the click that ends a drag must not open the item
      const swallow = (e) => { e.preventDefault(); e.stopPropagation(); };
      window.addEventListener('click', swallow, { capture: true, once: true });
      setTimeout(() => window.removeEventListener('click', swallow, { capture: true }), 0);
      if (commit && s.drop) drop.current?.(s.id, s.drop.index);
    }
  }, []);
  useEffect(() => () => end(false), [end]);
  useEffect(() => scrollsUnlessHeld(disabled ? null : listRef.current), [listRef, disabled]);

  const begin = (e, id) => {
    if (disabled || e.button !== 0 || st.current) return;
    const press = { el: e.currentTarget, clientX: e.clientX, clientY: e.clientY };
    if (e.pointerType === 'touch') rest(e, () => follow(press, id).lift()); else follow(press, id);
  };
  /** From here on it follows the pointer: as soon as that has gone a little way, or when it is lifted. */
  const follow = ({ el, ...e }, id) => {
    const s = { id, el, x0: e.clientX, y0: e.clientY, x: e.clientX, y: e.clientY, sc0: scrollPos(scrollRef?.current), active: false, drop: null, raf: 0 };
    // A transformed item counts toward its scroller's overflow, so dragging it past the edge would enlarge the
    // scroll area and auto-scroll would chase it forever. Keep it inside the area's extent as it was at the start.
    const sc = scrollRef?.current, doc = document.documentElement;
    const er = el.getBoundingClientRect();
    const [sl, stp] = scrollPos(sc);
    const origin = sc ? sc.getBoundingClientRect() : { left: 0, top: 0 };
    const ax = er.left - origin.left + sl, ay = er.top - origin.top + stp;
    const sw = sc ? sc.scrollWidth : doc.scrollWidth, sh = sc ? sc.scrollHeight : doc.scrollHeight;
    const gx = er.width * 0.02, gy = er.height * 0.02;   // room for the 3% lift
    s.bound = { x: [gx - ax, sw - ax - er.width - gx], y: [gy - ay, sh - ay - er.height - gy] };
    const covered = inset?.top?.() ?? 0;
    const place = () => {
      const [sx, sy] = scrollPos(scrollRef?.current);
      const clamp = (v, [lo, hi]) => Math.max(lo, Math.min(hi, v));
      const dx = clamp(s.x - s.x0 + sx - s.sc0[0], s.bound.x);
      const dy = mode === 'row' ? 0 : clamp(s.y - s.y0 + sy - s.sc0[1], s.bound.y);   // a row item only slides along its row
      el.style.transform = `translate(${dx}px, ${dy}px) scale(1.03)`;
      s.drop = target(s.x, s.y, id);
      setMarker(s.drop?.marker ?? null);
    };
    const tick = () => {
      s.raf = requestAnimationFrame(tick);
      const area = scrollRef?.current?.getBoundingClientRect() ?? { left: 0, top: 0, right: innerWidth, bottom: innerHeight };
      const lo = axis === 'x' ? area.left : area.top + covered;
      const hi = axis === 'x' ? area.right : area.bottom;
      const p = axis === 'x' ? s.x : s.y, edge = Math.min(EDGE, (hi - lo) / 5);
      let v = 0;
      if (p < lo + edge) v = -SPEED * Math.min(1, (lo + edge - p) / edge);
      else if (p > hi - edge) v = SPEED * Math.min(1, (p - hi + edge) / edge);
      // resting at an edge speeds up (up to 3×), so long rows and pages are quick to cross
      s.edgeT = v ? (s.edgeT ?? performance.now()) : null;
      if (v) v *= 1 + Math.min(2, (performance.now() - s.edgeT) / 700);
      if (v) {
        const sc = scrollRef?.current;
        if (sc) { if (axis === 'x') sc.scrollLeft += v; else sc.scrollTop += v; } else window.scrollBy(0, v);
        place();
      }
    };
    s.lift = () => {
      s.active = true;
      setDragId(id);
      document.documentElement.style.cursor = 'grabbing';
      document.body.style.userSelect = 'none';
      el.style.transition = 'none';
      el.style.zIndex = '30';
      el.style.pointerEvents = 'none';
      s.raf = requestAnimationFrame(tick);
      place();
    };
    s.move = (ev) => {
      s.x = ev.clientX; s.y = ev.clientY;
      if (s.active) place(); else if (Math.hypot(s.x - s.x0, s.y - s.y0) >= THRESHOLD) s.lift();
    };
    s.up = () => end(true);
    s.cancel = () => end(false);
    s.key = (ev) => { if (ev.key === 'Escape' && s.active) { ev.stopPropagation(); end(false); } };
    window.addEventListener('pointermove', s.move);
    window.addEventListener('pointerup', s.up);
    window.addEventListener('pointercancel', s.cancel);
    window.addEventListener('keydown', s.key, true);
    st.current = s;
    return s;
  };

  /** Props for one draggable item. */
  const handle = (id) => ({
    'data-reorder-id': id,
    'data-dragging': dragId === id || undefined,
    onPointerDown: (e) => begin(e, id),
    onDragStart: (e) => e.preventDefault(),
  });
  return { dragId, marker, handle };
}

/** Apply the server's IDs or a drag in progress. A concurrent deletion or addition must not lose or duplicate a card. */
export function inOrder(items, ids) {
  if (!ids?.length) return items;
  const remaining = new Map(), ordered = [];
  for (const item of items) remaining.set(item.id, item);
  for (const id of ids) {
    const item = remaining.get(id);
    if (item) { ordered.push(item); remaining.delete(id); }
  }
  for (const item of remaining.values()) ordered.push(item);
  return ordered;
}

/** Move `id` so it sits at `index` among the other ids. */
export function moveTo(ids, id, index) {
  const others = ids.filter((x) => x !== id);
  others.splice(Math.max(0, Math.min(index, others.length)), 0, id);
  return others;
}
/** The same where only some of the ids are `shown`, and index counts those: `id` gets the same neighbour among all of them. */
export function moveAmong(ids, shown, id, index) {
  const beside = shown.filter((x) => x !== id), others = ids.filter((x) => x !== id);
  others.splice(index < beside.length ? others.indexOf(beside[index]) : others.indexOf(beside.at(-1)) + 1, 0, id);
  return others;
}
