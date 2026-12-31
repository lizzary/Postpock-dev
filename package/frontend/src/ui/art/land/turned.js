// Canvases that stand on the floor with their faces to the wall, as they do where somebody paints: the pictures are there, only nobody can look at them. So
// it is with snapshots that cannot be read. One that is bare has lost its cloth, and through its bars one sees what is behind it.
import { clamp, dash, fillPoly, hash, hx, lerp, mixC, pal, pick, rng, vnoise } from '../starry/engine.js';
import { paintRoom } from './room.js';

const LINEN = { base: pal(['#ab9473', '#a18a6c', '#b59e7b', '#a8926f']), light: pal(['#c9b48d', '#c0aa84', '#d3bf99']), dark: pal(['#7f6c62', '#74625f', '#8a7565']) };
const PINE = { base: pal(['#b98549', '#ad7a42', '#c49253', '#b07e47']), light: pal(['#e0b872', '#d6ab64', '#ebc988']), dark: pal(['#7a5238', '#6a4532', '#875c3c']) };
const PAPER = { base: pal(['#efe5c8', '#e8dcbb', '#f3ead0']), edge: pal(['#b8a57c', '#a8946e']) };
const NIGHT = pal(['#10163a', '#161c40', '#0d1231']), CORD = pal(['#d9c48e', '#c9b17a']), TACK = [hx('#f4e6b8'), hx('#4a3730')];

/**
 * Where the parts of one are. x, y: the middle of its lower edge · w, h: its size · turn: radians. It leans on the wall, so that it is a little narrower at its top.
 * → a function from two shares, u from its left to its right and v from its top to its foot, to a point
 */
const placeOf = ({ x, y, w, h, turn = 0 }) => {
  const c = Math.cos(turn), s = Math.sin(turn);
  return (u, v) => { const up = (1 - v) * h, across = (u - 0.5) * w * (1 - 0.035 * (1 - v)); return [x + across * c + up * s, y + across * s - up * c]; };
};
/** How wide the bars are, for one of this size. */
const barOf = ({ w, h }) => Math.min(w, h) * 0.115;

/** Strokes one behind the other from one point to another, about `step` long. tone(t, R) → [paints, paints on the same brush] */
function row(P, key, a, b, size, step, tone, h = 165) {
  const long = Math.hypot(b[0] - a[0], b[1] - a[1]), at = (t) => [lerp(a[0], b[0], t), lerp(a[1], b[1], t)], R = rng(hash(key));
  for (let t = -R() * 0.7 * (step / long); t < 1;) {
    const from = clamp(t), to = clamp(t + (step / long) * lerp(0.7, 1.5, R())), [ink, over] = tone((from + to) / 2, R);
    if ((to - from) * long > 1) dash(P, [at(from), at((from + to) / 2), at(to)], size * lerp(0.9, 1.14, R()), pick(ink, R), pick(over, R), R, { h: h + R() * 18, nb: 3, mix: 0.5, ridge: false });
    t = to >= 1 ? 1 : to - (size * 0.6) / long;
  }
}
const thin = (P, key, points, size, inks, h = 90) => { const R = rng(hash(key)); dash(P, points, size, pick(inks, R), pick(inks, R), R, { h, nb: 2, mix: 0.4, ridge: false }); };

/** One of its bars: between two points on its outer side, and as wide as `inward` reaches. lit: how much light falls on it (-1–1) */
function paintBar(P, key, a, b, inward, size, lit) {
  const wide = Math.hypot(...inward), n = Math.max(2, Math.round(wide / (size * 0.9))), along = (p, k) => [p[0] + inward[0] * k, p[1] + inward[1] * k];
  fillPoly(P, [a, b, along(b, 1), along(a, 1)], PINE.dark[0], 120);
  for (let j = 0; j < n; j++) {
    const k = (j + 0.5) / n;
    row(P, `${key}/${j}`, along(a, k), along(b, k), (wide / n) * 1.16, size * 17, (t, R) => { const light = lit + 0.56 - k * 0.7 + (R() - 0.5) * 0.4; return [light > 0.5 ? PINE.light : light < -0.1 ? PINE.dark : PINE.base, light > 0.16 ? PINE.light : PINE.base]; }, 172);
  }
  thin(P, key + 'edge', [along(a, 1), along(b, 1)], size * 0.42, PINE.dark, 70);
}

