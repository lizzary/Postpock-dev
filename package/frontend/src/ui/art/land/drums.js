// A database as the cylinder it is drawn as everywhere, painted: seen from a little above, so that its lid and the two
// bands of its side are three parts of the same height. And the night the primary one stands in, with the moon over it.
import { TAU, arcPts, clamp, dash, fillPoly, hash, lerp, pal, pick, rng, vnoise } from '../starry/engine.js';
import { SKY } from '../starry/paint.js';
import { paintMoon } from './coat.js';
import { inksOf } from './inks.js';
import { paintLand } from './night.js';

/** Half the depth of the lid, for a width of 1. Each of the three parts is twice as high. */
const DEPTH = 0.185;
/** Height of a drum for its width, and the room around it that its shadow and the ends of the strokes take. */
export const DRUM = { ratio: 6 * DEPTH, side: 0.34, top: 0.05, foot: 0.1 };
/** A point on the side of a drum of width w that stands on y = 0: at an angle from its front, `up` parts above the ground. */
const at = (w, angle, up) => [(Math.sin(angle) * w) / 2, w * DEPTH * (Math.cos(angle) - 1 - 2 * up)];

/** The outline of a drum of width w that stands on y = 0, centred on x = 0: [[x, y], …]. parts: from the ground up, 2 is its side without the lid */
export function drumOutline(w, parts = 3) {
  const half = Array.from({ length: 25 }, (_, i) => (i / 24 - 0.5) * Math.PI), front = half.map((a) => at(w, a, 0));
  const back = half.map((a) => { const [x] = at(w, a, 2); return [x, -w * DEPTH * (5 + (parts === 3 ? Math.cos(a) : -Math.cos(a)))]; });
  return [...front, ...back.reverse()];
}

