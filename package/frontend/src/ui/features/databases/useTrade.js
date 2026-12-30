import { useCallback, useLayoutEffect, useRef } from 'react';
import { DRUM } from '../../art/land/drums.js';
import { calm } from '../../lib/motion.js';

const MS = 900, WAIT = 160;      // ms: how long they are on their way, and how long they stay until the window over them is gone
/** Where the painting of a drum lies in the box, with its shadow. */
function placeOf(drum, box) {
  const { left, top, width: w } = drum.getBoundingClientRect(), at = box.getBoundingClientRect();
  return { x: left - at.left - w * DRUM.side, y: top - at.top - w * DRUM.top, w: w * (1 + 2 * DRUM.side) };
}

/**
 * Another database becomes the primary one: the two cylinders trade places, one passing over the other.
 * box: the positioned element they are both in · primary: the ID of the primary one
 * → remember(ids): call it before the change, while they still stand where they were
 */
export function useTrade(box, primary) {
  const held = useRef([]);
  const drumOf = useCallback((id) => box.current?.querySelector(`[data-drum="${CSS.escape(id)}"]`), [box]);
  useLayoutEffect(() => {
    held.current.forEach(({ id, from, likeness }, i) => {
      const drum = drumOf(id);
      if (!drum) return;
      const to = placeOf(drum, box.current), timing = { duration: MS, delay: WAIT, fill: 'both', easing: 'cubic-bezier(0.5, 0, 0.18, 1)' };
      Object.assign(likeness.style, { position: 'absolute', zIndex: 3, left: `${from.x}px`, top: `${from.y}px`, width: `${from.w}px`, transformOrigin: '0 0', pointerEvents: 'none' });
      box.current.append(likeness);
      drum.animate([{ opacity: 0 }, { opacity: 0 }], { duration: WAIT + MS });
      likeness.animate([{ transform: 'none' }, { transform: `translateY(${i ? 26 : -58}px)` }, { transform: 'none' }].map((k) => ({ ...k, easing: 'ease-in-out' })), { duration: MS, delay: WAIT });
      likeness.animate([{ translate: '0 0', scale: 1 }, { translate: `${to.x - from.x}px ${to.y - from.y}px`, scale: to.w / from.w }], timing).finished.finally(() => likeness.remove());
    });
    held.current = [];
  }, [box, drumOf, primary]);
  return useCallback((ids) => {
    held.current = calm() ? [] : ids.flatMap((id) => {
      const drum = drumOf(id), painted = drum?.querySelector('canvas');
      if (!painted?.width) return [];
      const likeness = Object.assign(document.createElement('canvas'), { width: painted.width, height: painted.height });
      likeness.getContext('2d').drawImage(painted, 0, 0);
      return [{ id, likeness, from: placeOf(drum, box.current) }];
    });
  }, [box, drumOf]);
}
