// Picking rows in a long list. A click toggles a row; with Shift it picks everything since the last one; pressing and
// dragging does to the next rows what it did to the first. A finger scrolls the list instead, and picks with a tap.
import { useCallback, useEffect, useRef } from 'react';

/**
 * list: { order: the keys as they are listed, isOn(key), set(keys, on) }
 * → (key) => the handlers of its row. The function stays the same between renders.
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
    return {
      onPointerDown: (e) => {
        finger.current = e.pointerType === 'touch';
        if (e.button !== 0 || finger.current) return;
        e.preventDefault();
        paint.current = pick(e.shiftKey);
      },
      onPointerEnter: () => { if (paint.current) now.current.set([key], paint.current.on); },
      onClick: () => { if (finger.current) pick(false); },
      onKeyDown: (e) => { if (e.target === e.currentTarget && (e.key === ' ' || e.key === 'Enter')) { e.preventDefault(); pick(e.shiftKey); } },
    };
  }, []);
}
