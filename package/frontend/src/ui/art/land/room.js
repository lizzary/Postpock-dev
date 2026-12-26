// The room the gallery hangs in, at night: a blue wall under lamps with rings of light around them, a boarded floor, a
// straw chair to sit down on; and the frames for what hangs there. With the brush and the blues of the Starry Night.
import { TAU, arcPts, clamp, dash, fillCircle, fillPoly, hash, hx, lerp, pal, pick, rng, smoothPath, vnoise } from '../starry/engine.js';
import { SKY } from '../starry/paint.js';

const RINGS = [pal(['#fbe88e', '#f6da66', '#fdf2b4']), pal(['#f1d35a', '#e9c64c', '#f6e27a']), pal(['#d9dd96', '#c4d49a', '#e6e2a0']), pal(['#a8c9ac', '#93bdb4', '#b8d4b0']), pal(['#6fa3b8', '#5f96b4', '#86b2bd'])];
const WOOD = { base: pal(['#8a5a3a', '#7c4d33', '#94643f', '#6f4430']), light: pal(['#b98452', '#c79a5e', '#a8744a']), lit: pal(['#e0b468', '#d8a656', '#ecc983']), dark: pal(['#4a2f2b', '#3c2a30', '#553630']) };
const PANEL = { base: pal(['#1c3a4a', '#21434f', '#193344']), light: pal(['#4d7f7c', '#5f918a', '#3f6e72']), rim: pal(['#c9b98a', '#d9cb9c', '#b8a676']) };

