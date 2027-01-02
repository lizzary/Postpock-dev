// Single dabs of the brush, for a page that lays them itself: what flows there has to answer at once, and a whole picture
// would take too long to paint anew. Each of them has its relief already.
import { Painter, dash, hash, lerp, litCanvas, pick, rng } from '../starry/engine.js';
import { lightsOf } from './inks.js';

/** The sheet: a row for each colour, and in it the kinds of every tone side by side, each in a place of w × h units. */
export const DAB = { w: 46, h: 12, kinds: 8, tones: ['dark', 'base', 'light'] };
/** What everything turns into in the end. It is on the last row. */
const CREAM = { dark: [[201, 180, 120], [170, 160, 130]], base: [[246, 236, 200], [243, 222, 138], [232, 224, 200]], light: [[255, 250, 230], [252, 244, 206]] };

/** colours: hex → a canvas */
export function paintDabs(S, colours) {
  const { w, h, kinds, tones } = DAB, rows = [...colours.map(lightsOf), CREAM];
  const sheet = new OffscreenCanvas(w * kinds * tones.length * S, h * rows.length * S), c = sheet.getContext('2d');
  rows.forEach((ink, row) => tones.forEach((tone, t) => {
    for (let kind = 0; kind < kinds; kind++) {
      const R = rng(hash('dab', row, tone, kind)), P = new Painter(S, 0, 0, w, h), bend = (R() - 0.5) * 2.2;
      P.clear();
      dash(P, [0, 1, 2, 3, 4].map((i) => [lerp(5, w - 5, i / 4), h / 2 + bend * Math.sin((Math.PI * i) / 4)]), 7.6, pick(ink[tone], R), pick(ink[tones[Math.min(tones.length - 1, t + 1)]], R), R, { h: 165, mix: 0.55, nb: 5 });
      c.drawImage(litCanvas(P, { relief: 0.026 }), (t * kinds + kind) * w * S, row * h * S);
    }
  }));
  return sheet;
}
