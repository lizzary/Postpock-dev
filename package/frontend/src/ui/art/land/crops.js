// Fields seen from the air. What a strip is planted with tells the kind of file: each kind has its colour, and its own
// way of growing, so that they can be told apart by the brushwork alone.
import { TAU, dash, fillPoly, hash, lerp, pick, rng, vnoise } from '../starry/engine.js';
import { divide, heading, stripAt } from './strips.js';
import { inksOf } from './inks.js';

/**
 * How each crop grows: L length and w width of its strokes · rows: distance between its rows, for what is planted in
 * rows · stray: how far the strokes stray from the direction of the strip · earth: what shows between them
 */
const GROWTH = {
  archive: { L: [10, 19], w: [4, 5.6], stray: 0.22, earth: '#8f5f2e' },           // wheat, standing close
  video: { L: [6, 11], w: [4, 5.2], rows: 8.5, earth: '#55705c' },                // lavender, in rows with green between
  image: { L: [9, 17], w: [4.2, 5.6], stray: 0.5, earth: '#3f6e78' },             // flax in flower, moving like water
  project: { L: [8, 14], w: [4, 5.4], stray: 0.38, earth: '#2f5a46' },            // meadow
  audio: { L: [5, 9], w: [4.4, 5.8], stray: 1.15, earth: '#66804f' },             // poppies, dabbed on every which way
  document: { L: [15, 26], w: [4, 5.2], rows: 9, earth: '#5a4a34' },              // ploughed earth
  other: { L: [12, 22], w: [4.4, 6], stray: 0.25, earth: '#7d7462' },             // lying fallow
};
const GRID = 5.4;             // units between strokes

/**
 * Paint a field into P, from 0, 0 to its width and height; the ends of the strokes reach a little over its edges.
 * field: { w, h, seed, strips: [{ kind, value }] } · colours: { [kind]: hex } · dusk: see inks.js
 */
export function paintField(P, field, colours, dusk) {
  const { w, h, seed, strips } = field, plan = divide(field), along = heading(plan);
  const inks = strips.map(({ kind }) => inksOf(colours[kind], GROWTH[kind].earth, dusk));
  const lie = strips.map((_, i) => along + (hash(seed, 'lie', i) / 4294967296 - 0.5) * 0.4);
  fillPoly(P, [[1, 1], [w - 1, 1], [w - 1, h - 1], [1, h - 1]], inks[0].dark[1], 80);

  const strokes = [];
  for (let j = 0; j * GRID < h; j++) for (let i = 0; i * GRID < w; i++) {
    const R = rng(hash(seed, i, j)), x = (i + R()) * GRID, y = (j + R()) * GRID;
    if (x < w - 1 && y < h - 1) strokes.push({ order: R(), x, y, R });
  }
  strokes.sort((a, b) => a.order - b.order);
  for (const { x, y, R } of strokes) {
    const at = stripAt(plan, x, y), ink = inks[at], { L, w: width, rows, stray } = GROWTH[strips[at].kind];
    let angle = lie[at], tone;
    if (rows) {
      const row = Math.sin(((y * Math.cos(angle) - x * Math.sin(angle)) / rows) * TAU);
      tone = R() < 0.25 ? 'base' : row > 0.15 ? 'light' : row < -0.55 ? 'dark' : 'base';
    } else {
      const patch = vnoise(x / 26 + (seed % 97), y / 26, 5) + (R() - 0.5) * 0.5;
      tone = patch > 0.66 ? 'light' : patch < 0.27 ? 'dark' : 'base';
      angle += (vnoise(x / 34, y / 34 + (seed % 53), 7) - 0.5) * 2 * stray;
    }
    const half = Math.min(lerp(L[0], L[1], R()), 0.9 * Math.max(w, h)) / 2, dx = Math.cos(angle) * half, dy = Math.sin(angle) * half;
    dash(P, [[x - dx, y - dy], [x + R() - 0.5, y + R() - 0.5], [x + dx, y + dy]], lerp(width[0], width[1], R()),
      pick(ink[tone], R), pick(tone === 'light' ? ink.base : ink.light, R), R, { h: 135 + R() * 45, nb: 3, mix: 0.5 });
  }
}
