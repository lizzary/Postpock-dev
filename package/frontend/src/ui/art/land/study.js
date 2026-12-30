// Where the books of the primary database lie: a room full of books at night. Between its shelves one looks at a tall window with the moon in it,
// and in front of that is a desk with a candle. Painted with the brush and the blues of the Starry Night. The library of the favorites page has the
// same walls, window and light (hall.js).
import { TAU, arcPts, clamp, dash, fillPoly, hash, hx, lerp, mixC, pal, pick, rng, smoothPath, vnoise } from '../starry/engine.js';
import { SKY } from '../starry/paint.js';

const GLOW = pal(['#f8f2c8', '#f4ecb0', '#fbf6dc']), WARM = hx('#f0b45c'), COOL = hx('#86b2cf'), DARK = hx('#10132c');
const WALL = pal(['#1b2550', '#202c5c', '#18204a', '#253468']), POSTS = { dark: pal(['#251d33', '#2e2234', '#221b30']), base: pal(['#4a2f36', '#553636', '#432b35']), light: pal(['#8a5a3c', '#7c4d38', '#966443']) };
const DESK = { dark: pal(['#3a2630', '#4a2f2f', '#33222f']), base: pal(['#6f4430', '#7c4d33', '#643d30', '#85583a']), light: pal(['#a8744a', '#b98452', '#9a6742']), lit: pal(['#d8a656', '#e0b468', '#c99250']) };
/** The books of the room. They are in the dark: none of them is as bright as those on the desk, which are the ones that mean something. */
const BACKS = pal(['#5e2d3c', '#6d3541', '#4a2745', '#233c68', '#2c4c7c', '#1f3358', '#25493f', '#33594b', '#1f3d44', '#6b5030', '#7f6138', '#40335f', '#51406f', '#5b3a33']);
const BARS = pal(['#3f5679', '#4a6388', '#364c6e']), BRASS = { dark: pal(['#6b4a1e', '#5a3c1c']), base: pal(['#b8862f', '#c9962f', '#a87828']), light: pal(['#f3d675', '#f7e29a']) };
const RINGS = [pal(['#fbe88e', '#f6da66', '#fdf2b4']), pal(['#f1d35a', '#e9c64c', '#f6e27a']), pal(['#e2a845', '#d79a42', '#ecbc60']), pal(['#b9783c', '#c98a48', '#a86a3a'])];

const MOON = { body: pal(['#fbe88e', '#f6da66', '#f1d35a', '#eec958']), edge: pal(['#d5a23c', '#c9942f', '#dfb04c']), white: pal(['#fdf6d8', '#fff9e4']), rings: [pal(['#f4e9a4', '#e9e39a', '#f6e27a']), pal(['#c4d49a', '#b8d4b0', '#d9dd96']), pal(['#7fb0c4', '#93bdb4', '#6fa3b8'])] };

const span = (n, f) => Array.from({ length: n + 1 }, (_, i) => f(i / n));
/** Places for strokes, each a little out of line, in the order they are put on. */
export function scatter(key, dx, dy, x0, y0, x1, y1) {
  const out = [];
  for (let j = -1; y0 + j * dy < y1 + dy; j++) for (let i = -1; x0 + i * dx < x1 + dx; i++) { const R = rng(hash(key, i, j)); out.push({ order: R(), x: x0 + (i + R()) * dx, y: y0 + (j + R()) * dy, R }); }
  return out.sort((a, b) => a.order - b.order);
}

/** Where everything is in a room that is w wide, and whose desk begins at `edge`. */
function roomOf(w, edge) {
  // the window is as large as the walls leave it; in a low and wide picture, on a phone, there is only the height to go by
  const vx = 0.605 * w, half = w > 1.6 * edge ? 0.31 * edge : Math.min(0.2 * w, 0.24 * edge), sill = 0.8 * edge, top = Math.max(0.03 * edge, sill - half * 4.1);
  return {
    // everything runs to a point at eye level; `far`: how small it is at the end of the room. The walls, the ceiling and the floor are given as they are close to us
    vx, vy: 0.5 * edge, far: 0.42, left: vx - 0.72 * w, right: vx + 0.57 * w, top: -0.75 * edge, floor: 1.72 * edge,
    rows: 8, thick: 0.047 * clamp(edge / 430, 0.45, 1.1),          // the shelves over each other, and how thick a book is
    window: { x: vx, half, top, sill, fine: clamp(half / 75, 0.5, 1) },      // fine: how much smaller the strokes are in a small one
    moon: { x: vx + half * 0.5, y: top + half * 0.72, r: half * 0.31 },
    stars: [[-0.52, 1.24, 0.12], [0.62, 2.42, 0.1], [-0.3, 2.3, 0.08]].map(([x, y, r]) => ({ x: vx + half * x, y: top + half * y, r: half * r })),
  };
}

