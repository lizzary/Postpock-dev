// A picture leaves its place on the page to be shown large, and goes back there.
import { calm } from '../../lib/motion.js';

const EASE = 'cubic-bezier(.22,1,.36,1)';
const FLIGHT = 460;
export const RETURN = 340;

const inView = (el) => { const r = el.getBoundingClientRect(); return r.width > 8 && r.bottom > 90 && r.top < innerHeight - 20 && !el.closest('[inert]'); };
/** Where a file is on the page behind, if it can be seen there: where it was pressed, or else the last of its places, which is the one on the wall. */
export const placeOnPage = (id, pressed) => (pressed?.dataset.media === id && pressed.isConnected && inView(pressed) ? pressed : [...document.querySelectorAll(`main [data-media="${CSS.escape(id)}"]`)].findLast(inView) ?? null);

/** The frame as it looks lying on that place, which may show only its middle. */
function lyingOn(frame, place) {
  const a = place.getBoundingClientRect(), b = frame.getBoundingClientRect(), own = { w: frame.offsetWidth, h: frame.offsetHeight };
  const now = b.width / own.w, k = Math.max(a.width / own.w, a.height / own.h);
  const dx = a.left + a.width / 2 - (b.left + b.width / 2), dy = a.top + a.height / 2 - (b.top + b.height / 2);
  const cut = (shown, size) => `${Math.max(0, (size * k - shown) / 2 / k).toFixed(1)}px`;
  return { dx, dy, k, now, clip: `inset(${cut(a.height, own.h)} ${cut(a.width, own.w)} round ${(3 / k).toFixed(1)}px)` };
}
const lift = (place) => { place.style.opacity = '0'; return () => { place.style.opacity = ''; }; };
/** Its place on the page is empty while it is held. → puts it back there */
export const raise = (id, pressed) => { const place = placeOnPage(id, pressed); return place && lift(place); };

/** The frame comes from its place on the page. */
export function flyIn(frame, id, pressed) {
  const place = placeOnPage(id, pressed);
  if (!place || calm() || !frame.offsetWidth) return;
  const { dx, dy, k, clip } = lyingOn(frame, place), drop = lift(place);
  frame.animate([{ transform: `translate(${dx}px, ${dy}px) scale(${k})`, clipPath: clip }, { transform: 'none', clipPath: 'inset(0px 0px round 2px)' }], { duration: FLIGHT, easing: EASE }).finished.then(drop, drop);
}
/** …and goes back, or fades where it is when its place cannot be seen. */
export function flyOut(frame, id, pressed) {
  if (calm() || !frame?.offsetWidth) return;
  const place = placeOnPage(id, pressed), from = getComputedStyle(frame).transform;
  if (!place) { frame.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 220, easing: 'ease-out', fill: 'forwards' }); return; }
  const { dx, dy, k, clip } = lyingOn(frame, place), at = new DOMMatrix(from === 'none' ? undefined : from), drop = lift(place);
  frame.animate([{ transform: from, clipPath: 'inset(0px 0px round 2px)' }, { transform: `translate(${at.e + dx}px, ${at.f + dy}px) scale(${k})`, clipPath: clip }], { duration: RETURN, easing: EASE, fill: 'forwards' }).finished.then(drop, drop);
}