/** Paint a drum of width w that stands on y = 0, centred on x = 0, with its shadow. colour: hex · shade: of what lies in the shadow, dusk: see inksOf */
export function paintDrum(P, { w, seed, colour, shade, dusk }) {
  const ink = inksOf(colour, shade, dusk), dim = inksOf(shade, shade, dusk), rx = w / 2, ry = w * DEPTH;
  const size = clamp(w / 24, 1.7, 7.4), grid = size * 1.12, reach = clamp(w / 13, 3, 13);
  // the shadow lies to the right, on whatever it stands on
  for (let i = 0; i < 46 + w / 3; i++) {
    const R = rng(hash(seed, 'shadow', i)), a = R() * TAU, r = Math.sqrt(R()), x = w * 0.17 + Math.cos(a) * r * w * 0.58, y = -ry * 0.78 + Math.sin(a) * r * ry * 1.16;
    dash(P, [[x - reach, y + 0.4], [x, y], [x + reach, y - 0.3]], size, pick(R() < 0.6 ? dim.base : dim.dark, R), pick(dim.base, R), R, { h: 105, nb: 3, mix: 0.5 });
  }

  // ---------------------------------------------------------------- the side: the strokes go around it, the light comes from the left
  fillPoly(P, drumOutline(w, 2), ink.dark[0], 100);
  const strokes = [];
  for (let j = 0; j * grid < 4 * ry; j++) for (let i = 0; i * grid < w; i++) {
    const R = rng(hash(seed, i, j)), x = clamp(((i + R()) * grid) / w) * 2 - 1, up = 2 - ((j + R()) * grid) / (2 * ry);
    if (up > 0.03) strokes.push({ order: R(), angle: Math.asin(clamp(x, -0.985, 0.985)), up, R });
  }
  strokes.sort((a, b) => a.order - b.order);
  for (const { angle, up, R } of strokes) {
    const half = Math.min(0.55, (reach * lerp(0.7, 1.25, R())) / (rx * Math.max(0.3, Math.cos(angle))));
    const from = Math.max(-Math.PI / 2, angle - half), to = Math.min(Math.PI / 2, angle + half), low = 1 - (up % 1);
    const light = 1.25 * Math.cos(angle + 0.62) - 0.42 - low * 0.34 + (R() - 0.5) * 0.72 + (vnoise(angle * 3 + 9, up * 5, seed % 97) - 0.5) * 0.7;
    const tone = light > 0.74 ? ink.light : light < -0.14 ? ink.dark : ink.base;
    dash(P, [0, 1, 2, 3, 4].map((k) => at(w, lerp(from, to, k / 4), up)), size * lerp(0.85, 1.25, R()), pick(tone, R), pick(light > 0.3 ? ink.light : ink.base, R), R, { h: 135 + R() * 45, mix: 0.45 });
  }
  /** A line around the front, drawn in several goes. lift: px over the seam */
  const ring = (key, up, lift, thick, inks, over, h) => {
    const n = Math.max(3, Math.round(w / (reach * 2.4)));
    for (let k = 0; k < n; k++) {
      const R = rng(hash(seed, key, k)), a = -Math.PI / 2 + (Math.PI * k) / n, b = a + (Math.PI / n) * 1.18;
      dash(P, [0, 1, 2, 3, 4].map((m) => { const [x, y] = at(w * 0.995, clamp(lerp(a, b, m / 4), -Math.PI / 2, Math.PI / 2), up); return [x, y - lift]; }), thick * lerp(0.85, 1.15, R()), pick(inks, R), pick(over, R), R, { h, nb: 3, mix: 0.45, ridge: false });
    }
  };
  // a groove between the bands, with the light on its lower edge; and where it stands
  ring('groove', 1, 0, size * 0.62, ink.dark, dim.dark, 60);
  ring('edge', 1, -size * 0.6, size * 0.5, ink.light, ink.light, 200);
  ring('foot', 0, size * 0.2, size * 0.5, ink.dark, dim.dark, 80);

  // ---------------------------------------------------------------- the lid: rings that turn inwards, like the stars of the Starry Night
  const lid = -5 * ry, oval = (r, a) => [Math.cos(a) * r * rx, lid + Math.sin(a) * r * ry];
  fillPoly(P, arcPts(0, 0, 1, 0, TAU, 40).map(([x, y]) => [x * rx, lid + y * ry]), ink.base[0], 120);
  const rings = Math.max(3, Math.round(rx / (size * 1.05)));
  for (let k = 0; k < rings; k++) {
    const r = 0.955 * (1 - k / rings) + 0.02, n = Math.max(4, Math.round((TAU * r * rx) / (reach * 1.9)));
    for (let i = 0; i < n; i++) {
      const R = rng(hash(seed, 'lid', k, i)), a = ((i + R() * 0.5) / n) * TAU + k * 0.7, b = a + (TAU / n) * lerp(0.9, 1.3, R());
      const light = 0.55 - 0.5 * Math.cos(a - 0.9) + (R() - 0.5) * 0.9 - (k % 3 === 2 ? 0.5 : 0);
      dash(P, [0, 1, 2, 3, 4].map((m) => oval(r - 0.03 * (m / 4), lerp(a, b, m / 4))), size * lerp(0.75, 1.05, R()) * lerp(1, 0.8, r), pick(light > 0.2 ? ink.light : ink.base, R), pick(light > 0.7 ? [[255, 252, 240]] : ink.light, R), R, { h: 150 + R() * 40, nb: 3, mix: 0.5 });
    }
  }
  // its edge catches the light, and throws a shadow on the band under it
  ring('under', 2, -size * 0.85, size * 0.62, ink.dark, dim.dark, 70);
  const n = Math.max(8, Math.round((TAU * rx * 0.8) / (reach * 2)));
  for (let k = 0; k < n; k++) {
    const R = rng(hash(seed, 'rim', k)), a = (k / n) * TAU, b = a + (TAU / n) * 1.15, front = Math.sin((a + b) / 2) > -0.2;
    dash(P, [0, 1, 2, 3].map((m) => oval(0.985, lerp(a, b, m / 3))), size * (front ? 0.72 : 0.5), pick(ink.light, R), pick([[255, 253, 244], ...ink.light], R), R, { h: 205, nb: 3, mix: 0.6, ridge: false });
  }
}

