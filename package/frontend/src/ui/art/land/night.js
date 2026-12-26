// The night over the days: a sky whose strokes run with the rows of stars, the wind that carries the trend, and the
// land that rises with the total. Painted with the brush and the colours of the home page's Starry Night.
import { TAU, arcPts, clamp, curveFn, dash, fillCircle, fillPoly, hash, hx, lerp, litCanvas, pal, pick, Painter, rng, stream, vnoise } from '../starry/engine.js';
import { SKY, paintHouse } from '../starry/paint.js';

/** How far the sky lifts and falls along the way: the rows of days, the strokes and the names of the months go with it. */
export const swell = (x) => 6.5 * Math.sin(x / 104 + 0.4) + 2.5 * Math.sin(x / 43 + 2);
const slopeOf = (f, x, d = 5) => (f(x + d) - f(x - d)) / (2 * d);
const unit = (slope) => { const l = Math.hypot(1, slope); return [1 / l, slope / l]; };
const sorted = (strokes) => strokes.sort((a, b) => a.order - b.order);

/** A grid of places for strokes, each a little out of line. where(x, y): is one needed there? */
function scatter(key, grid, w, h, where) {
  const out = [];
  for (let j = -1; j * grid < h + grid; j++) for (let i = -1; i * grid < w + grid; i++) {
    const R = rng(hash(key, i, j)), x = (i + R()) * grid, y = (j + R()) * grid;
    if (!where || where(x, y)) out.push({ order: R(), x, y, R });
  }
  return sorted(out);
}

/** The sky, down to `floor`. days: [top, bottom] of the rows of stars, where it stays dark and even. */
export function paintSky(P, { w, floor, days }) {
  // as deep as the colours of the strokes, which leave gaps
  const g = P.c.createLinearGradient(0, 0, 0, floor);
  g.addColorStop(0, '#13204e'); g.addColorStop(0.55, '#1d3470'); g.addColorStop(1, '#4272a6');
  P.c.fillStyle = g; P.c.fillRect(0, 0, w, floor + 30);
  P.h.fillStyle = '#505050'; P.h.fillRect(0, 0, w, floor + 30);
  const flow = (x, y) => {
    const near = clamp(1 - Math.max(0, days[0] - y, y - days[1]) / 90);
    return unit(slopeOf(swell, x) * (0.5 + 0.5 * near) + (1 - near) * (0.13 * Math.sin(x / 150 + y / 58) + 0.09 * Math.sin(x / 47 - y / 36)));
  };
  for (const { x, y, R } of scatter('night', 8.8, w, floor + 12)) {
    const depth = clamp(y / floor), z = depth + (R() - 0.5) * 0.24, open = y < days[0] - 14 || y > days[1] + 26;
    let ca = pick(z < 0.6 ? SKY.deep : z < 0.86 ? SKY.mid : SKY.low, R), cb = pick(z < 0.7 ? SKY.mid : SKY.low, R);
    // here and there a lighter stream, but not behind the stars
    if (open && vnoise(x / 130, y / 30, 3) > 0.66 && R() < 0.42) { ca = pick(SKY.mid, R); cb = pick(R() < 0.5 ? SKY.light : SKY.low, R); }
    dash(P, stream(x, y, lerp(17, 34, R()), flow), lerp(5.2, 7.6, R()), ca, cb, R, { h: 130 + R() * 36, mix: 0.35 });
  }
}

/** The wind along a line (control points): a bright stream with fainter ones beside it. */
export function paintWind(P, { w, line }) {
  const at = curveFn(line), y = (x) => at(clamp(x, 0, w));
  const strokes = [];
  for (let i = 0; i < w * 0.7; i++) { const R = rng(hash('wind', i)); strokes.push({ order: R(), x: R() * w, off: (R() + R() + R() - 1.5) * 13, R }); }
  for (const { x, off, R } of sorted(strokes)) {
    const L = lerp(16, 34, R()), pts = [-2, -1, 0, 1, 2].map((k) => [x + (k / 4) * L, y(x + (k / 4) * L) + off]);
    const far = Math.abs(off), tone = far < 4.5 ? (R() < 0.55 ? SKY.white : SKY.light) : far < 10 ? (R() < 0.6 ? SKY.light : SKY.low) : SKY.low;
    dash(P, pts, lerp(3.4, 5, R()), pick(tone, R), pick(far < 10 ? SKY.white : SKY.light, R), R, { h: 165, nb: 3 });
  }
}

