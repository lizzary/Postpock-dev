// The coat at the top of the favorites page: that of a postman, deep blue with buttons of gold, and the pocket on it that
// what was kept looks out of. The cloth is behind that and the front of the pocket before it, so they are two pictures.
// Painted with the brush and the blues of the Starry Night.
import { TAU, arcPts, clamp, dash, fillCircle, fillPoly, hash, hx, inPoly, lerp, pal, pick, rng, vnoise } from '../starry/engine.js';
import { SKY } from '../starry/paint.js';

const CLOTH = { deep: pal(['#14205a', '#1a2a6a', '#172461', '#1d3076']), base: pal(['#233c86', '#2a4896', '#26418e', '#1f3680']), light: pal(['#3f68ad', '#4a78b6', '#3860a6', '#5585bd']), lit: pal(['#7ba6c9', '#8db8d0', '#6a98c4']) };
const POCKET = { deep: pal(['#1b2f74', '#203680', '#24408c']), base: pal(['#30539f', '#365cab', '#2c4d98', '#3a63ae']), light: pal(['#5687c0', '#6597c6', '#4b7bba']), lit: pal(['#8fbbd2', '#a3c9d4', '#7fadcb']) };
const NAVY = pal(['#0d1538', '#111b45', '#0f1940']);
const GOLD = { deep: pal(['#8a5f22', '#9a6c28', '#7c5520']), base: pal(['#d5a23c', '#c9942f', '#dfb04c']), light: pal(['#f3d675', '#f7e29a', '#ecc85c']), white: pal(['#fdf6d8', '#fff9e4']) };

/** How far the edge of the pocket gives way in its middle, and how wide its hem is. In units. */
const SAG = 15, HEM = 30;
export const edgeAt = (u) => SAG * (1 - (2 * u - 1) ** 2);
/** How deep a pocket of this width goes; most of that is below the picture. */
const depthOf = (w) => Math.max(236, w * 0.37);
const TOP = 25;                  // points along its edge, before those of its sides
/** The outline of a pocket whose upper corners are 0, 0 and w, 0; inset by so much. */
export function pocketShape(w, inset = 0) {
  const d = depthOf(w), top = Array.from({ length: TOP }, (_, i) => { const u = i / (TOP - 1); return [lerp(inset, w - inset, u), edgeAt(u) + inset]; });
  const side = (s) => [[w / 2 + s * (w / 2 - inset), inset], ...Array.from({ length: 27 }, (_, i) => { const a = (i / 26) * (Math.PI / 2); return [w / 2 + s * (w / 2 - inset) * Math.cos(a) ** 0.46, d * 0.22 + (d * 0.78 - inset) * Math.sin(a)]; })];
  return [...top, ...side(1), ...side(-1).reverse()];
}

/** Strokes in the order they were put on, each a little out of line. where(x, y): is one needed there? */
function scatter(key, grid, x0, y0, x1, y1, where = () => true) {
  const out = [];
  for (let j = -1; y0 + j * grid < y1 + grid; j++) for (let i = -1; x0 + i * grid < x1 + grid; i++) {
    const R = rng(hash(key, i, j)), x = x0 + (i + R()) * grid, y = y0 + (j + R()) * grid;
    if (where(x, y)) out.push({ order: R(), x, y, R });
  }
  return out.sort((a, b) => a.order - b.order);
}
const stroke = (P, x, y, dx, dy, half, size, ca, cb, R, o) => { const l = Math.hypot(dx, dy) || 1, a = (dx / l) * half, b = (dy / l) * half; dash(P, [[x - a, y - b], [x + (R() - 0.5), y + (R() - 0.5)], [x + a, y + b]], size, ca, cb, R, o); };
/** A line that was drawn in several goes. at(t) for t 0–1 → [x, y] */
function seam(P, key, at, long, size, inks, over, o = {}) {
  for (let s = 0; s < long;) {
    const R = rng(hash(key, s | 0)), L = 16 + R() * 20, to = Math.min(long, s + L), mid = at((s + to) / 2 / long);
    dash(P, [at(s / long), [mid[0] + (R() - 0.5) * 1.2, mid[1] + (R() - 0.5) * 1.2], at(to / long)], size * lerp(0.85, 1.15, R()), pick(inks, R), pick(over, R), R, { h: 160, nb: 3, mix: 0.4, ridge: false, ...o });
    s += L * 0.88;
  }
}
/** A line of stitches: short threads that stand out of the cloth. */
function stitches(P, key, at, long, step = 13) {
  const n = Math.round(long / step);
  for (let k = 0; k < n; k++) {
    const R = rng(hash(key, k)), a = at((k + 0.2) / n), b = at((k + 0.72) / n);
    dash(P, [[a[0] + 0.6, a[1] + 1.4], [b[0] + 0.6, b[1] + 1.4]], 3.2, pick(NAVY, R), hx('#14205a'), R, { h: 95, nb: 2, ridge: false });
    dash(P, [a, b], 2.5, pick(GOLD.light, R), pick(GOLD.white, R), R, { h: 215, nb: 2 });
  }
}