/** How high the floor reaches, and the panel over it. In units. */
export const FLOOR = 76, SKIRT = 24;
/** Paint a room of w × h. lamps: where they hang, [{ x, y }] · chair: where a chair stands (x), or null */
export function paintRoom(P, { w, h, lamps, chair }) {
  const floor = h - FLOOR, rail = floor - SKIRT;
  const nearest = (x, y) => lamps.reduce((best, l) => { const d = Math.hypot(x - l.x, y - l.y); return d < best.d ? { d, l } : best; }, { d: Infinity, l: null });

  // ---------------------------------------------------------------- the wall
  const g = P.c.createLinearGradient(0, 0, 0, floor);
  g.addColorStop(0, '#13204e'); g.addColorStop(0.5, '#20407c'); g.addColorStop(1, '#1a3266');
  P.c.fillStyle = g; P.c.fillRect(0, 0, w, floor + 4);
  P.h.fillStyle = '#505050'; P.h.fillRect(0, 0, w, h);
  const strokes = [];
  for (let j = -1; j * 8.6 < rail + 8; j++) for (let i = -1; i * 8.6 < w + 8; i++) { const R = rng(hash('wall', i, j)); strokes.push({ order: R(), x: (i + R()) * 8.6, y: (j + R()) * 8.6, R }); }
  strokes.sort((a, b) => a.order - b.order);
  for (const { x, y, R } of strokes) {
    const { d, l } = nearest(x, y), glow = Math.exp(-(d * d) / (150 * 150)), turn = clamp(1.25 - d / 150);
    // away from the lamps the brush went up and down, a little askew; around them it goes in rings
    const own = -1.32 + (vnoise(x / 90, y / 70, 11) - 0.5) * 0.7 + (R() - 0.5) * 0.2, around = Math.atan2(y - l.y, x - l.x) + Math.PI / 2;
    const ax = Math.cos(own) * (1 - turn) + Math.cos(around) * turn * (Math.cos(own - around) < 0 ? -1 : 1), ay = Math.sin(own) * (1 - turn) + Math.sin(around) * turn * (Math.cos(own - around) < 0 ? -1 : 1);
    const len = Math.hypot(ax, ay) || 1, half = lerp(8, 15, R()) / 2, dx = (ax / len) * half, dy = (ay / len) * half;
    const tone = glow + (R() - 0.5) * 0.3 + (vnoise(x / 60, y / 60, 5) - 0.5) * 0.2;
    const ink = tone > 0.86 ? SKY.light : tone > 0.62 ? SKY.low : tone > 0.3 ? SKY.mid : SKY.deep, other = tone > 0.62 ? SKY.light : tone > 0.3 ? SKY.low : SKY.mid;
    dash(P, [[x - dx, y - dy], [x, y], [x + dx, y + dy]], lerp(5, 7.4, R()), pick(ink, R), pick(other, R), R, { h: 128 + R() * 40, mix: 0.4 });
  }

  // ---------------------------------------------------------------- the panel at the foot of the wall, and the floor
  fillPoly(P, [[0, rail], [w, rail], [w, floor], [0, floor]], hx('#1a3644'), 90);
  for (let x = -6; x < w + 6; x += 6.4) {
    const R = rng(hash('panel', x | 0)), lit = nearest(x, rail).d < 330 && R() < 0.34;
    dash(P, [[x + R() * 3, rail + 3], [x + R() * 3, (rail + floor) / 2], [x + R() * 3, floor - 2]], lerp(5, 6.6, R()), pick(lit ? PANEL.light : PANEL.base, R), pick(PANEL.light, R), R, { h: 140, mix: 0.3, nb: 3 });
  }
  for (const [y, inks, size] of [[rail, PANEL.rim, 4.6], [floor, WOOD.dark, 5]]) for (let x = -4; x < w;) { const R = rng(hash('rim', y, x | 0)), L = 24 + R() * 30; dash(P, [[x, y + R() - 0.5], [x + L / 2, y + (R() - 0.5) * 1.6], [x + L, y + R() - 0.5]], size, pick(inks, R), pick(SKY.white, R), R, { h: 185, nb: 3, mix: y === rail ? 0.4 : 0.1, ridge: false }); x += L * 0.9; }
  fillPoly(P, [[0, floor + 2], [w, floor + 2], [w, h], [0, h]], hx('#5a3a30'), 80);
  // the boards run towards a point far behind the wall
  const vx = w / 2, vy = floor - 330, at = (u, y) => vx + (u - vx) * ((y - vy) / (h - vy));
  const boards = Math.round(w / 34), planks = [];
  for (let b = -Math.round(boards * 0.6); b < boards * 1.6; b++) for (let k = 0; k < 17; k++) { const R = rng(hash('plank', b, k)); planks.push({ order: R(), b, R }); }
  planks.sort((a, z) => a.order - z.order);
  for (const { b, R } of planks) {
    const u = (b + 0.12 + R() * 0.76) * 34, y0 = floor + 2 + R() * (h - floor - 10), y1 = Math.min(h + 4, y0 + 14 + R() * 24), x0 = at(u, y0), x1 = at(u, y1);
    if (x1 < -20 || x0 > w + 20) continue;
    const under = Math.min(...lamps.map((l) => Math.abs(x0 - l.x))), warm = Math.exp(-(under * under) / (95 * 95)) * (0.5 + 0.5 * R()), tone = (hash('board', b) % 100) / 100;
    const ink = warm > 0.58 ? WOOD.lit : warm > 0.3 || tone > 0.72 ? WOOD.light : tone < 0.16 ? WOOD.dark : WOOD.base;
    dash(P, [[x0, y0], [(x0 + x1) / 2, (y0 + y1) / 2], [x1, y1]], lerp(5.6, 8.6, (y0 - floor) / (h - floor)), pick(ink, R), pick(warm > 0.3 ? WOOD.lit : WOOD.light, R), R, { h: 138 + R() * 34, mix: 0.42 });
  }
  for (let b = -Math.round(boards * 0.6); b < boards * 1.6; b++) { const R = rng(hash('seam', b)), u = b * 34; dash(P, [[at(u, floor + 3), floor + 3], [at(u, (floor + h) / 2), (floor + h) / 2], [at(u, h + 3), h + 3]], 1.7, pick(WOOD.dark, R), hx('#2c2230'), R, { h: 70, nb: 2, ridge: false }); }

  if (chair != null) paintChair(P, chair, floor + 40);
  for (const l of lamps) paintLamp(P, l);
}

