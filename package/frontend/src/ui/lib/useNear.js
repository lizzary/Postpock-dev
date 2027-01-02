import { useCallback, useLayoutEffect, useRef, useState } from 'react';

const AROUND = 900, STEP = 300;  // px beyond the window in which there is something already, and that are scrolled before it is looked again
const SAFE = 17.8e6, HIGH = 33.5e6;        // px that an element can be high in every browser, and in Chrome
let highest = 0;

/** So high, or as high as the browser can: Firefox gives what would be higher no height at all. */
export function heightFor(px) {
  if (px > SAFE && !highest) {
    const probe = document.body.appendChild(document.createElement('div'));
    probe.style.cssText = `position: absolute; height: ${HIGH}px`;
    highest = probe.offsetHeight ? HIGH : SAFE;
    probe.remove();
  }
  return Math.min(px, highest || SAFE);
}

/**
 * Of something that is too long to be on the page as a whole: which part of it is near the window. It is looked at again with every
 * render as well, because what is over it may have another height. box: a ref to it
 * → [[from, to], look]: px from its top · look(): right now → is another part of it near than before?
 */
export function useNear(box) {
  const [near, setNear] = useState([-AROUND, 2 * AROUND + 1200]);
  const latest = useRef(near);
  const look = useCallback(() => {
    const from = Math.floor(-box.current.getBoundingClientRect().top / STEP) * STEP - AROUND, to = from + innerHeight + 2 * AROUND + STEP;
    if (latest.current[0] === from && latest.current[1] === to) return false;
    latest.current = [from, to];
    setNear(latest.current);
    return true;
  }, [box]);
  useLayoutEffect(() => { look(); });
  useLayoutEffect(() => {
    for (const type of ['scroll', 'resize']) window.addEventListener(type, look, { passive: true });
    return () => { for (const type of ['scroll', 'resize']) window.removeEventListener(type, look); };
  }, [look]);
  return [near, look];
}