/** How the edge of the coat swings, on its way from the top (0) to the lower end (1) of the picture. */
const bend = (t) => 9 * Math.sin(t * 2.6 + 0.4);
/**
 * The cloth, w × h. pocket: { x, y, w }: where the front of the pocket is going to lie on it · seamX: where the coat is buttoned,
 * buttons: how high they are · moon: { x, y, r }, which is in the pocket too, or null
 */
export function paintCoat(P, { w, h, pocket, seamX, buttons, moon }) {
  const g = P.c.createLinearGradient(0, 0, 0, h);
  g.addColorStop(0, '#121c4c'); g.addColorStop(0.45, '#22397f'); g.addColorStop(1, '#1b2c66');
  P.c.fillStyle = g; P.c.fillRect(0, 0, w, h);
  P.h.fillStyle = '#505050'; P.h.fillRect(0, 0, w, h);
  // it falls in folds from the shoulder, which lie closer where it is buttoned
  const lean = (x, y) => 0.16 * Math.sin(x / 210 + 1.1) + 0.1 * Math.sin(y / 95 + x / 130) + (x - seamX) / 5200;
  const fold = (x, y) => { const at = x - y * 0.16 - 14 * Math.sin(y / 120 + x / 240); return 0.6 * Math.sin(at / 47) + 0.34 * Math.sin(at / 19 + 1.7); };
  const sewn = seamX == null ? [] : buttons.map((y) => ({ x: seamX - 54 + bend(y / h), y }));
  for (const { x, y, R } of scatter('coat', 8.6, 0, 0, w, h)) {
    // what is of gold shines on the cloth around it, as the stars of the home page do on their sky
    const near = sewn.reduce((best, b) => { const d = Math.hypot(x - b.x, y - b.y); return d < best.d ? { d, b } : best; }, { d: Infinity, b: null }), glow = Math.exp(-(near.d ** 2) / (58 * 58)), turn = clamp(1.5 - near.d / 62);
    const around = near.b ? Math.atan2(y - near.b.y, x - near.b.x) + Math.PI / 2 : 0, own = Math.PI / 2 - lean(x, y), flip = Math.cos(own - around) < 0 ? -1 : 1;
    const f = fold(x, y) * (1 - turn) + (R() - 0.5) * 0.95 + (vnoise(x / 80, y / 60, 5) - 0.5) * 0.9 - 0.2 - clamp((130 - y) / 130) * 0.4 + glow * 1.05, tone = f > 1.04 ? 'lit' : f > 0.5 ? 'light' : f > -0.4 ? 'base' : 'deep';
    stroke(P, x, y, lerp(Math.cos(own), Math.cos(around) * flip, turn), lerp(Math.sin(own), Math.sin(around) * flip, turn), lerp(8, 15, R()) * (1 - 0.35 * turn), lerp(5.2, 7.6, R()), pick(CLOTH[tone], R), pick(tone === 'deep' ? CLOTH.base : tone === 'lit' ? SKY.light : CLOTH.light, R), R, { h: 128 + R() * 40, mix: 0.42 });
  }

  // ---------------------------------------------------------------- where it is buttoned: an edge, its shadow, and gold
  if (seamX != null) {
    const edge = (off) => (t) => [seamX + off + bend(t), t * (h + 12) - 6];
    seam(P, 'edge-shade', edge(5), h, 11, CLOTH.deep, NAVY, { h: 105 });
    seam(P, 'edge', edge(0), h, 6.5, CLOTH.light, CLOTH.lit, { h: 185 });
    stitches(P, 'edge-stitch', edge(-13), h);
    for (const b of sewn) paintButton(P, b.x, b.y);
  }

  // ---------------------------------------------------------------- inside the pocket, and the shadow the pocket throws
  const { x: px, y: py, w: pw } = pocket;
  const shadow = pocketShape(pw).map(([a, b]) => [px + a + 9, py + b + 12]);
  for (const { x, y, R } of scatter('cast', 8, px - 10, py, px + pw + 24, h, (a, b) => inPoly(shadow, a, b))) stroke(P, x, y, 0.25, 1, 9, 7, pick(NAVY, R), pick(CLOTH.deep, R), R, { h: 100, mix: 0.4 });
  const mouth = [...Array.from({ length: 21 }, (_, i) => [px + (i / 20) * pw, py - 5 * Math.sin((i / 20) * Math.PI)]), [px + pw, py + 60], [px, py + 60]];
  fillPoly(P, mouth, hx('#0c1330'), 70);
  for (let k = 0; k < pw / 5; k++) { const R = rng(hash('inside', k)), x = px + R() * pw, y = py + R() * 34; stroke(P, x, y, 1, 0.05, 10, 5, pick(NAVY, R), pick(CLOTH.deep, R), R, { h: 80, nb: 3 }); }
  if (moon) paintMoon(P, moon);
}

