import { useEffect, useMemo, useRef, useState } from 'react';
import { useFormat } from '../lib/format.js';
import { Portal } from './overlay.jsx';
import s from './PostStrip.module.css';

const published = (item) => item.publishedAt ? Date.parse(item.publishedAt) : -Infinity;

/**
 * Every post of an author on one line, oldest → newest, each in the colour of its status. Drag along it to pick a
 * stretch of time (Alt to unpick).
 * items: [{ key, title, publishedAt, status, modified (drawn as a dashed line) }] · isOn(key) · isOff(item): it is only there to show where the others are ·
 * onRange(keys, on) · label(item): its status in words
 */
export function PostStrip({ items, isOn, isOff, onRange, label }) {
  const fmt = useFormat();
  const ref = useRef(null);
  const [drag, setDrag] = useState(null);
  const [hover, setHover] = useState(null);          // { i, x, y }: the post pointed at, and where its label goes
  // One mark needs at least a pixel and a gap. On a dense timeline the
  // visible marks share that space, but picking still uses every post.
  const [capacity, setCapacity] = useState(0);
  useEffect(() => {
    const observer = new ResizeObserver(([entry]) => setCapacity(Math.floor((entry.contentRect.width + 1) / 2)));
    observer.observe(ref.current);
    return () => observer.disconnect();
  }, []);
  const visible = capacity > 0;
  const sorted = useMemo(() => visible ? [...items].sort((a, b) => published(a) - published(b)) : [], [items, visible]);
  const marks = useMemo(() => {
    const count = Math.min(capacity, sorted.length);
    return Array.from({ length: count }, (_, k) => {
      const from = Math.floor(k * sorted.length / count), to = Math.floor((k + 1) * sorted.length / count);
      let on = false;
      for (let j = from; j < to && !on; j++) on = isOn(sorted[j].key);
      return { from, to, on, item: sorted[Math.floor((from + to) / 2)] };
    });
  }, [sorted, capacity, isOn]);
  const at = (e) => {
    const r = ref.current.getBoundingClientRect();
    const i = Math.max(0, Math.min(sorted.length - 1, Math.floor(((e.clientX - r.left) / r.width) * sorted.length)));
    return { i, x: r.left + ((i + 0.5) / sorted.length) * r.width, y: r.top };
  };
  const [lo, hi] = drag ? [Math.min(drag.a, drag.b), Math.max(drag.a, drag.b)] : [-1, -2];
  const tip = hover && sorted[hover.i];
  return (
    <div ref={ref} className={s.strip} role="presentation" onClick={(e) => e.stopPropagation()}
      onPointerDown={(e) => { if (e.button !== 0 || !sorted.length) return; e.preventDefault(); e.currentTarget.setPointerCapture(e.pointerId); const { i } = at(e); setDrag({ a: i, b: i, off: e.altKey }); }}
      onPointerMove={(e) => { if (!sorted.length) return; const to = at(e); setHover(to); if (drag) setDrag((d) => ({ ...d, b: to.i })); }}
      onPointerLeave={() => setHover(null)} onPointerCancel={() => { setDrag(null); setHover(null); }}
      onPointerUp={() => { if (drag) onRange(sorted.slice(lo, hi + 1).map((i) => i.key), !drag.off); setDrag(null); }}>
      {marks.map(({ item, on, from, to }) => <span key={item.key} data-status={item.status} data-modified={!!item.modified} data-on={on} data-off={isOff?.(item)} data-range={to > lo && from <= hi} />)}
      {tip && (
        <Portal>
          <div className={s.tip} style={{ '--x': `${hover.x}px`, top: hover.y }} aria-hidden="true">
            <b>{tip.title}</b><span className="num">{fmt.dateNum(tip.publishedAt)} · {label(tip)}</span>
          </div>
        </Portal>
      )}
    </div>
  );
}
