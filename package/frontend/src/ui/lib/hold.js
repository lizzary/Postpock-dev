// A finger that comes to rest on something takes hold of it. Everything else a finger does stays what it was: a tap is a
// tap, and a finger that moves on scrolls.
const REST = 380, SLOP = 9;      // ms without a movement, and px that are none yet
const EDGE = 96, FAST = 13;      // px from the edges of a list where it goes on by itself, and px per frame at the very edge

let holding = false;
const ENDS = ['pointerup', 'pointercancel'];

/**
 * To be called when a finger comes down (a pointerdown event): take() once it has rested there; not when it moves on, is
 * lifted or joined by a second one before. While it is held nothing scrolls under it (see scrollsUnlessHeld), and letting
 * go is not a tap.
 */
export function rest({ pointerId, clientX, clientY }, take) {
  const stop = () => {
    clearTimeout(timer);
    window.removeEventListener('pointermove', moved, true);
    for (const type of [...ENDS, 'pointerdown']) window.removeEventListener(type, stop, true);
  };
  const moved = (e) => { if (e.pointerId === pointerId && Math.hypot(e.clientX - clientX, e.clientY - clientY) > SLOP) stop(); };
  const timer = setTimeout(() => {
    stop();
    holding = true;
    const free = (e) => {
      if (e.pointerId !== pointerId) return;
      holding = false;
      for (const type of ENDS) window.removeEventListener(type, free);
      const swallow = (click) => { click.preventDefault(); click.stopPropagation(); };
      window.addEventListener('click', swallow, { capture: true, once: true });
      setTimeout(() => window.removeEventListener('click', swallow, { capture: true }), 60);
    };
    for (const type of ENDS) window.addEventListener(type, free);
    if (navigator.userActivation?.hasBeenActive) navigator.vibrate?.(12);
    take();
  }, REST);
  window.addEventListener('pointermove', moved, true);
  for (const type of [...ENDS, 'pointerdown']) window.addEventListener(type, stop, true);
}

/**
 * For whatever has things in it that can be held (as its ref): the page can only be kept from scrolling by a listener that
 * was there before the finger came down, and a long press must not open the menu of the browser.
 */
export function scrollsUnlessHeld(el) {
  if (!el) return undefined;
  const still = (e) => { if (holding && e.cancelable) e.preventDefault(); };
  const menu = (e) => { if (holding || e.pointerType === 'touch') e.preventDefault(); };
  el.addEventListener('touchmove', still, { passive: false });
  el.addEventListener('contextmenu', menu);
  return () => { el.removeEventListener('touchmove', still); el.removeEventListener('contextmenu', menu); };
}

const scrollerOf = (el) => { for (let up = el.parentElement; up && up !== document.body; up = up.parentElement) if (up.scrollHeight > up.clientHeight + 4 && /auto|scroll/.test(getComputedStyle(up).overflowY)) return up; return null; };
/** Follow a finger that holds something until it is lifted: over(element under it), again and again. Near the upper and lower edge the list goes on. */
export function runAlong(from, over) {
  const box = scrollerOf(from);
  let x = 0, y = 0, frame = 0;
  const look = () => over(document.elementFromPoint(x, y));
  const step = () => {
    const { top, bottom } = box?.getBoundingClientRect() ?? { top: 0, bottom: innerHeight }, end = Math.min(bottom, innerHeight - 90);
    const v = y < top + EDGE ? -Math.min(1, (top + EDGE - y) / EDGE) : y > end - EDGE ? Math.min(1, (y - end + EDGE) / EDGE) : 0;
    if (v) { (box ?? window).scrollBy(0, v * FAST); look(); frame = requestAnimationFrame(step); } else frame = 0;
  };
  const move = (e) => { x = e.clientX; y = e.clientY; look(); if (!frame) frame = requestAnimationFrame(step); };
  const end = () => { cancelAnimationFrame(frame); window.removeEventListener('pointermove', move); for (const type of ENDS) window.removeEventListener(type, end); };
  window.addEventListener('pointermove', move);
  for (const type of ENDS) window.addEventListener(type, end);
}