/** A lamp on its cord, with rings of light around it as the stars of the home page have them. */
function paintLamp(P, { x, y }) {
  RINGS.forEach((inks, ring) => {
    const r = 19 + ring * 9.6, n = Math.round((TAU * r) / 13);
    for (let k = 0; k < n; k++) {
      const R = rng(hash('halo', x | 0, ring, k));
      if (ring > 2 && R() < 0.24 + (ring - 3) * 0.2) continue;                        // it frays towards the dark
      const from = ((k + R() * 0.4) / n) * TAU + ring * 0.7, reach = Math.min(1.1, 9.5 / r);
      dash(P, arcPts(x, y, r * (1 + (R() - 0.5) * 0.07), from, from + reach, 4), lerp(4.6, 6, R()), pick(inks, R), pick(ring < 3 ? SKY.white : SKY.light, R), R, { h: 160, nb: 3, mix: 0.4 });
    }
  });
  const R = rng(hash('cord', x | 0));
  dash(P, [[x, -6], [x + 0.8, y / 2], [x, y - 13]], 2.4, hx('#2b2a35'), hx('#6b5a48'), R, { h: 190, nb: 2, ridge: false });
  // a shade like a small hat, and the flame under it
  fillPoly(P, [[x - 4, y - 14], [x + 4, y - 14], [x + 14, y - 3], [x - 14, y - 3]], hx('#3d6a58'), 180);
  for (let k = 0; k < 6; k++) dash(P, [[x - 3 + k * 1.2, y - 13], [x - 11.5 + k * 4.6, y - 4]], 3.2, pick(pal(['#4f8268', '#3d6a58', '#6a9a76']), R), hx('#c4d49a'), R, { h: 195, nb: 2 });
  fillCircle(P, x, y + 1, 8.6, hx('#fff6cf'), 215);
  for (let k = 0; k < 4; k++) dash(P, [[x - 5, y - 2 + k * 2.4], [x + 5, y - 1 + k * 2.4]], 4, pick(pal(['#fffbe8', '#fdf2b4', '#fbe88e']), R), hx('#ffffff'), R, { h: 220, nb: 3, ridge: false });
}