/** The back of one. bare: without its cloth · size: of the brush · label: { u, v, w, h, turn }, a piece of paper on it, see labelOf */
function paintBack(P, key, canvas, size) {
  const { w, h, bare, label } = canvas, at = placeOf(canvas), bar = barOf(canvas), bu = bar / w, bv = bar / h;
  if (!bare) {
    fillPoly(P, [at(0, 0), at(1, 0), at(1, 1), at(0, 1)], mixC(LINEN.base[1], LINEN.dark[0], 0.45), 116);
    const strokes = [];
    for (let i = 0; i < (w * h) / (size * size * 3); i++) { const R = rng(hash(key, 'linen', i)); strokes.push({ order: R(), u: lerp(bu * 0.7, 1 - bu * 0.7, R()), v: lerp(bv * 0.7, 1 - bv * 0.7, R()), R }); }
    strokes.sort((a, b) => a.order - b.order);
    for (const { u, v, R } of strokes) {
      // the bars at its top and on its left keep the light away from what is next to them
      const deep = Math.exp(-Math.max(0, (v - bv) * h) / (bar * 0.55)) * 0.75 + Math.exp(-Math.max(0, (u - bu) * w) / (bar * 0.5)) * 0.5, light = 0.6 - v * 0.34 - deep + (R() - 0.5) * 0.34 + (vnoise((u * w) / 34, (v * h) / 34, hash(key) % 91) - 0.5) * 0.7;
      const half = (size * lerp(1.7, 3.2, R())) / (R() < 0.7 ? w : -h);              // woven: most go across, and some up
      dash(P, half > 0 ? [at(u - half, v), at(u, v), at(u + half, v)] : [at(u, v + half), at(u, v), at(u, v - half)], size * lerp(0.8, 1.1, R()), pick(light > 0.56 ? LINEN.light : light < 0.06 ? LINEN.dark : LINEN.base, R), pick(light > 0.3 ? LINEN.light : light < -0.1 ? LINEN.dark : LINEN.base, R), R, { h: 122 + R() * 14, nb: 4, mix: 0.4, ridge: false });
    }
  }
  // a bar across its middle keeps a large one in shape
  const across = w > h, m = 0.42;
  if (across) paintBar(P, key + 'mid', at(0.5 - bu * m, 0.02), at(0.5 - bu * m, 0.98), [bar * m * 2, 0], size, 0.05);
  else paintBar(P, key + 'mid', at(0.02, 0.5 - bv * m), at(0.98, 0.5 - bv * m), [0, bar * m * 2], size, 0.05);
  const side = (a, b, c, name, lit) => paintBar(P, key + name, a, b, [c[0] - a[0], c[1] - a[1]], size, lit);
  side(at(0, 0), at(0, 1), at(bu, 0), 'left', 0.16);
  side(at(1 - bu, 0), at(1 - bu, 1), at(1, 0), 'right', -0.1);
  side(at(0, 0), at(1, 0), at(0, bv), 'top', 0.24);
  side(at(0, 1 - bv), at(1, 1 - bv), at(0, 1), 'foot', -0.06);
  for (const [u, v] of [[0, 0], [1, 0], [1, 1], [0, 1]]) {
    const du = u ? -1 : 1, dv = v ? -1 : 1;
    thin(P, `${key}joint${u}${v}`, [at(u, v), at(u + du * bu, v + dv * bv)], size * 0.4, PINE.dark, 60);
    // two wedges in each corner, to stretch it with
    if (!bare) for (const [a, b] of [[1.9, 1.08], [1.08, 1.9]]) thin(P, `${key}wedge${u}${v}${a}`, [at(u + du * bu * 1.02, v + dv * bv * 1.02), at(u + du * bu * a, v + dv * bv * b)], size * 1.05, PINE.light, 200);
  }
  // its cloth comes round the edge, and is nailed to the bars
  if (!bare) for (const [a, b, long, name] of [[[0, 0.012], [1, 0.012], w, 'top'], [[0, 0.99], [1, 0.99], w, 'foot'], [[0.01, 0], [0.01, 1], h, 'left'], [[0.99, 0], [0.99, 1], h, 'right']]) {
    row(P, key + 'hem' + name, at(...a), at(...b), size * 1.25, size * 4, (t, R) => [R() < 0.6 ? LINEN.light : LINEN.base, LINEN.light], 185);
    for (let i = 1, n = Math.max(3, Math.round(long / (size * 11))); i < n; i++) { const [x, y] = at(lerp(a[0], b[0], i / n), lerp(a[1], b[1], i / n)), R = rng(hash(key, name, i)); dash(P, [[x - size * 0.2, y], [x + size * 0.24, y + size * 0.1]], size * 0.62, TACK[1], TACK[1], R, { h: 220, nb: 2, ridge: false }); dash(P, [[x - size * 0.2, y - size * 0.12], [x + 0.32, y - size * 0.1]], size * 0.26, TACK[0], TACK[0], R, { h: 240, nb: 2, ridge: false }); }
  }
  // what it hangs from when it is on a wall
  const slack = [0.06, 0.3, 0.5, 0.7, 0.94].map((u, i) => at(u, [0.27, 0.36, 0.385, 0.35, 0.27][i]));
  if (!label) thin(P, key + 'cord', slack, size * 0.46, CORD, 210);
  if (label) paintLabel(P, key, labelOf(canvas), size);
}

