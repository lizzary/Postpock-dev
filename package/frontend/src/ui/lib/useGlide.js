import { useCallback, useLayoutEffect, useRef } from 'react';
import { calm } from './motion.js';

/**
 * When something is taken out of a list or put back, the rest glides to its new place instead of jumping there.
 * box: the element with the list, which may scroll, selector: what is in it · listed: says something else whenever the list changes
 * → hold(): call it before the change that this is wanted for
 */
export function useGlide(box, selector, listed) {
  const held = useRef(null);
  const places = useCallback(() => {
    const { scrollLeft = 0, scrollTop = 0 } = box.current ?? {};
    return new Map([...(box.current?.querySelectorAll(selector) ?? [])].map((el) => [el, [el.offsetLeft - scrollLeft, el.offsetTop - scrollTop]]));
  }, [box, selector]);
  useLayoutEffect(() => {
    const from = held.current;
    held.current = null;
    if (!from || calm()) return;
    for (const [el, [x, y]] of places()) {
      const was = from.get(el);
      if (was && (was[0] !== x || was[1] !== y)) el.animate([{ translate: `${was[0] - x}px ${was[1] - y}px` }, { translate: '0 0' }], { duration: 520, easing: 'cubic-bezier(0.22, 1, 0.36, 1)' });
    }
  }, [listed, places]);
  return useCallback(() => { held.current = places(); }, [places]);
}