const GLOW = pal(['#f8f2c8', '#f4ecb0', '#fbf6dc']);
/** The night, w × h, over a hill. moon: { x, y, r } · hill, ground: where its top is, for a drum to stand on (x, y) · stars: [{ x, y, r }] */
export function paintYard(P, { w, h, moon, hill, ground, stars }) {
  const sky = P.c.createLinearGradient(0, 0, 0, ground);
  sky.addColorStop(0, '#111c46'); sky.addColorStop(0.55, '#1c3470'); sky.addColorStop(1, '#3a679c');
  P.c.fillStyle = sky; P.c.fillRect(0, 0, w, h);
  P.h.fillStyle = '#505050'; P.h.fillRect(0, 0, w, h);
  const lights = [{ ...moon, r: moon.r * 1.7 }, ...stars], strokes = [];
  for (let j = -1; j * 8.6 < ground + 20; j++) for (let i = -1; i * 8.6 < w + 8; i++) { const R = rng(hash('yard', i, j)); strokes.push({ order: R(), x: (i + R()) * 8.6, y: (j + R()) * 8.6, R }); }
  strokes.sort((a, b) => a.order - b.order);
  for (const { x, y, R } of strokes) {
    // the strokes follow the wind, and turn around whatever shines
    const near = lights.reduce((best, l) => { const d = Math.hypot(x - l.x, y - l.y) / l.r; return d < best.d ? { d, l } : best; }, { d: Infinity });
    const turn = clamp(1.6 - near.d * 0.42), glow = Math.exp(-((near.d / 2.3) ** 2));
    const wind = 0.34 * Math.sin(x / 74 + y / 96) + 0.2 * Math.sin(y / 41 - x / 130), around = Math.atan2(y - near.l.y, x - near.l.x) + Math.PI / 2, flip = Math.cos(wind - around) < 0 ? -1 : 1;
    const dx = lerp(Math.cos(wind), Math.cos(around) * flip, turn), dy = lerp(Math.sin(wind), Math.sin(around) * flip, turn), l = Math.hypot(dx, dy) || 1, half = lerp(6.5, 13, R()) * (1 - 0.3 * turn);
    const tone = clamp(y / ground) * 0.62 + glow * 0.75 + (R() - 0.5) * 0.36 + (vnoise(x / 90, y / 34, 7) - 0.5) * 0.5;
    const ca = tone > 0.92 ? SKY.light : tone > 0.6 ? SKY.low : tone > 0.3 ? SKY.mid : SKY.deep, cb = tone > 0.7 ? SKY.light : tone > 0.35 ? SKY.low : SKY.mid;
    dash(P, [[x - (dx / l) * half, y - (dy / l) * half], [x, y], [x + (dx / l) * half, y + (dy / l) * half]], lerp(5, 7.4, R()), pick(ca, R), pick(cb, R), R, { h: 128 + R() * 40, mix: 0.4 });
  }
  for (const { x, y, r } of stars) {
    for (let k = 3; k >= 0; k--) {
      const d = r * (0.24 + k * 0.36), n = Math.max(4, Math.round((TAU * d) / 8));
      for (let i = 0; i < n; i++) { const R = rng(hash('star', x, k, i)), a = ((i + R() * 0.4) / n) * TAU + k; if (k === 3 && R() < 0.3) continue; dash(P, arcPts(x, y, d, a, a + Math.min(1.3, 7 / d), 3), k ? 3.6 : 5, pick(k > 1 ? SKY.light : GLOW, R), pick(GLOW, R), R, { h: 165, nb: 3 }); }
    }
  }
  paintMoon(P, moon);
  paintLand(P, { w, h, base: ground + 70, line: [0, 0.5, 1, 1.5, 2].map((k) => { const x = k < 1 ? hill * k : lerp(hill, w, k - 1), away = (x - hill) / w; return [x, ground + 62 * away * away + (k === 1.5 ? 3 : 0)]; }) });
}