/** Where the piece of paper on a canvas is, for what the page writes on it: { x, y: its middle, w, h, turn (radians) } */
export function labelOf(canvas) {
  const { u, v, w, h, turn = 0 } = canvas.label, [x, y] = placeOf(canvas)(u, v);
  return { x, y, w, h, turn: (canvas.turn ?? 0) + turn };
}
function paintLabel(P, key, { x, y, w, h, turn }, size) {
  const c = Math.cos(turn), s = Math.sin(turn), at = (a, b) => [x + a * w * c - b * h * s, y + a * w * s + b * h * c], corners = (d) => [at(-0.5, -0.5), at(0.5, -0.5), at(0.5, 0.5), at(-0.5, 0.5)].map(([a, b]) => [a + d, b + d]);
  fillPoly(P, corners(size * 0.55), LINEN.dark[2], 80, 0.75);
  fillPoly(P, corners(0), PAPER.base[0], 175);
  // smooth, since it is written on: its strokes have a colour, but no height
  for (let i = 0; i < (w * h) / (size * size * 16); i++) { const R = rng(hash(key, 'paper', i)), a = lerp(-0.44, 0.44, R()), b = lerp(-0.42, 0.42, R()); dash(P, [at(Math.max(-0.48, a - 0.12), b), at(a, b), at(Math.min(0.48, a + 0.12), b)], size * 1.7, pick(PAPER.base, R), pick(PAPER.base, R), R, { noH: true, nb: 3, mix: 0.6, alpha: 0.7 }); }
  thin(P, key + 'paper-edge', [at(-0.5, 0.5), at(0.5, 0.5), at(0.5, -0.5)], size * 0.3, PAPER.edge, 150);
}