/** A round button of gold with four holes, sewn on with a cross. */
function paintButton(P, x, y, r = 19) {
  for (let k = 0; k < 16; k++) { const R = rng(hash('button-shade', y | 0, k)), a = (k / 16) * TAU; dash(P, arcPts(x + 4, y + 6, r * 0.96, a, a + 0.5, 3), 7, pick(NAVY, R), pick(CLOTH.deep, R), R, { h: 95, nb: 2 }); }
  fillCircle(P, x, y, r, hx('#b98430'), 150);
  for (const [ring, size, from] of [[0.86, 0.3, 0], [0.56, 0.32, 0.4], [0.26, 0.34, 0.9]]) {
    const n = Math.max(5, Math.round((TAU * r * ring) / 9));
    for (let k = 0; k < n; k++) {
      const R = rng(hash('button', y | 0, ring, k)), a = from + (k / n) * TAU, light = Math.cos(a + 0.35 + 2.3) + (R() - 0.5) * 0.7;
      const ink = light > 0.55 ? GOLD.light : light < -0.62 ? GOLD.deep : GOLD.base;
      dash(P, arcPts(x, y, r * ring, a, a + (TAU / n) * 1.15, 4), r * size, pick(ink, R), pick(light > 0 ? GOLD.white : GOLD.light, R), R, { h: 165 + (ring > 0.8 ? 40 : 0), nb: 3, mix: 0.5 });
    }
  }
  const R = rng(hash('thread', y | 0)), d = r * 0.26;
  for (const [sx, sy] of [[1, 1], [1, -1]]) dash(P, [[x - d * sx, y - d * sy], [x + d * sx, y + d * sy]], 3, pick(NAVY, R), hx('#24408c'), R, { h: 225, nb: 2, ridge: false });
}

/** The moon of the mark: a crescent that is open to the upper right, with rings of its light around it. */
export function paintMoon(P, { x, y, r }) {
  const body = pal(['#fbe88e', '#f6da66', '#f1d35a', '#eec958']), rings = [pal(['#f4e9a4', '#e9e39a', '#f6e27a']), pal(['#c4d49a', '#b8d4b0', '#d9dd96']), pal(['#7fb0c4', '#93bdb4', '#6fa3b8'])];
  rings.forEach((inks, ring) => {
    const dist = r + 9 + ring * 9.4, n = Math.round((TAU * dist) / 11.5);
    for (let k = 0; k < n; k++) {
      const R = rng(hash('moon-halo', ring, k));
      if (R() < ring * 0.24) continue;                      // it frays towards the dark
      const from = ((k + R() * 0.4) / n) * TAU + ring * 0.6;
      dash(P, arcPts(x, y, dist * (1 + (R() - 0.5) * 0.05), from, from + 12.5 / dist, 4), lerp(4.6, 6.2, R()), pick(inks, R), pick(ring < 2 ? SKY.white : SKY.light, R), R, { h: 155, nb: 3, mix: 0.4 });
    }
  });
  // between two circles, from tip to tip: across(t) runs from the outer edge to the inner one, along(s) from one tip to the other
  const cut = { x: x + r * 0.43, y: y - r * 0.4, r: r * 0.84 }, far = Math.hypot(cut.x - x, cut.y - y), to = Math.atan2(cut.y - y, cut.x - x);
  const half = Math.acos((far * far + r * r - cut.r * cut.r) / (2 * far * r)), inner = Math.acos((far * far + cut.r * cut.r - r * r) / (2 * far * cut.r));
  const at = (t, u) => { const a = to + half + u * (TAU - 2 * half), b = to + Math.PI - inner + u * 2 * inner; return [lerp(x + Math.cos(a) * r, cut.x + Math.cos(b) * cut.r, t), lerp(y + Math.sin(a) * r, cut.y + Math.sin(b) * cut.r, t)]; };
  const edge = (t) => Array.from({ length: 33 }, (_, i) => at(t, i / 32));
  fillPoly(P, [...edge(0), ...edge(1).reverse()], hx('#e2b944'), 150);
  const strokes = Array.from({ length: Math.round(r * 4.4) }, (_, k) => { const R = rng(hash('moon', k)); return { order: R(), t: 0.07 + R() * 0.86, u: R(), R }; }).sort((p, q) => p.order - q.order);
  for (const { t, u, R } of strokes) {
    const L = lerp(0.03, 0.07, R()), pts = [-1, 0, 1].map((k) => at(t, clamp(u + k * L, 0.01, 0.99)));
    dash(P, pts, lerp(3, 5.2, R()) * Math.min(1, r / 44), pick(t > 0.7 && R() < 0.5 ? GOLD.base : body, R), pick(GOLD.white, R), R, { h: 180, nb: 3, mix: 0.5 });
  }
}