/**
 * Paint the room, w × h, with the desk from `edge` down. pile: { x, y, w }: what is going to lie on it, and needs its light ·
 * candle: { x, y, tall }: where it stands and how high its flame is, or null
 */
export function paintStudy(P, { w, h, edge, pile, candle }) {
  const room = roomOf(w, edge), { x, half, sill } = room.window, flame = candle && { x: candle.x, y: candle.y - candle.tall };
  const light = {
    /** How much of the candle falls on a place, and how much of the night outside. */
    warm: (px, py) => (flame ? Math.exp(-((px - flame.x) ** 2 + (py - flame.y) ** 2) / 118 ** 2) : 0),
    cool: (px, py) => Math.exp(-(((px - x) / (2 * half)) ** 2) * 1.7) * clamp((sill + 80 - py) / 160),
  };
  P.c.fillStyle = '#141838'; P.c.fillRect(0, 0, w, h);
  P.h.fillStyle = '#505050'; P.h.fillRect(0, 0, w, h);
  paintEnd(P, room, edge, light);
  paintShelves(P, room, w, edge, light);
  paintDesk(P, { w, h, edge, light, pool: flame ? { x: flame.x, y: candle.y, wide: pile.w * 1.05, most: 1.25 } : { x: pile.x, y: pile.y, wide: pile.w * 0.9, most: 1.1 }, deep: pile.w * 0.3 });
  if (candle) paintCandle(P, candle);
}

// ------------------------------------------------------------------ the wall at the end, and its window
export function paintEnd(P, room, edge, light) {
  const { vx, far, left, right, moon, window: { x: mid, half, top, sill, fine } } = room, to = vx + (right - vx) * far;
  for (const { x, y, R } of scatter('end', 7.5, 9, vx + (left - vx) * far, 0, to, edge)) dash(P, [[x + (R() - 0.5) * 2, y - 8], [x, y], [x + (R() - 0.5) * 2, y + 8]], lerp(4.6, 6.6, R()), mixC(pick(WALL, R), COOL, 0.16 * light.cool(x, y) * R()), pick(SKY.mid, R), R, { h: 125 + R() * 20, mix: 0.25 });
  const arch = (wider) => [[mid - half - wider, sill], ...arcPts(mid, top + half, half + wider, Math.PI, TAU, 22), [mid + half + wider, sill]];
  // the night is only painted within the frame
  for (const c of [P.c, P.h]) { c.save(); c.beginPath(); for (const [x, y] of arch(0)) c.lineTo(x, y); c.closePath(); c.clip(); }
  paintNight(P, room);
  paintMoon(P, moon);
  paintHill(P, room);
  for (const c of [P.c, P.h]) c.restore();

  /** A bar of wood, with its shadow to the lower right. */
  const bar = (key, points, size) => {
    for (const [off, inks, over, thick, h] of [[size * 0.42, [DARK], [DARK], size, 110], [0, BARS, SKY.light, size * 0.9, 190]]) for (let i = 0; i < points.length - 1; i += 2) {
      const R = rng(hash(key, off, i));
      dash(P, points.slice(i, i + 3).map(([x, y]) => [x + off, y + off]), thick * lerp(0.9, 1.1, R()), pick(inks, R), pick(over, R), R, { h, nb: 3, mix: 0.4, ridge: false });
    }
  };
  const spring = top + half, step = (sill - spring) / 2;
  bar('upright', span(12, (t) => [mid, lerp(top, sill, t)]), 4.2 * fine);
  for (const y of [spring, spring + step]) bar('across' + (y - spring), span(8, (t) => [lerp(mid - half, mid + half, t), y]), 3.6 * fine);
  bar('frame', arch(2.4 * fine), 6.4 * fine);
  bar('sill', span(8, (t) => [mid + lerp(-1, 1, t) * (half + 9 * fine), sill + 3 * fine]), 7.4 * fine);
}