/** Paint them. canvases: [{ x, y, w, h, turn, bare, label }], the first at the back · size: of the brush · floor: they throw a shadow on it, and on the wall · shade: where there is no floor, the colour (hex) of the shadow under them */
export function paintTurned(P, { canvases, size, floor, shade }) {
  if (shade) for (const [nr, { x, y, w }] of canvases.entries()) for (let k = 0; k < w / 3; k++) { const R = rng(hash('ground', nr, k)), at = lerp(x - w * 0.5, x + w * 0.66, R()); dash(P, [[at - 4, y + 0.6], [at, y + lerp(0, 1.4, R())], [at + 4, y + 0.4]], 1.3, hx(shade), hx(shade), R, { h: 100, nb: 2, ridge: false }); }
  canvases.forEach((canvas, nr) => {
    const { w, h } = canvas, at = placeOf(canvas), key = 'turned' + nr;
    // the light comes from over it, a little from the left
    if (floor) {
      fillPoly(P, [at(0.96, 0.05), at(1, 0.03), ...[[0.05, 13], [0.98, 20]].map(([v, far]) => { const [x, y] = at(1, v); return [x + far, y]; }), at(0.96, 1)], NIGHT[0], 80, 0.6);
      for (let k = 0; k < (w + h) / 2.6; k++) {
        const R = rng(hash(key, 'shade', k)), beside = R() < 0.66, t = R(), [x, y] = beside ? at(1, lerp(0.04, 1, t)) : at(t, 1), far = beside ? lerp(-2, lerp(12, 20, t), R()) : lerp(-4, 8, R());
        dash(P, beside ? [[x + far - 1, y - 9], [x + far, y], [x + far, y + Math.min(9, (1 - t) * h + 4)]] : [[x - 15, y + far + 0.4], [x, y + far], [x + 15, y + far]], lerp(4, 6, R()), pick(NIGHT, R), beside ? hx('#17214c') : hx('#33222f'), R, { h: 92, nb: 3, mix: 0.7, alpha: 0.5, ridge: false });
      }
    }
    paintBack(P, key, canvas, size);
  });
}

/**
 * Three of them in a room at night, for a picture of w × h units: beside each other if it is wide, else more behind each other. bare: whether the one in front has lost
 * its cloth. Otherwise there is a piece of paper on it.
 * → { lamps, canvases }, the one in front is the last
 */
export function layStudio(w, h, bare) {
  const paper = !bare && { u: 0.5, v: 0.72, w: 176, h: 90, turn: -0.02 }, front = { w: 240, h: 278, turn: -0.012, bare, label: paper || undefined };
  if (w > h) return { lamps: [{ x: w * 0.79, y: h * 0.24 }], canvases: [{ x: w * 0.13, y: h - 54, w: 158, h: 214, turn: -0.035 }, { x: w * 0.7, y: h - 50, w: 256, h: 166, turn: 0.03 }, { ...front, x: w * 0.4, y: h - 24 }] };
  const y = h - 32, tall = Math.min(322, h - 250);
  return { lamps: [{ x: w * 0.66, y: Math.max(72, h * 0.18) }], canvases: [{ x: w * 0.7, y: y - 28, w: 186, h: tall, turn: 0.022 }, { x: w * 0.27, y: y - 20, w: 226, h: 168, turn: -0.03 }, { ...front, x: w * 0.52, y }] };
}
/** The corners of one, for a plain drawing. */
export const cornersOf = (canvas) => [[0, 0], [1, 0], [1, 1], [0, 1]].map(([u, v]) => placeOf(canvas)(u, v));

export function paintStudio(P, { w, h, bare }) {
  const { lamps, canvases } = layStudio(w, h, bare);
  paintRoom(P, { w, h, lamps, chair: null });
  paintTurned(P, { canvases, size: 3.6, floor: true });
  // the night is deepest in the corners
  const g = P.c.createRadialGradient(w * 0.5, h * 0.52, Math.min(w, h) * 0.35, w * 0.5, h * 0.52, Math.hypot(w, h) * 0.62), dark = mixC(NIGHT[0], hx('#1d1838'), 0.3).map(Math.round).join();
  g.addColorStop(0, `rgba(${dark}, 0)`); g.addColorStop(1, `rgba(${dark}, 0.62)`);
  P.c.fillStyle = g; P.c.fillRect(0, 0, w, h);
}