/** A plain straw chair, seen a little from the side. x: its middle, y: where it stands */
function paintChair(P, x, y) {
  const wood = pal(['#e2b04a', '#d59b3a', '#edc469', '#c98c34']), deep = pal(['#8a5a26', '#a06c2c']), straw = pal(['#f0d27a', '#e6bf5c', '#f6e09a', '#d8ac4c']);
  const beam = (pts, size, key) => { const R = rng(hash('chair', key)), own = smoothPath(pts, 3); dash(P, own.map(([a, b]) => [a + size * 0.32, b + 1]), size * 1.08, pick(deep, R), hx('#5a3a2a'), R, { h: 150, nb: 2, ridge: false }); dash(P, own, size, pick(wood, R), pick(straw, R), R, { h: 195, nb: 4, mix: 0.6 }); };
  const S = 1.16, p = (dx, dy) => [x + dx * S, y + dy * S];
  // its shadow on the boards
  for (let k = 0; k < 26; k++) { const R = rng(hash('chair-shadow', k)), u = R(), a = lerp(-34, 62, u), b = lerp(-7, 8, R()) - u * 5; dash(P, [p(a - 9, b), p(a + 9, b - 1.5)], 4.6, pick(pal(['#4a2f2b', '#3c2a30', '#553a34']), R), hx('#2c2230'), R, { h: 95, nb: 2 }); }
  beam([p(-19, -104), p(-18, -56), p(-21, -10)], 6, 'back-left');
  beam([p(21, -108), p(20, -58), p(19, -14)], 6, 'back-right');
  for (const [i, dy] of [-97, -82, -67].entries()) beam([p(-18, dy), p(1, dy - 3.5), p(20, dy - 3)], 6, `slat${i}`);
  beam([p(-20, -30), p(18, -34)], 4, 'rung-back');
  // the seat, woven from its middle
  const seat = [p(-20, -52), p(21, -55), p(31, -40), p(-28, -36)];
  fillPoly(P, seat, hx('#d8ac4c'), 150);
  for (let k = 0; k < 40; k++) { const R = rng(hash('seat', k)), u = R(), v = R(), a = lerp(lerp(-20, 21, u), lerp(-28, 31, u), v), b = lerp(lerp(-52, -55, u), lerp(-36, -40, u), v), flat = Math.abs(u - 0.5) < Math.abs(v - 0.5); dash(P, flat ? [p(a - 5, b), p(a + 5, b - 0.4)] : [p(a + 1.5, b - 4), p(a - 1.5, b + 4)], 3, pick(straw, R), hx('#fff0b0'), R, { h: 185, nb: 2 }); }
  beam([p(-28, -36), p(2, -38), p(31, -40)], 5, 'edge');
  beam([p(-27, -35), p(-28, -16), p(-31, 6)], 6.5, 'front-left');
  beam([p(30, -39), p(30, -20), p(32, 1)], 6.5, 'front-right');
  beam([p(-29, -17), p(31, -21)], 4.4, 'rung-front');
}

// ------------------------------------------------------------------ frames
const FRAMES = {
  gold: { base: ['#c9973a', '#b98530', '#d8a94a'], light: ['#f0d27a', '#f6e09a', '#e6bf5c'], dark: ['#6f4a1e', '#7f5824'] },
  walnut: { base: ['#6d4630', '#7c5236', '#5f3c2b'], light: ['#b07f52', '#c4946a', '#9a6c46'], dark: ['#33232a', '#3f2a2a'] },
  green: { base: ['#3f6f62', '#4b7d6b', '#365f58'], light: ['#a8c9a0', '#8fb894', '#c4d4a0'], dark: ['#17323a', '#1e3d40'] },
  cream: { base: ['#d8cba4', '#c9ba90', '#e2d7b4'], light: ['#fbf4dc', '#f4ecc8', '#fffbe8'], dark: ['#8a7a58', '#776848'] },
};
export const FRAME_STYLES = Object.keys(FRAMES);
/** Room around a frame, for its shadow and the cord it hangs from. In units. */
export const FRAME_ROOM = { side: 12, top: 38, bottom: 18 };

/**
 * A frame around an opening of w × h that starts at 0, 0: b wide, hung from a nail above its middle. short: hung from
 * the one above instead · loose: there is no painted wall behind it to throw a shadow on
 */