/** The sky behind the window. Its strokes follow the wind, and turn around whatever shines. */
function paintNight(P, { moon, stars, window: { x: mid, half, top, sill, fine } }) {
  const g = P.c.createLinearGradient(0, top, 0, sill), lights = [{ ...moon, r: moon.r * 1.7 }, ...stars];
  for (const [at, ink] of [[0, '#16245c'], [0.55, '#24428a'], [1, '#4a78a6']]) g.addColorStop(at, ink);
  P.c.fillStyle = g; P.c.fillRect(mid - half, top, 2 * half, sill - top);
  for (const { x, y, R } of scatter('sky', 7 * fine, 7 * fine, mid - half, top, mid + half, sill)) {
    const near = lights.reduce((best, l) => { const d = Math.hypot(x - l.x, y - l.y) / l.r; return d < best.d ? { d, l } : best; }, { d: Infinity }), turn = clamp(1.6 - near.d * 0.42), glow = Math.exp(-((near.d / 2.3) ** 2));
    const wind = 0.5 * Math.sin(x / 40 + y / 60) + 0.25 * Math.sin(y / 26 - x / 80), around = Math.atan2(y - near.l.y, x - near.l.x) + Math.PI / 2, flip = Math.cos(wind - around) < 0 ? -1 : 1;
    const dx = lerp(Math.cos(wind), Math.cos(around) * flip, turn), dy = lerp(Math.sin(wind), Math.sin(around) * flip, turn), l = Math.hypot(dx, dy) || 1, long = lerp(5, 10, R()) * (1 - 0.3 * turn) * fine, a = (dx / l) * long, b = (dy / l) * long;
    const tone = ((y - top) / (sill - top)) * 0.6 + glow * 0.8 + (R() - 0.5) * 0.4 + (vnoise(x / 60, y / 26, 7) - 0.5) * 0.6 + 0.08;
    dash(P, [[x - a, y - b], [x, y], [x + a, y + b]], lerp(4, 6, R()) * fine, pick(tone > 0.9 ? SKY.light : tone > 0.58 ? SKY.low : tone > 0.26 ? SKY.mid : SKY.deep, R), pick(tone > 0.7 ? SKY.light : tone > 0.35 ? SKY.low : SKY.mid, R), R, { h: 128 + R() * 40, mix: 0.4 });
  }
  for (const [nr, { x, y, r }] of stars.entries()) for (let k = 3; k >= 0; k--) {
    const d = r * (0.24 + k * 0.36), n = Math.max(4, Math.round((TAU * d) / (7 * fine)));
    for (let i = 0; i < n; i++) {
      const R = rng(hash('star', nr, k, i)), a = ((i + R() * 0.4) / n) * TAU + k;
      if (k === 3 && R() < 0.3) continue;
      dash(P, arcPts(x, y, d, a, a + Math.min(1.3, (6 * fine) / d), 3), (k ? 3 : 4.4) * fine, pick(k > 1 ? SKY.light : GLOW, R), pick(GLOW, R), R, { h: 165, nb: 3 });
    }
  }
}

