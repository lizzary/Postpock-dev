// Motion that is drawn by hand (on a canvas), in step with the transitions in the style sheets.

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
