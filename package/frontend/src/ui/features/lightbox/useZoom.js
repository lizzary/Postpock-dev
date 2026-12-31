import { useCallback, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { flushSync } from 'react-dom';

const LEAST_MOST = 4;            // however large the picture is shown already, it can become this many times larger
const BLOWN_UP = 3;              // px of the screen for one of a small picture, at the most, until it is zoomed
const HOME = { z: 1, x: 0, y: 0 };
const clamp = (v, lo, hi) => Math.min(hi, Math.max(lo, v));
/** All of something in a room, as large as that allows: { fit (px of the screen for one of its own), w, h } */
export function fitIn({ width, height }, room, margin) {
  const w = room ? Math.max(40, room.w - 2 * margin) : 0, h = room ? Math.max(40, room.h - 2 * margin) : 0, fit = Math.min(w / width, h / height, BLOWN_UP);
  return { fit, w: width * fit, h: height * fit };
}

/**
 * How large something is shown on a stage, and which part of it. It starts as large as the stage allows (z = 1).
 * lay(room): how large that is, see fitIn · loose: it can be moved until any part of it is in the middle
 * → { stage: ref, room: { w, h, whole (its width while nothing is open beside it) }, frame: what lay says (its size at z = 1), rect: { left, top, w, h } (where it is on the stage),
 *     z, x, y, most, share (px of the screen for one of its own), moved, zoomAt(factor, clientX, clientY), zoomTo(z), pan(dx, dy), reset, held (true while it follows the pointer) }
 */
export function useZoom({ lay, loose }) {
  const stage = useRef(null);
  const [room, setRoom] = useState(null);
  const [view, setView] = useState(HOME);
  const [held, setHeld] = useState(false);
  useLayoutEffect(() => {
    const measure = () => {
      const { clientWidth: w, clientHeight: h, offsetLeft, parentElement } = stage.current, whole = parentElement.clientWidth - offsetLeft;
      setRoom((cur) => (cur?.w === w && cur.h === h && cur.whole === whole ? cur : { w, h, whole }));
    };
    measure();
    // drawn anew before it is painted: while the details come in, what is on the stage would be a frame behind it
    const ro = new ResizeObserver(() => flushSync(measure));
    ro.observe(stage.current);
    return () => ro.disconnect();
  }, []);

  const { fit, ...frame } = lay(room), most = clamp(2 / fit, LEAST_MOST, 16);
  const now = useRef(null);
  now.current = { room, frame, most, loose };
  /** Not further than its edges, or (loose) than its edges in the middle. */
  const keep = useCallback((v) => {
    const { room: r, frame: f, most: m, loose: free } = now.current, z = clamp(v.z, 1, m);
    const over = (shown, on) => (free && z > 1 ? shown / 2 : Math.max(0, (shown - on) / 2));
    return { z, x: clamp(v.x, -over(f.w * z, r.w), over(f.w * z, r.w)), y: clamp(v.y, -over(f.h * z, r.h), over(f.h * z, r.h)) };
  }, []);
  const ways = useMemo(() => {
    const zoomAt = (factor, clientX, clientY) => setView((v) => {
      const r = stage.current.getBoundingClientRect(), z = clamp(v.z * factor, 1, now.current.most), k = z / v.z;
      const px = (clientX ?? r.left + r.width / 2) - (r.left + r.width / 2), py = (clientY ?? r.top + r.height / 2) - (r.top + r.height / 2);
      return keep({ z, x: px - (px - v.x) * k, y: py - (py - v.y) * k });
    });
    return {
      zoomAt, setHeld,
      zoomTo: (z) => setView((v) => { const k = clamp(z, 1, now.current.most) / v.z; return keep({ z: v.z * k, x: v.x * k, y: v.y * k }); }),
      pan: (dx, dy) => setView((v) => keep({ ...v, x: v.x + dx, y: v.y + dy })),
      reset: () => setView(HOME),
    };
  }, [keep]);
  // another picture, another window: what is shown stays within what there is
  useLayoutEffect(() => { if (room) setView((v) => { const next = keep(v); return next.x === v.x && next.y === v.y && next.z === v.z ? v : next; }); }, [room, frame.w, frame.h, loose, keep]);

  const { z, x, y } = view;
  const rect = room && { w: frame.w * z, h: frame.h * z, left: room.w / 2 + x - (frame.w * z) / 2, top: room.h / 2 + y - (frame.h * z) / 2 };
  return { stage, room, frame, rect, z, x, y, most, share: fit * z, moved: z > 1.001, held, ...ways };
}