/** The front of the pocket, w wide and with its upper corners at 0, 0; clear all around it. h: how much of it can be seen */
export function paintPocket(P, { w, h }) {
  const shape = pocketShape(w), inner = pocketShape(w, 5), top = (off) => (t) => [lerp(5, w - 5, t), edgeAt(t) + off];
  fillPoly(P, shape, hx('#1c3076'), 110);
  // woven on the slant, and rounded by what is in it
  for (const { x, y, R } of scatter('pocket', 8.2, 0, 0, w, h + 8, (a, b) => inPoly(inner, a, b))) {
    const u = x / w, round = Math.sin(u * Math.PI) * 0.55 - 0.26 - clamp((y - h * 0.5) / h) * 0.3, f = round + 0.42 * Math.sin((x - y * 0.4) / 46) + (R() - 0.5) * 0.95 + (vnoise(x / 60, y / 46, 9) - 0.5) * 0.7;
    const tone = f > 0.78 ? 'lit' : f > 0.32 ? 'light' : f > -0.46 ? 'base' : 'deep';
    stroke(P, x, y, 1, lerp(-0.62, -0.42, R()) + (u - 0.5) * 0.35, lerp(7, 13, R()), lerp(4.8, 7, R()), pick(POCKET[tone], R), pick(tone === 'deep' ? POCKET.base : tone === 'lit' ? SKY.white : POCKET.light, R), R, { h: 132 + R() * 40, mix: 0.42 });
  }
  // the hem: a band along the edge with a braid of gold, as a postman has it
  for (const { x, y, R } of scatter('hem', 7, 0, 0, w, HEM + SAG + 6, (a, b) => { const e = edgeAt(a / w); return a > 4 && a < w - 4 && b > e + 2 && b < e + HEM; })) {
    const e = edgeAt(x / w), light = 1 - (y - e) / HEM + (R() - 0.5) * 0.8;
    stroke(P, x, y, 1, (2 * SAG * 2 * (1 - (2 * x) / w)) / w, lerp(7, 13, R()), lerp(4.6, 6.4, R()), pick(light > 0.9 ? POCKET.light : light > 0.3 ? POCKET.base : POCKET.deep, R), pick(POCKET.light, R), R, { h: 150 + R() * 30, mix: 0.4 });
  }
  seam(P, 'hem-under', top(HEM + 2.5), w, 5, NAVY, CLOTH.deep, { h: 90 });
  const n = Math.round(w / 15);
  for (let k = 0; k < n; k++) {
    const R = rng(hash('braid', k)), a = (k + 0.5) / n, x = lerp(12, w - 12, a), y = edgeAt(x / w) + HEM / 2 + 1, up = k % 2 ? 1 : -1;
    dash(P, [[x - 8.4, y + 4.6 * up + 1.4], [x, y + 1.4], [x + 8.4, y - 4.6 * up + 1.4]], 5.4, pick(GOLD.deep, R), pick(NAVY, R), R, { h: 130, nb: 2, ridge: false });
    dash(P, [[x - 8.4, y + 4.6 * up], [x, y], [x + 8.4, y - 4.6 * up]], 4.6, pick(R() < 0.7 ? GOLD.base : GOLD.light, R), pick(GOLD.light, R), R, { h: 205, nb: 3, mix: 0.6 });
  }
  seam(P, 'lip', top(2.4), w, 5.4, POCKET.lit, SKY.white, { h: 200 });

  // sewn on all around
  const round = pocketShape(w, 13).slice(TOP), cum = [0];
  for (let i = 1; i < round.length; i++) cum.push(cum[i - 1] + Math.hypot(round[i][0] - round[i - 1][0], round[i][1] - round[i - 1][1]));
  const along = (t) => { const s = clamp(t) * cum.at(-1); let i = 1; while (i < cum.length - 1 && cum[i] < s) i++; const f = (s - cum[i - 1]) / (cum[i] - cum[i - 1] || 1); return [lerp(round[i - 1][0], round[i][0], f), lerp(round[i - 1][1], round[i][1], f)]; };
  stitches(P, 'pocket-stitch', along, cum.at(-1));
  const rim = pocketShape(w, 2.5).slice(TOP), whole = cum.at(-1);
  const rimAt = (t) => { const i = clamp(t) * (rim.length - 1), a = Math.floor(i), b = Math.min(rim.length - 1, a + 1); return [lerp(rim[a][0], rim[b][0], i - a), lerp(rim[a][1], rim[b][1], i - a)]; };
  seam(P, 'rim', rimAt, whole, 4.8, POCKET.light, POCKET.lit, { h: 190 });
}
