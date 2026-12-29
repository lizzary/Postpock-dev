import { useEffect, useRef } from 'react';
import { calm } from '../lib/motion.js';

const R = 8.3, K = 0.5523;       // its radius on the grid of the icons · how far the handles of a quarter of a circle reach

/** The part that is lit, between two lines from pole to pole: 1 is the right edge, -1 the left one. Two of these only differ in numbers, so one can turn into the other. */
function litPart(from, to) {
  const at = (x, y) => `${(12 + x * R).toFixed(2)} ${(12 + y * R).toFixed(2)}`;
  return `path("M${at(0, -1)}C${at(K * to, -1)} ${at(to, -K)} ${at(to, 0)}C${at(to, K)} ${at(K * to, 1)} ${at(0, 1)}C${at(K * from, 1)} ${at(from, K)} ${at(from, 0)}C${at(from, -K)} ${at(K * from, -1)} ${at(0, -1)}Z")`;
}

/** The moon as it waxes: how much there is of something, from nothing (0) to all of it (1). turning: light passes over it, again and again */
export function Moon({ lit, turning, size = 15, className }) {
  const part = useRef(null);
  useEffect(() => {
    if (!turning || calm()) return undefined;
    const run = part.current.animate([[1, 1], [-1, 1], [-1, -1]].map(([from, to]) => ({ d: litPart(from, to) })), { duration: 2200, iterations: Infinity, easing: 'ease-in-out' });
    return () => run.cancel();
  }, [turning]);
  const d = litPart(1 - 2 * lit, 1);
  return (
    <svg viewBox="0 0 24 24" width={size} height={size} className={className} aria-hidden="true">
      <circle cx="12" cy="12" r={R} fill="none" stroke="currentColor" strokeWidth="1.6" opacity=".6" />
      {/* the attribute is for browsers that do not know it as a style: there it changes at once */}
      <path ref={part} d={d.slice(6, -2)} fill="currentColor" style={{ d, transition: 'd 700ms var(--ease-out)' }} />
    </svg>
  );
}
