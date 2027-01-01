// Motion that is not in the style sheets: drawn by hand (on a canvas) in step with their transitions, or set off by a touch.

/** A cubic-bezier() as in CSS → (time 0–1) => progress 0–1. */
function bezier(x1, y1, x2, y2) {
  const at = (a, b, u) => ((1 - 3 * b + 3 * a) * u + 3 * b - 6 * a) * u * u + 3 * a * u;
  return (t) => {
    if (t <= 0 || t >= 1) return t <= 0 ? 0 : 1;
    let lo = 0, hi = 1, u = t;
    for (let i = 0; i < 24; i++) { const x = at(x1, x2, u); if (Math.abs(x - t) < 1e-4) break; if (x < t) lo = u; else hi = u; u = (lo + hi) / 2; }
    return at(y1, y2, u);
  };
}
/** --ease-out and --ease-in-out (see tokens.css). */
export const easeOut = bezier(0.22, 1, 0.36, 1);
export const easeInOut = bezier(0.65, 0, 0.35, 1);

export const mix = (a, b, t) => a + (b - a) * t;
export const clamp01 = (t) => Math.min(1, Math.max(0, t));
export const calm = () => matchMedia('(prefers-reduced-motion: reduce)').matches;

const SWINGS = [[0, 0], [0.15, 1], [0.38, -0.7], [0.61, 0.4], [0.82, -0.16], [1, 0]];        // [when, how far]
/**
 * Something that hangs from a nail (its transform-origin) is touched: it swings and comes to rest by itself, whether or
 * not it is still pointed at. Touched again meanwhile, it gets another push. far: degrees
 */
export function sway(el, { far, ms }) {
  if (calm() || el.getAnimations().filter((a) => a.id === 'sway').length > 1) return;
  el.animate(SWINGS.map(([offset, k]) => ({ offset, rotate: `${far * k}deg`, easing: 'ease-in-out' })), { id: 'sway', duration: ms, composite: 'add' });
}

/** Something is taken out of a list: a likeness of it fades where it was, while the others close the gap (see useGlide). into: the element that is put in, which must not cut it off */
export function fadeAway(el, into) {
  if (!el || calm()) return;
  const r = el.getBoundingClientRect(), ghost = el.cloneNode(true);
  if (r.bottom < 0 || r.top > innerHeight) return;
  for (const name of ['data-favorite', 'data-pick', 'data-reorder-id', 'data-asked']) ghost.removeAttribute(name);
  ghost.querySelector('[data-media]')?.removeAttribute('data-media');
  Object.assign(ghost.style, { position: 'fixed', left: `${r.left}px`, top: `${r.top}px`, width: `${r.width}px`, height: `${r.height}px`, margin: 0, translate: 'none', animation: 'none', pointerEvents: 'none' });
  into.append(ghost);
  ghost.animate([{ opacity: 1 }, { opacity: 0, transform: 'scale(0.9)' }], { duration: 260, easing: 'ease-out', fill: 'forwards' }).finished.finally(() => ghost.remove());
}

/** "This one": a ring around something that was looked for, which stays for a moment. offset: px between the two, less than 0 for a ring inside of it */
export const pointOut = (el, offset = 3) => el.animate([{ outline: '3px solid var(--star)' }, { outline: '3px solid var(--star)', offset: 0.6 }, { outline: '3px solid transparent' }].map((k) => ({ ...k, outlineOffset: `${offset}px` })), { duration: 2600, easing: 'ease-in' });
