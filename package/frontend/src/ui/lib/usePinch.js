import { useCallback, useRef } from 'react';

const NOTCH = 1.24;              // times two fingers have to be further apart, or closer together, for one step
const FOLLOW = 620;              // ms: as long as what is changed takes to come to rest

/**
 * Two fingers on something that shows more or less at once: onStep(1) whenever they have moved apart by a notch, onStep(-1)
 * closer together. What is between them stays between them, wherever the change puts it. anchors: a selector for things
 * that can be held on to → ref for the element, which needs touch-action: pan-y
 */
export function usePinch(onStep, anchors) {
  const step = useRef(onStep);
  step.current = onStep;
  return useCallback((el) => {
    if (!el) return undefined;
    let from = 0, frame = 0;
    const far = ([a, b]) => Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY);
    const keep = (x, y) => {
      const held = document.elementFromPoint(x, y)?.closest(anchors), at = held?.getBoundingClientRect(), end = performance.now() + FOLLOW;
      if (!held) return;
      const middle = at.top + at.height / 2;
      const hold = () => {
        const now = held.getBoundingClientRect(), off = now.top + now.height / 2 - middle;
        if (Math.abs(off) >= 1) window.scrollBy(0, off);
        if (held.isConnected && performance.now() < end) frame = requestAnimationFrame(hold);
      };
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(hold);
    };
    const down = ({ touches }) => { from = touches.length === 2 ? far(touches) : 0; };
    const move = (e) => {
      const { touches } = e;
      if (!from || touches.length !== 2) return;
      if (e.cancelable) e.preventDefault();
      const now = far(touches), k = now / from;
      if (k < NOTCH && k > 1 / NOTCH) return;
      from = now;
      keep((touches[0].clientX + touches[1].clientX) / 2, (touches[0].clientY + touches[1].clientY) / 2);
      step.current(k > 1 ? 1 : -1);
    };
    el.addEventListener('touchstart', down, { passive: true });
    el.addEventListener('touchmove', move, { passive: false });
    el.addEventListener('touchend', down, { passive: true });
    return () => { cancelAnimationFrame(frame); el.removeEventListener('touchstart', down); el.removeEventListener('touchmove', move); el.removeEventListener('touchend', down); };
  }, [anchors]);
}
