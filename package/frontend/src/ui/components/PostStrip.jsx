import { useMemo, useRef, useState } from 'react';
import { useFormat } from '../lib/format.js';
import { Portal } from './overlay.jsx';
import s from './PostStrip.module.css';

const published = (item) => item.publishedAt ? Date.parse(item.publishedAt) : -Infinity;

/**
 * Every post of an author on one line, oldest → newest, each in the colour of its status. Drag along it to pick a
 * stretch of time (Alt to unpick).
 * items: [{ key, title, publishedAt, status, modified (drawn as a dashed line) }] · isOn(key) · onRange(keys, on) · label(item): its status in words
 */
export function PostStrip({ items, isOn, onRange, label }) {
  const fmt = useFormat();
  const ref = useRef(null);
  const [drag, setDrag] = useState(null);
  const [hover, setHover] = useState(null);          // { i, x, y }: the post pointed at, and where its label goes
  const sorted = useMemo(() => [...items].sort((a, b) => published(a) - published(b)), [items]);
  const at = (e) => {
    const r = ref.current.getBoundingClientRect();
    const i = Math.max(0, Math.min(sorted.length - 1, Math.floor(((e.clientX - r.left) / r.width) * sorted.length)));
    return { i, x: r.left + ((i + 0.5) / sorted.length) * r.width, y: r.top };
  };
  const [lo, hi] = drag ? [Math.min(drag.a, drag.b), Math.max(drag.a, drag.b)] : [-1, -2];
  const tip = hover && sorted[hover.i];
  return (
    <div ref={ref} className={s.strip} role="presentation" onClick={(e) => e.stopPropagation()}
      onPointerDown={(e) => { if (e.button !== 0) return; e.preventDefault(); e.currentTarget.setPointerCapture(e.pointerId); const { i } = at(e); setDrag({ a: i, b: i, off: e.altKey }); }}
      onPointerMove={(e) => { const to = at(e); setHover(to); if (drag) setDrag((d) => ({ ...d, b: to.i })); }}
      onPointerLeave={() => setHover(null)} onPointerCancel={() => { setDrag(null); setHover(null); }}
      onPointerUp={() => { if (drag) onRange(sorted.slice(lo, hi + 1).map((i) => i.key), !drag.off); setDrag(null); }}>
      {sorted.map((i, k) => <span key={i.key} data-status={i.status} data-modified={!!i.modified} data-on={isOn(i.key)} data-range={k >= lo && k <= hi} />)}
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