/** The moon of the mark: a crescent that is open to the upper right, with rings of its light around it. */
function paintMoon(P, { x, y, r }) {
  MOON.rings.forEach((inks, ring) => {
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
    dash(P, pts, lerp(3, 5.2, R()) * Math.min(1, r / 44), pick(t > 0.7 && R() < 0.5 ? MOON.edge : MOON.body, R), pick(MOON.white, R), R, { h: 180, nb: 3, mix: 0.5 });
  }
}

/** What is outside under the sky: hills, a village where a few are still awake, and a cypress. */
function paintHill(P, { window: { x: mid, half, top, sill, fine } }) {
  const x0 = mid - half, x1 = mid + half, high = sill - top;
  for (const [up, phase, ink, light] of [[0.2, 1.5, hx('#2f5a86'), hx('#7aa6c4')], [0.12, 5.4, hx('#1f4050'), hx('#5a8a8a')]]) {
    const line = (x) => sill - high * (up + 0.035 * Math.sin((x - x0) / (half * 0.42) + phase));
    fillPoly(P, [[x0, sill], ...span(12, (t) => [lerp(x0, x1, t), line(lerp(x0, x1, t))]), [x1, sill]], ink, 100);
    for (const { x, y, R } of scatter('hill' + up, 7 * fine, 5 * fine, x0, sill - high * (up + 0.05), x1, sill)) {
      const deep = y - line(x), a = 6 * fine, b = a * (line(x + 3) - line(x - 3)) / 6;
      if (deep > 0) dash(P, [[x - a, y - b], [x, y], [x + a, y + b]], lerp(3, 4.4, R()) * fine, mixC(ink, light, R() < 0.25 || deep < 4 ? 0.6 : R() * 0.2), light, R, { h: 140, nb: 3 });
    }
  }
  for (const [k, [x, up]] of [[0.62, 0.075], [0.78, 0.05], [1.3, 0.09], [1.52, 0.06], [1.7, 0.1]].entries()) { const R = rng(hash('awake', k)), px = x0 + half * x, py = sill - high * up; dash(P, [[px, py - 1.6 * fine], [px + 0.4, py + 1.6 * fine]], 2.6 * fine, pick(RINGS[0], R), GLOW[0], R, { h: 210, nb: 2 }); }
  // the cypress is a flame: broad low down, and it winds a little on its way up
  const tall = high * 0.5, broad = (up) => half * 0.17 * (up < 0.3 ? lerp(0.62, 1, up / 0.3) : Math.cos(((up - 0.3) / 0.7) * 1.5) ** 0.8), stem = (up) => x0 + half * (0.3 + 0.03 * Math.sin(up * 6));
  const flames = Array.from({ length: 90 }, (_, k) => { const R = rng(hash('cypress', k)); return { up: R() ** 1.15, side: (R() - 0.5) * 2, R }; }).sort((a, b) => a.up - b.up);
  for (const { up, side, R } of flames) {
    const x = stem(up) + side * broad(up), y = sill - up * tall, next = Math.min(1, up + 0.1);
    dash(P, [[x, y + 6 * fine], [x + Math.sin(up * 9 + side * 2) * 1.8 * fine, y - 1], [stem(next) + side * 0.8 * broad(next), y - 9 * fine]], lerp(2.4, 3.8, R()) * fine, pick(side < -0.2 ? pal(['#2c5444', '#3a6a4c', '#27493f']) : pal(['#132824', '#1b382e', '#0f2024', '#22443a']), R), hx('#5a8a5c'), R, { h: 150 + R() * 30, nb: 3, mix: 0.35 });
  }
}

// ------------------------------------------------------------------ the shelves along both walls
/** Of a room as roomOf gives it. set: which books are on them */
export function paintShelves(P, { vx, vy, far, left, right, top, floor, rows, thick, set = '' }, w, edge, light) {
  const row = (floor - top) / rows, py = (y, s) => vy + (y - vy) * s;
  for (const [side, wall, inward] of [['left', left, 1], ['right', right, -1]]) {
    // `s`: how large things are at a distance z along the wall: 1 close to us, `far` at its end. It starts where it comes into the picture
    const px = (s) => vx + (wall - vx) * s, sizeAt = (z) => 1 / (1 + z), from = Math.min(1, ((side === 'left' ? -14 : w + 14) - vx) / (wall - vx)), z0 = 1 / from - 1, z1 = 1 / far - 1;
    /** The colour of something there, in the light that reaches it. */
    const lit = (ink, x, y, much, some) => mixC(mixC(ink, WARM, light.warm(x, y) * much), COOL, light.cool(x, y) * some);
    fillPoly(P, [[px(from), py(top, from)], [px(far), py(top, far)], [px(far), py(floor, far)], [px(from), py(floor, from)]], hx('#1c1830'), 80);
    for (let r = 0; r < rows; r++) {
      const base = top + (r + 1) * row;
      if (py(base, from) < -10 && py(base, far) < -10) continue;
      paintRow(P, { key: `${set}${side}${r}`, base, row, thick, z0, z1, inward, px, py, sizeAt, edge, light });
      // the board they stand on
      for (let t = 0; t < 1;) {
        const R = rng(hash(side, 'board', r, t)), to = Math.min(1, t + lerp(0.1, 0.2, R())), s = (u) => sizeAt(lerp(z0, z1, u * (0.6 + 0.4 * u))), points = [t, (t + to) / 2, to].map((u) => [px(s(u)), py(base - row * 0.03, s(u))]), [x, y] = points[1];
        dash(P, points, row * 0.075 * s(t), lit(pick(POSTS.base, R), x, y, 0.6, 0.15), mixC(POSTS.light[0], WARM, light.warm(x, y)), R, { h: 175, nb: 3, mix: 0.5, ridge: false });
        dash(P, points.map(([a, b]) => [a, b + row * 0.06 * s(t)]), row * 0.045 * s(t), DARK, POSTS.dark[0], R, { h: 90, nb: 2, ridge: false });
        t = to;
      }
    }
    for (let z = z1; sizeAt(z) <= from + 0.02; z -= 0.3) {
      const s = sizeAt(z), x = px(s), y0 = Math.max(-8, py(top, s)), y1 = Math.min(edge + 8, py(floor, s)), n = Math.ceil((y1 - y0) / 40), off = inward * 5 * s;
      for (let i = 0; i < n; i++) {
        const R = rng(hash(side, 'post', Math.round(z * 100), i)), a = lerp(y0, y1, i / n), b = lerp(y0, y1, (i + 1.1) / n), m = (a + b) / 2;
        dash(P, [[x, a], [x + R() - 0.5, m], [x, b]], 10.5 * s, lit(pick(POSTS.base, R), x, m, 0.55, 0.18), mixC(POSTS.light[1], light.warm(x, m) > light.cool(x, m) ? WARM : COOL, 0.3), R, { h: 180, nb: 3, mix: 0.45, ridge: false });
        dash(P, [[x + off, a], [x + off, b]], 3 * s, DARK, POSTS.dark[1], R, { h: 100, nb: 2, ridge: false });
      }
    }
  }
}

/** The books on one shelf along a wall, from here to its end: the narrower the farther away. base: where they stand · row: the height of a shelf */
function paintRow(P, { key, base, row, thick, z0, z1, inward, px, py, sizeAt, edge, light }) {
  P.c.lineCap = P.h.lineCap = 'butt';                          // books have corners
  let gap = false;
  for (let z = z0, k = 0; z < z1; k++) {
    const R = rng(hash(key, k)), wide = thick * lerp(0.62, 1.35, R()), x1 = px(sizeAt(z)), x2 = px(sizeAt(z + wide)), s = sizeAt(z + wide / 2);
    z += wide;
    // one was taken out, and the next one leans over
    if (R() < 0.07) { z += wide * 0.8; gap = true; continue; }
    const size = Math.max(1.5, Math.abs(x2 - x1) * 1.06), x = (x1 + x2) / 2, foot = py(base - row * 0.085, s), head = py(base - row * lerp(0.62, 0.86, R()), s), lean = gap ? inward * (foot - head) * 0.14 : 0;
    gap = false;
    if (foot < -6 || head > edge + 20) continue;
    const warm = light.warm(x, (foot + head) / 2), cool = light.cool(x, foot) * clamp(1.15 - s), shine = warm > cool ? WARM : COOL;
    const own = mixC(mixC(mixC(pick(BACKS, R), DARK, 0.42 - 0.3 * warm - 0.12 * cool), WARM, warm * lerp(0.2, 0.5, R())), COOL, cool * 0.34 * R()), points = [[x - lean * 0.4, foot], [x, (foot + head) / 2], [x + lean * 0.6, head]];
    dash(P, points, size, own, mixC(own, shine, 0.45), R, { h: 135 + R() * 20, mix: 0.5, ridge: false });
    if (size < 4.4) continue;
    dash(P, points.map(([a, b]) => [a - inward * size * 0.3, b]), size * 0.3, mixC(own, shine, 0.3 + 0.35 * Math.max(warm, cool)), GLOW[0], R, { h: 175, nb: 2, mix: 0.2, ridge: false });
    if (R() < 0.62) for (const t of R() < 0.5 ? [0.16, 0.8] : [0.74, 0.84]) { const y = lerp(foot, head, t); dash(P, [[x - size * 0.36, y], [x + size * 0.36, y + inward * size * 0.05]], Math.max(1, size * 0.17), mixC(BRASS.base[0], DARK, 0.45 - 0.45 * warm), GLOW[1], R, { h: 200, nb: 2, mix: 0.3, ridge: false }); }
  }
  P.c.lineCap = P.h.lineCap = 'round';
}

// ------------------------------------------------------------------ the desk
/** pool: { x, y, wide, most }: where the light falls on it · deep: how far towards us that reaches */
function paintDesk(P, { w, h, edge, light, pool, deep }) {
  fillPoly(P, [[-4, edge], [w + 4, edge], [w + 4, h + 4], [-4, h + 4]], DESK.dark[1], 90);
  for (const { x, y, R } of scatter('desk', 13, 7.4, 0, edge + 8, w, h)) {
    if (y < edge + 3) continue;
    const near = (y - edge) / (h - edge), warm = pool.most * Math.exp(-(((x - pool.x) / pool.wide) ** 2) - ((y - pool.y) / deep) ** 2) + (R() - 0.5) * 0.42 + (vnoise(x / 70, y / 7, 5) - 0.5) * 0.4 - 0.05;
    const long = lerp(10, 20, R()) * (1 + near * 0.6), tilt = (R() - 0.5) * 1.6;
    dash(P, [[x - long, y - tilt], [x, y], [x + long, y + tilt]], lerp(5, 7.6, R()) * (1 + near * 0.25), pick(warm > 0.82 ? DESK.lit : warm > 0.42 ? DESK.light : warm > -0.02 ? DESK.base : DESK.dark, R), pick(warm > 0.4 ? DESK.lit : DESK.light, R), R, { h: 130 + R() * 38, mix: 0.36 });
  }
  // its far edge catches the light, before a dark line
  for (const [off, size, height] of [[-1.6, 4.4, 110], [2.4, 3.6, 190]]) for (let x = -4; x < w;) {
    const R = rng(hash('edge', off, x | 0)), long = 20 + R() * 26, y = edge + off;
    dash(P, [[x, y + R() - 0.5], [x + long / 2, y + (R() - 0.5) * 1.4], [x + long, y + R() - 0.5]], size, off < 0 ? DARK : mixC(pick(DESK.light, R), WARM, 0.2 + 0.7 * light.warm(x, edge)), off < 0 ? SKY.deep[0] : pick(GLOW, R), R, { h: height, nb: 3, mix: 0.3, ridge: false });
    x += long * 0.88;
  }
}

/** A candle on its brass plate, with its light around it. x, y: where it stands · tall: how high its flame is over that */
export function paintCandle(P, { x, y, tall }) {
  const top = y - tall, k = clamp(tall / 84, 0.5, 1.2), far = 74 * k, wash = P.c.createRadialGradient(x, top, 4 * k, x, top, far);
  for (const [at, alpha] of [[0, 0.6], [0.3, 0.34], [0.65, 0.12], [1, 0]]) wash.addColorStop(at, `rgba(246, 190, 92, ${alpha})`);
  P.c.save(); P.c.globalCompositeOperation = 'screen'; P.c.fillStyle = wash; P.c.fillRect(x - far, top - far, 2 * far, 2 * far); P.c.restore();
  RINGS.forEach((inks, ring) => {
    const r = (14 + ring * 8.6) * k, n = Math.round((TAU * r) / (11 * k));
    for (let i = 0; i < n; i++) {
      const R = rng(hash('halo', ring, i)), frays = R() < 0.05 + ring * 0.16, a = ((i + R() * 0.4) / n) * TAU + ring * 0.7;
      if (!frays && Math.sin(a) * r < tall - 6 * k) dash(P, arcPts(x, top, r * (1 + (R() - 0.5) * 0.07), a, a + Math.min(1.2, (10.5 * k) / r), 4), lerp(3.6, 5.2, R()) * k, pick(inks, R), pick(ring < 2 ? GLOW : RINGS[1], R), R, { h: 160, nb: 3, mix: 0.4 });
    }
  });

  const oval = (rx, ry, up, a0 = 0, a1 = TAU, n = 18) => span(n, (t) => { const a = lerp(a0, a1, t); return [x + Math.cos(a) * rx * k, y - up * k + Math.sin(a) * ry * k]; });
  for (let i = 0; i < 12; i++) { const R = rng(hash('under', i)), a = R() * TAU, dx = Math.cos(a) * 9 * k, dy = Math.sin(a) * 3 * k; dash(P, [[x - 14 * k + dx, y + 4 * k + dy], [x + 10 * k + dx, y + 5 * k + dy]], 4 * k, pick(DESK.dark, R), DARK, R, { h: 95, nb: 2 }); }
  fillPoly(P, oval(19, 6.4, 0), BRASS.dark[0], 130);
  for (let i = 0; i < 16; i++) { const R = rng(hash('plate', i)), a = (i / 16) * TAU; dash(P, oval(14 * lerp(0.4, 1, R()), 4.6, 0, a, a + 0.7, 3), 3.2 * k, pick(Math.cos(a + 2.4) > 0.1 ? BRASS.light : BRASS.base, R), pick(BRASS.light, R), R, { h: 170, nb: 3 }); }
  for (let i = 0; i < 10; i++) { const R = rng(hash('rim', i)), a = (i / 10) * TAU; dash(P, oval(18.6, 6.2, 1, a, a + 0.75, 4), 2.2 * k, pick(BRASS.light, R), GLOW[0], R, { h: 205, nb: 2, ridge: false }); }
  dash(P, arcPts(x + 22 * k, y - k, 5.4 * k, -2.6, 2.6, 9), 2.6 * k, BRASS.base[0], BRASS.light[0], rng('handle'), { h: 200, nb: 2, ridge: false });
  for (let i = 0; i < 6; i++) { const R = rng(hash('holder', i)), t = (i + 0.5) / 6, dx = lerp(-7, 7, t) * k; dash(P, [[x + dx, y - k], [x + dx * 0.9, y - 11 * k]], 3.2 * k, pick(t < 0.4 ? BRASS.light : t > 0.75 ? BRASS.dark : BRASS.base, R), pick(BRASS.light, R), R, { h: 185, nb: 2, ridge: false }); }

  // the wax is lightest where the flame shines through it
  const body = 5.6 * k, from = y - 10 * k, to = top + 13 * k;
  fillPoly(P, [[x - body, from], [x - body, to], [x + body, to + 2 * k], [x + body, from]], hx('#dcc088'), 160);
  for (let i = 0; i < 12; i++) { const R = rng(hash('wax', i)), t = R(), dx = lerp(-body, body, t) * 0.8, y0 = lerp(from, to + 12 * k, R()); dash(P, [[x + dx, y0], [x + dx, Math.max(to + 1, y0 - lerp(10, 22, R()) * k)]], 3 * k, t > 0.72 ? hx('#c8a468') : pick(pal(['#f6e6b8', '#f0dca4', '#fbf0cc']), R), hx('#fff8e0'), R, { h: 175, nb: 3 }); }
  dash(P, [[x, to + 1], [x + 0.6 * k, top + 7 * k]], 1.6 * k, hx('#3a2a2a'), hx('#6b4a2a'), rng('wick'), { h: 190, nb: 2, ridge: false });
  const flame = (s, low) => smoothPath([[0, -13], [4.4, 0], [2.6, 7], [0, 8.6], [-2.8, 7], [-4, 0], [0, -13]].map(([dx, dy]) => [x + dx * k * s, top + (dy * s + low) * k]), 4);
  fillPoly(P, flame(1.15, 0), hx('#f2b43c'), 200);
  fillPoly(P, flame(0.8, 1.5), hx('#fdec9a'), 215);
  const R = rng('flame');
  for (const [points, size, ink, over] of [[[[-1.6, 5], [-0.6, -2], [0.4, -10]], 3, '#fff6cf', '#ffffff'], [[[2.4, 5], [2.2, -2], [0.8, -9]], 2, '#f6cf5c', '#fff0b0']]) dash(P, points.map(([dx, dy]) => [x + dx * k, top + dy * k]), size * k, hx(ink), hx(over), R, { h: 220, nb: 2, ridge: false });
}
