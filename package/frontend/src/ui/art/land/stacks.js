// What the fields have yielded, put up in stacks: one for each part of the database, as large as the room it takes.
import { clamp, dash, fillPoly, hash, lerp, pick, rng } from '../starry/engine.js';
import { inksOf } from './inks.js';

export const STACK_RATIO = 0.78;           // height of a stack for its width
/** Half the width of a stack at a height, 0 at its top and 1 on the ground, as a share of its width. */
const halfAt = (v) => 0.5 * (v < 0.72 ? 0.13 + 0.87 * Math.sin(((v / 0.72) * Math.PI) / 2) ** 0.92 : lerp(1, 0.9, (v - 0.72) / 0.28));

/** The outline of a stack of width w that stands on y = 0, centred on x = 0: [[x, y], …]. */
export function stackOutline(w) {
  const right = Array.from({ length: 15 }, (_, i) => [halfAt(i / 14) * w, -w * STACK_RATIO * (1 - i / 14)]);
  return [...right, ...right.map(([x, y]) => [-x, y]).reverse()];
}

/** Paint a stack of width w that stands on y = 0, centred on x = 0, with its shadow. colour: hex of the straw. */
export function paintStack(P, { w, seed, colour, shade, dusk }) {
  const h = w * STACK_RATIO, ink = inksOf(colour, shade, dusk), dim = inksOf(shade, shade, dusk), grid = clamp(w / 26, 1.7, 5), size = clamp(w / 30, 1.5, 4.6);
  // the shadow lies to the right, on the stubble
  for (let i = 0; i < (w * w) / (grid * grid * 9); i++) {
    const R = rng(hash(seed, 'shadow', i)), u = R(), x = lerp(-0.42, 0.86, u) * w, y = (R() - 0.35) * 0.13 * w * (1 - 0.5 * u);
    dash(P, [[x - grid * 2.2, y], [x, y + 0.4], [x + grid * 2.2, y]], size * 0.9, pick(R() < 0.6 ? dim.base : dim.light, R), pick(dim.light, R), R, { h: 110, nb: 3, mix: 0.5 });
  }
  fillPoly(P, stackOutline(w), ink.dark[0], 100);
  const straws = [];
  for (let j = 0; j * grid < h; j++) for (let i = 0; i * grid < w; i++) {
    const R = rng(hash(seed, i, j)), x = (i + R()) * grid - w / 2, y = -h + (j + R()) * grid, v = clamp((y + h) / h), half = halfAt(v) * w;
    if (Math.abs(x) < half) straws.push({ order: v * 0.7 + R() * 0.5, x, y, v, side: x / half, R });
  }
  straws.sort((a, b) => a.order - b.order);
  for (const { x, y, v, side, R } of straws) {
    // thatch on top, falling away from the peak; below it the sheaves stand upright
    const fall = side * (v < 0.72 ? 1.05 : 0.18) + (R() - 0.5) * 0.3, half = clamp(w / 9, 2.4, 9) * lerp(0.7, 1.2, R()) * 0.5;
    const dx = Math.sin(fall) * half, dy = Math.cos(fall) * half * (v < 0.72 ? 0.85 : 1);
    const light = -side * 0.8 + (0.5 - v) * 0.5 + (R() - 0.5) * 0.7 - (v > 0.7 && v < 0.77 ? 0.7 : 0);
    const tone = light > 0.32 ? ink.light : light < -0.42 ? (R() < 0.55 ? dim.base : ink.dark) : ink.base;
    dash(P, [[x - dx, y - dy], [x, y], [x + dx, y + dy]], size * lerp(0.85, 1.2, R()), pick(tone, R), pick(light > 0 ? ink.light : ink.base, R), R, { h: 140 + R() * 45, nb: 3, mix: 0.5 });
  }
}
