// Picking rows in a long list. A click toggles a row; with Shift it picks everything since the last one; pressing and
// dragging does to the next rows what it did to the first. A finger scrolls the list instead, and picks with a tap. Resting
// on a row for a moment it takes hold of it: then it does to everything from there to where it is dragged what it did to that one.
import { useCallback, useEffect, useRef } from 'react';
import { rest, runAlong } from './hold.js';

/**
 * list: { order: the keys as they are listed, isOn(key), set(keys, on) }
 * → (key) => the handlers of its row, and data-pick, by which a finger finds it. The function stays the same between renders.
 * The list needs scrollsUnlessHeld as a ref.
 */
export function useRowPicking(list) {
  const now = useRef(list);
  now.current = list;
  const last = useRef(null);
  const paint = useRef(null);          // { on } while the pointer is held down
  const finger = useRef(false);
  useEffect(() => {
    const up = () => { paint.current = null; };
    window.addEventListener('pointerup', up);
    return () => window.removeEventListener('pointerup', up);
  }, []);

  return useCallback((key) => {
    const pick = (shift) => {
      const { order, isOn, set } = now.current;
      const a = shift ? order.indexOf(last.current) : -1, b = order.indexOf(key);
      last.current = key;
      if (a >= 0) { set(order.slice(Math.min(a, b), Math.max(a, b) + 1), true); return null; }
      const on = !isOn(key);
      set([key], on);
      return { on };
    };
    const pickAlong = (row) => {
      const { order, isOn, set } = now.current, before = new Set(order.filter(isOn)), start = order.indexOf(key), { on } = pick(false);
      let [lo, hi] = [start, start];
      runAlong(row, (el) => {
        const at = order.indexOf(el?.closest('[data-pick]')?.dataset.pick);
        if (at < 0) return;
        const [a, b] = [Math.min(start, at), Math.max(start, at)];
        if (a === lo && b === hi) return;
        // what it has come back from is as it was
        const left = [...order.slice(lo, Math.min(a, hi + 1)), ...order.slice(Math.max(b + 1, lo), hi + 1)];
        for (const was of [true, false]) { const back = left.filter((k) => before.has(k) === was); if (back.length) set(back, was); }
        set(order.slice(a, b + 1), on);
        [lo, hi] = [a, b];
      });
    };
    return {
      'data-pick': key,
      onPointerDown: (e) => {
        finger.current = e.pointerType === 'touch';
        if (e.button !== 0) return;
        if (finger.current) { const row = e.currentTarget; rest(e, () => pickAlong(row)); return; }
        e.preventDefault();
        paint.current = pick(e.shiftKey);
      },
      onPointerEnter: () => { if (paint.current) now.current.set([key], paint.current.on); },
      onClick: () => { if (finger.current) pick(false); },
      onKeyDown: (e) => { if (e.target === e.currentTarget && (e.key === ' ' || e.key === 'Enter')) { e.preventDefault(); pick(e.shiftKey); } },
    };
  }, []);
}