export function paintFrame(P, { w, h, b, style, seed, short, loose }) {
  const inks = Object.fromEntries(Object.entries(FRAMES[style]).map(([k, v]) => [k, pal(v)])), R0 = rng(hash(seed, 'frame'));
  // the shadow it throws: to the right and down, the lamps are to the left as often as not
  if (!loose) for (let k = 0; k < (w + h) / 5; k++) { const R = rng(hash(seed, 'shade', k)), side = R() < 0.55, u = R(); const [x, y] = side ? [w + b + 3 + R() * 4, lerp(4, h + b + 4, u)] : [lerp(-2, w + b + 5, u), h + b + 4 + R() * 6]; dash(P, side ? [[x, y - 9], [x, y + 9]] : [[x - 9, y], [x + 9, y]], 5, hx('#0d1636'), hx('#142a4f'), R, { h: 90, nb: 2, alpha: 0.5 }); }
  const top = short ? -b - 26 : -b - 32;
  if (short) for (const x of [w * 0.2, w * 0.8]) dash(P, [[x, -b - 26], [x, -b + 1]], 1.6, hx('#cdbb8a'), hx('#8a7a58'), R0, { h: 190, nb: 2, ridge: false });
  else { for (const x of [w * 0.16, w * 0.84]) dash(P, [[w / 2, top], [(w / 2 + x) / 2, (top - b) / 2 + 1], [x, -b + 1]], 1.6, hx('#cdbb8a'), hx('#8a7a58'), R0, { h: 190, nb: 2, ridge: false }); fillCircle(P, w / 2, top, 2.6, hx('#e6d9ae'), 220); }

  fillPoly(P, [[-b, -b], [w + b, -b], [w + b, h + b], [-b, h + b]], inks.dark[0], 110);
  // from the outside in: a dark edge, a broad moulding, and the bright lip next to the picture
  const bands = [[0.1, 'dark', 0.24], [0.36, 'base', 0.34], [0.6, 'base', 0.34], [0.86, 'light', 0.24]];
  const sides = [{ a: [-b, -b], z: [w + b, -b], in: [0, 1], lit: 0.25 }, { a: [w + b, -b], z: [w + b, h + b], in: [-1, 0], lit: -0.2 }, { a: [w + b, h + b], z: [-b, h + b], in: [0, -1], lit: -0.25 }, { a: [-b, h + b], z: [-b, -b], in: [1, 0], lit: 0.2 }];
  for (const [depth, tone, share] of bands) for (const [s, side] of sides.entries()) {
    const long = Math.hypot(side.z[0] - side.a[0], side.z[1] - side.a[1]), dir = [(side.z[0] - side.a[0]) / long, (side.z[1] - side.a[1]) / long], off = depth * b;
    for (let at = off; at < long - off;) {
      const R = rng(hash(seed, s, depth, at | 0)), L = Math.min(long - off - at, lerp(12, 26, R())), light = R() + side.lit;
      const from = [side.a[0] + dir[0] * at + side.in[0] * off, side.a[1] + dir[1] * at + side.in[1] * off], to = [from[0] + dir[0] * L, from[1] + dir[1] * L];
      const own = tone === 'base' ? (light > 0.92 ? 'light' : light < 0.05 ? 'dark' : 'base') : tone;
      if (L > 2) dash(P, [from, [(from[0] + to[0]) / 2, (from[1] + to[1]) / 2], to], b * share * 1.25, pick(inks[own], R), pick(inks.light, R), R, { h: tone === 'dark' ? 120 : tone === 'light' ? 175 : 200, nb: 3, mix: 0.5 });
      at += Math.max(6, L * 0.9);
    }
  }
  // leaves at the corners
  if (style === 'gold') for (const [cx, cy, sx, sy] of [[-b, -b, 1, 1], [w + b, -b, -1, 1], [w + b, h + b, -1, -1], [-b, h + b, 1, -1]]) for (let k = 0; k < 5; k++) {
    const R = rng(hash(seed, 'leaf', cx | 0, cy | 0, k)), a = (k / 4) * (Math.PI / 2), l = b * 1.15;
    dash(P, [[cx + sx * b * 0.18, cy + sy * b * 0.18], [cx + sx * (b * 0.18 + Math.cos(a) * l * 0.6), cy + sy * (b * 0.18 + Math.sin(a) * l * 0.6)], [cx + sx * (b * 0.18 + Math.cos(a) * l), cy + sy * (b * 0.18 + Math.sin(a) * l * 0.9)]], b * 0.24, pick(k % 2 ? inks.base : inks.light, R), pick(inks.light, R), R, { h: 215, nb: 2 });
  }
  // the opening is cut out, so that the picture can be seen in it
  P.c.save(); P.c.globalCompositeOperation = 'destination-out'; P.c.fillStyle = '#000'; P.c.fillRect(0, 0, w, h); P.c.restore();
}