const LAND = {
  hill: pal(['#1f4050', '#2a5060', '#234a4a', '#2e4a40', '#244a58', '#2f5a4a']), hillLight: pal(['#5a8a7a', '#6a9a76', '#4f7a80', '#86a860']),
  field: pal(['#3d5f38', '#4a6c3c', '#5a7a40', '#38522e']), fieldLight: pal(['#a3a24a', '#8f9c44', '#bdb35a']), rim: pal(['#cfe0c0', '#e6e2a8', '#b8d4b8']),
};
/** The land under a line (control points), hills above `base` and fields below it. */
export function paintLand(P, { w, h, line, base }) {
  const at = curveFn(line), ridge = (x) => at(clamp(x, 0, w)), outline = [[-6, h + 6]];
  for (let x = -6; x <= w + 6; x += 4) outline.push([x, ridge(x)]);
  fillPoly(P, [...outline, [w + 6, h + 6]], hx('#1d3a48'), 90);
  for (const { x, y, R } of scatter('land', 8.2, w, h, (px, py) => py > ridge(px) + 2)) {
    const deep = y - ridge(x), low = clamp((y - base + 64) / 90) + (R() - 0.5) * 0.4 > 0.5, lit = R() < (deep < 12 ? 0.5 : 0.17);
    const [dx, dy] = unit(slopeOf(ridge, x) * clamp(1 - deep / 150) + 0.1 * Math.sin(x * 0.03 + y * 0.09)), half = lerp(7, 14, R());
    dash(P, [[x - dx * half, y - dy * half], [x, y], [x + dx * half, y + dy * half]], lerp(5, 7, R()),
      pick(low ? (lit ? LAND.fieldLight : LAND.field) : lit ? LAND.hillLight : LAND.hill, R), pick(low ? LAND.fieldLight : LAND.hillLight, R), R, { h: 142, mix: 0.4 });
  }
  for (let x = 0; x < w;) {
    const R = rng(hash('rim', x | 0)), L = 16 + R() * 18;
    dash(P, [0, 1, 2, 3, 4].map((k) => [x + (k / 4) * L, ridge(x + (k / 4) * L) + 0.5]), 3, pick(LAND.rim, R), hx('#f6f0de'), R, { h: 185, nb: 2, ridge: false });
    x += L * 0.86;
  }
}

// ------------------------------------------------------------------ houses
const HOUSES = [
  { w: 40, h: 24, roof: 18, side: 13, type: 'gable', roofC: 'blue', win: [[8, 7], [25, 7]], door: 16 },
  { w: 44, h: 23, roof: 17, side: 12, type: 'long', roofC: 'red', win: [[8, 7], [30, 7]], door: 18 },
  { w: 38, h: 27, roof: 18, side: 12, type: 'gable', roofC: 'green', win: [[7, 8], [25, 8]], door: 15 },
  { w: 42, h: 22, roof: 16, side: 12, type: 'long', roofC: 'blue', win: [[8, 6], [28, 6]], door: 17 },
];
/** The sheet of houses, side by side: how many, the size of each place, and where in it a house stands. In units. */
export const HOUSE = { kinds: HOUSES.length, w: 68, h: 56, foot: 50, middle: 32 };
/** A house of the village on the home page, with somebody at home. → a canvas */
export function paintHome(S, kind) {
  const house = { x: 0, yb: 0, ...HOUSES[kind] }, P = new Painter(S, -6, -HOUSE.foot, HOUSE.w, HOUSE.h), key = `home${kind}`;
  P.clear();
  paintHouse(P, { ...house, win: [] }, key);
  for (const [dx, dy] of house.win) {
    const y = dy - house.h, R = rng(hash(key, dx));
    fillPoly(P, [[dx, y], [dx + 6, y], [dx + 6, y + 8], [dx, y + 8]], hx('#f2c84a'), 170);
    dash(P, [[dx + 2, y + 1], [dx + 2.4, y + 7]], 3.4, hx('#fff0a8'), hx('#f6d860'), R, { h: 205, nb: 2 });
  }
  return litCanvas(P, { relief: 0.02 });
}

// ------------------------------------------------------------------ stars
const CORE = 9, STEP = 7;
/** The sheet of stars: with 0–4 rings, in 3 variants, each in a square of `size` units. */
export const STAR = { rings: 5, variants: 3, size: 2 * (CORE + 4 * STEP + 4) };
/** How wide the star with so many rings is, in units. */
export const starWidth = (rings) => 2 * (CORE + rings * STEP + 1);
const RINGS = [pal(['#f3d863', '#ecc850', '#f8e58c']), pal(['#f8f2c8', '#f4ecb0', '#fbf6dc']), pal(['#c9dcae', '#b4d2b4', '#dfe6a4']), pal(['#8fbdd0', '#a8ccd2', '#79a9c6'])];
/** A star with 0–4 rings of dabs around it, the more the brighter the day. → a canvas; `variant` paints another one. */
export function paintStar(S, rings, variant) {
  const r = CORE + rings * STEP + 4, P = new Painter(S, -r, -r, 2 * r, 2 * r);
  P.clear();
  for (let ring = rings; ring >= 1; ring--) {
    const turn = rng(hash('turn', rings, variant, ring))() * TAU, dist = CORE + ring * STEP - 2.4, n = Math.max(5, Math.round((TAU * dist) / 12.5));
    for (let k = 0; k < n; k++) {
      const R = rng(hash('ray', rings, variant, ring, k));
      if (ring === rings && rings > 1 && R() < 0.16) continue;                 // the outermost ring is ragged
      const from = turn + ((k + R() * 0.35) / n) * TAU, bend = 1 + (R() - 0.5) * 0.1;
      dash(P, arcPts(0, 0, dist * bend, from, from + Math.min(1.2, 9.5 / dist), 4), lerp(4.4, 5.8, R()), pick(RINGS[ring - 1], R), pick(SKY.white, R), R, { h: 165, nb: 3 });
    }
  }
  fillCircle(P, 0, 0, CORE * 0.92, hx('#fbf4cc'), 190);
  for (let k = 0; k < 5; k++) {
    const R = rng(hash('core', rings, variant, k)), a = R() * TAU, l = CORE * 0.46;
    dash(P, [[Math.cos(a) * l, Math.sin(a) * l], [-Math.cos(a) * l, -Math.sin(a) * l]], CORE * 0.8, pick(pal(['#fffbe8', '#f8f2c0', '#f6e27a']), R), hx('#ffffff'), R, { h: 200, nb: 3, ridge: false });
  }
  return litCanvas(P, { relief: 0.02 });
}
