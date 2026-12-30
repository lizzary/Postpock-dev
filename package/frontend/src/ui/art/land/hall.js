// The library at the top of the favorites page, at night: shelves run to a tall window with the moon in it, and before them is a long desk with a row of
// books on it. What was kept looks out from behind those, so they are a picture of their own (see Hall.jsx). The walls, the window and the candle are
// those of the room the primary database is in (study.js).
import { clamp, dash, fillPoly, hash, hx, lerp, mixC, pal, pick, rng, vnoise } from '../starry/engine.js';
import { SKY } from '../starry/paint.js';
import { paintCandle, paintEnd, paintShelves, scatter } from './study.js';

const NIGHT = hx('#10132c'), SHADE = hx('#1c1531'), WARM = hx('#f6c069'), COOL = hx('#86b2cf'), PALE = hx('#fff0cf');
const GOLD = { dark: hx('#7c5520'), base: pal(['#d5a23c', '#c9942f', '#dfb04c']), light: hx('#f3d675') };
const WOOD = { base: pal(['#4a2f36', '#553636', '#432b35']), light: pal(['#8a5a3c', '#7c4d38', '#966443']) };
const DESK = { dark: pal(['#2e2032', '#38262f', '#2a1d30']), base: pal(['#5c3a30', '#6f4430', '#533530', '#7c4d33']), light: pal(['#a8744a', '#b98452', '#9a6742']), lit: pal(['#d8a656', '#e0b468', '#c99250']) };
const span = (n, f) => Array.from({ length: n + 1 }, (_, i) => f(i / n));
/** A line through some points, drawn in several goes of so many of them. */
function line(P, key, points, size, ink, over, h, go = 3) {
  for (let i = 0; i < points.length - 1; i += go) { const R = rng(hash(key, i)); dash(P, points.slice(i, i + go + 1), size * lerp(0.82, 1.18, R()), ink, over, R, { h, nb: 2, mix: 0.5, ridge: false }); }
}

// ------------------------------------------------------------------ the row of books: which ones, and where they stand
/** What they are bound in, and for each of these the one that looks well beside it. */
export const COVERS = ['#cf9a3c', '#a84a30', '#7c2c37', '#2f6a6d', '#c98b4e', '#38598a', '#8f3b30', '#dcc794', '#5d6f3d', '#b9772e', '#2d5546', '#6a4268', '#c47b62', '#2c4273'];
const BESIDE = [2, 5, 0, 9, 3, 12, 7, 11, 1, 10, 4, 0, 13, 8], BOUND = COVERS.map(hx);
const ROW = 11;                    // of all the rows that come out of this one looks best
const HEAP = 110, LOW = 72;        // units the pile at its end is wide, and on a phone
/**
 * The books on the desk. from: where they begin, or a little later · to: where the pile ends that is the last of them, with the candle on it · foot: how
 * high they stand · tall: the tallest · narrow: they come from outside the picture, and do not have to lean on each other at that end · reach: how far the candle shines
 * → { books: [{ nr, x, wide (the place it takes), thick, long, lean, bound, style }], pile: [{ nr, x, y, long, thick, bound, style }] from below, candle: { x, y, tall, reach } }
 */
export function layRow({ from, to, foot, tall, narrow, reach }) {
  const books = [], pile = [], heap = narrow ? LOW : HEAP, end = to - heap - 3;
  let x = from, bound = 6, set = { left: 0 };
  for (let nr = 0; ; nr++) {
    const R = rng(hash('row', ROW, nr));
    if (!set.left) {
      bound = R() < 0.6 ? BESIDE[bound] : Math.floor(R() * COVERS.length);
      // some belong together, and some are thin and plain
      const many = R() < 0.3 ? 2 + Math.floor(R() * 2) : 1, thin = R() < 0.28;
      set = { left: many, bound, style: thin ? 2 : Math.floor(R() * 5), thick: tall * (thin ? lerp(0.07, 0.11, R()) : many > 1 ? lerp(0.13, 0.17, R()) : lerp(0.13, 0.29, R())), long: tall * lerp(0.77, 1, R()) };
    }
    const { style, thick } = set, long = set.long * lerp(0.99, 1.01, R()), lean = !nr && !narrow ? -0.17 : nr % 13 === 9 ? 0.15 : 0;
    set = { ...set, left: lean ? 0 : set.left - 1 };
    const wide = thick * Math.cos(lean) + Math.abs(Math.sin(lean)) * long;
    if (x + wide > end) break;
    books.push({ nr, x, wide, thick, long, lean, bound: set.bound, style });
    x += wide + 0.4;
  }
  for (const v of books) v.x += end - x;                      // the last one stands against the pile
  let y = foot;
  for (const [nr, [own, style]] of [[6, 0], [0, 1], [3, 3]].slice(0, narrow ? 2 : 3).entries()) {
    const R = rng(hash('pile', nr)), long = heap * lerp(0.84, 1, 1 - nr * 0.32 + R() * 0.2), thick = tall * lerp(0.13, 0.19, R());
    pile.push({ nr, x: to - heap + (heap - long) * lerp(0.25, 0.75, R()), y, long, thick, bound: own, style });
    y -= thick + 0.6;
  }
  return { books, pile, candle: { x: to - heap / 2, y: y - 3, tall: narrow ? 50 : 66, reach } };
}
/** The corner a book stands on, whichever way it leans: its left one, x across and up from there. */
export const cornerOf = ({ x, thick, long, lean }, foot) => [x + Math.max(0, Math.sin(lean)) * long, foot - Math.max(0, -Math.sin(lean)) * thick];
/** How high the row is between two x: { low: up to there nothing is seen of what is behind it, high: and from there on everything }, from the desk. */
export function heightsOf({ books }, a, b) {
  const those = books.filter((v) => v.x + v.wide > a && v.x < b);
  return { low: Math.min(...those.map((v) => v.long * (v.lean ? 0.84 : 1))), high: Math.max(...those.map((v) => v.long)) };
}

// ------------------------------------------------------------------ and how they are painted
/**
 * The back of a book, larger and looser than those of the databases (books.js). at(u, v): a point of it, u from its foot to its head, v across ·
 * size: how broad the strokes are · lit(v): { warm, cool }: how much of the candle, and of the night outside, falls there (0–1)
 */
function paintBack(P, key, { at, long, thick, style, bound }, size, lit) {
  const own = BOUND[bound], dark = mixC(own, SHADE, 0.72), tone = (rng(hash(key, 'tone'))() - 0.5) * 0.14, light = own[0] + own[1] + own[2] > 520;
  /** A colour in the light there. by: how much lighter this stroke is than others */
  const inked = (ink, v, by = 0) => {
    const { warm, cool } = lit(v), t = clamp(0.2 + 0.62 * warm + 0.34 * cool + tone + by, 0, 1.15);
    const c = t < 0.62 ? mixC(mixC(ink, SHADE, 0.76), ink, t / 0.62) : mixC(ink, PALE, ((t - 0.62) / 0.55) * 0.34);
    return mixC(mixC(c, WARM, 0.22 * warm * warm), COOL, 0.34 * cool * (1 - clamp(warm)));
  };
  fillPoly(P, [...span(5, (v) => at(0, v)), ...span(5, (v) => at(1, 1 - v))], dark, 100);
  // long strokes from its foot to its head, and over them a few short ones in which the colour breaks
  const n = Math.max(2, Math.round(thick / (size * 1.05))), go = Math.max(2, Math.round(long / (size * 11))), strokes = [];
  for (let j = 0; j < n; j++) for (let i = 0; i < go; i++) { const R = rng(hash(key, 'body', j, i)); strokes.push({ order: R(), u: (i + 0.5 + (R() - 0.5) * 0.4) / go, v: (j + 0.5 + (R() - 0.5) * 0.5) / n, half: 0.62 / go, broad: (thick / n) * lerp(1.2, 1.55, R()), by: (R() - 0.5) * 0.1, nb: 4, R }); }
  strokes.sort((a, b) => a.order - b.order);
  for (let k = 0; k < (long * thick) / (size * size * 8); k++) { const R = rng(hash(key, 'short', k)); strokes.push({ v: R(), u: R(), half: (size * lerp(2, 4.4, R())) / long, broad: size * lerp(0.5, 0.95, R()), by: (R() - 0.48) * 0.3, nb: 2, tint: R(), R }); }
  for (const { u, v, half, broad, by, nb, tint, R } of strokes) {
    // with its round ends, and as broad as it is, it stays on the back
    const slant = (R() - 0.5) * 0.08, end = (broad * 0.42) / long, side = Math.min(0.5, (broad * 0.42) / thick), from = clamp(u - half, end, 1 - end), to = clamp(u + half, end, 1 - end), ink = inked(own, v, by);
    dash(P, span(3, (t) => at(lerp(from, to, t), clamp(v + slant * (t - 0.5), side, 1 - side))), broad, tint > 0.84 ? mixC(ink, BOUND[tint > 0.92 ? 1 : 5], 0.25) : ink, inked(own, v, by + 0.18), R, { h: 132 + R() * 22, nb, mix: 0.4, ridge: nb < 4 });
  }

  const across = (u, a = 0.04, b = 0.96) => span(4, (t) => at(u, lerp(a, b, t)));
  /** Something of gold, or a cord under the leather: its two halves are in different light. */
  const band = (u, broad, ink, over, h) => { for (const a of [0.03, 0.49]) { const { warm, cool } = lit(a + 0.25), dim = 1 - clamp(0.35 + warm * 0.8 + cool * 0.4); line(P, key + u + broad + a, across(u, a, a + 0.5), size * broad, mixC(ink, NIGHT, 0.62 * dim), mixC(over, NIGHT, 0.5 * dim), h, 4); } };
  const gilt = (u, broad = 0.4) => band(u, broad, pick(GOLD.base, rng(hash(key, u))), GOLD.light, 208);
  const cord = (u) => { band(u - (size * 0.7) / long, 0.6, dark, NIGHT, 85); band(u, 0.85, mixC(own, PALE, 0.16), mixC(own, PALE, 0.34), 200); };
  /** A field from one height to another, with something written on it. */
  const field = (a, b, ink, letters, lines = 2) => {
    const m = Math.max(2, Math.round((thick * 0.84) / size));
    P.c.lineCap = P.h.lineCap = 'butt';                        // it has corners
    for (let i = 0; i < m; i++) { const v = lerp(0.12, 0.88, (i + 0.5) / m); line(P, key + 'field' + a + i, [at(a, v), at((a + b) / 2, v), at(b, v)], size * 1.05, inked(ink, v), inked(ink, v, 0.2), 150); }
    P.c.lineCap = P.h.lineCap = 'round';
    const { warm, cool } = lit(0.5);
    if (thick > size * 3.4) for (let i = 0; i < lines; i++) { const half = lerp(0.2, 0.34, rng(hash(key, 'long', a, i))()); line(P, key + 'letters' + a + i, across(lerp(b, a, (i + 0.75) / (lines + 0.5)), 0.5 - half, 0.5 + half), size * 0.36, mixC(letters, NIGHT, 0.4 * (1 - clamp(warm + cool))), letters, 212, 4); }
  };
  if (style === 0) {
    for (const u of [0.13, 0.31, 0.49, 0.67, 0.85]) cord(u);
    field(0.7, 0.82, hx('#3a1c26'), GOLD.light);
    for (const u of [0.05, 0.95]) gilt(u);
  } else if (style === 1) {
    for (const u of [0.06, 0.1, 0.9, 0.94]) gilt(u, 0.34);
    field(0.62, 0.82, hx('#d9c894'), hx('#4a3a34'), 3);
  } else if (style === 2) {
    for (const [u, half] of [[0.84, 0.3], [0.78, 0.2], [0.14, 0.24]]) line(P, key + 'print' + u, across(u, 0.5 - half, 0.5 + half), size * 0.38, hx(light ? '#5a3a34' : '#d8c490'), light ? NIGHT : PALE, 170, 4);
  } else if (style === 3) {
    for (const u of [0.09, 0.27, 0.73, 0.91]) gilt(u, 0.46);
    if (thick > size * 3) for (const u of [0.18, 0.5, 0.82]) line(P, key + 'dot' + u, [at(u - (size * 0.45) / long, 0.5), at(u + (size * 0.45) / long, 0.5)], size * 0.8, GOLD.base[0], GOLD.light, 215);
  } else {
    field(0.72, 0.85, hx('#2a2440'), GOLD.light);
    field(0.12, 0.2, hx('#2a2440'), GOLD.light, 0);
    for (const u of [0.1, 0.22, 0.7, 0.87]) gilt(u, 0.36);
  }
}

/** The row of books, clear all around it. moon: { x }: where the window is · place: see layRow */
export function paintRow(P, { moon, place }) {
  const { books, pile, candle } = layRow(place), { foot, tall } = place, size = clamp(tall / 27, 2.6, 5.4);
  for (const v of books) if (v.lean) paintBehind(P, v, foot, tall);
  for (const v of books) {
    // the candle shines on their right side, and the moon on their left
    const x = v.x + v.wide / 2, near = 1.18 / (1 + 1.9 * ((candle.x - x) / candle.reach) ** 2), night = 0.8 * Math.exp(-(((x - moon.x) / (candle.reach * 1.7)) ** 2));
    paintBook(P, v, foot, tall, size, (a) => { const n = (a - 0.5) * 2.1; return { warm: near * clamp(0.42 + 0.55 * Math.sin(n) + 0.1 * Math.cos(n)), cool: night * clamp(0.36 - 0.62 * Math.sin(n)) }; });
  }
  for (const v of pile) paintFlat(P, v, size, v.nr === pile.length - 1);
  paintCandle(P, candle);
}

/** Where one leans there are others behind it, in the dark: nothing can be seen through the gap. */
function paintBehind(P, { nr, x: left, wide, long, lean }, foot, tall) {
  const right = left + wide + 1;
  if (lean < 0) { fillPoly(P, [[left + 2, foot], [right, foot], [right, foot - long]], SHADE, 70); return; }
  for (let x = left - 1, k = 0; x < right - 1; k++) {
    const R = rng(hash('behind', nr, k)), broad = Math.min(tall * lerp(0.08, 0.14, R()), right - x), high = long * lerp(0.84, 0.92, R()), own = mixC(BOUND[Math.floor(R() * BOUND.length)], SHADE, 0.72);
    fillPoly(P, [[x, foot], [x, foot - high], [x + broad, foot - high], [x + broad, foot]], own, 80);
    for (let i = 0; i < 7; i++) { const px = x + broad * lerp(0.15, 0.85, R()), y = foot - high * lerp(0.04, 0.72, R()); dash(P, [[px, y], [px, y - high * 0.26]], broad * 0.36, mixC(own, SHADE, R() * 0.5), mixC(own, COOL, 0.3), R, { h: 95, nb: 3, ridge: false }); }
    line(P, 'behind' + nr + k, [[x + broad * 0.1, foot - high * 0.82], [x + broad * 0.9, foot - high * 0.82]], 1.3, mixC(GOLD.dark, SHADE, 0.3), GOLD.dark, 120);
    x += broad;
  }
}

/** One that stands, upright or leaning on its neighbour. */
function paintBook(P, v, foot, tall, size, lit) {
  const { thick, long, lean } = v, key = 'row' + v.nr, own = BOUND[v.bound], c = Math.cos(lean), s = Math.sin(lean), [x0, y0] = cornerOf(v, foot);
  /** x across, up from its foot */
  const put = (x, up) => [x0 + x * c - up * s, y0 - x * s - up * c], at = (u, a) => put(a * thick, u * long - 0.09 * thick * (1 - (2 * a - 1) ** 2));
  // a little of its pages is seen from above, between the boards
  const deep = 0.042 * tall, top = (a, u) => put(a * thick, long + u * deep), { warm, cool } = lit(0.5), glow = clamp(0.16 + warm + cool * 0.4), paper = mixC(hx('#d8c08a'), SHADE, 0.72 - 0.6 * glow);
  fillPoly(P, [top(0, -0.6), top(1, -0.6), top(0.98, 1), top(0.02, 1)], mixC(own, NIGHT, 0.55), 95);
  line(P, key + 'pages', [top(0.12, 0.42), top(0.88, 0.42)], deep * 0.8, paper, mixC(paper, PALE, 0.4), 140);
  line(P, key + 'far', [top(0.06, 0.96), top(0.94, 0.96)], deep * 0.26, mixC(own, SHADE, 0.6), SHADE, 100);
  paintBack(P, key, { ...v, at }, size, lit);
  for (const [name, points, broad] of [['right', span(6, (u) => at(u, 1)), 0.34], ['left', span(6, (u) => at(u, 0)), 0.24], ['foot', span(3, (a) => at(0.004, a)), 0.5]]) line(P, key + name, points, size * broad, SHADE, NIGHT, 88);
  line(P, key + 'head', span(4, (a) => at(0.994, lerp(0.05, 0.95, a))), size * 0.5, mixC(mixC(own, PALE, 0.4), NIGHT, 0.5 - 0.4 * glow), WARM, 195, 4);
}

/** One of the pile, with its back to us. last: nothing lies on it but the candle, which shines on it */
function paintFlat(P, v, size, last) {
  const key = 'pile' + v.nr, own = BOUND[v.bound], deep = last ? 7 : 3, y = v.y - v.thick, end = v.x + v.long, at = (u, a) => [v.x + u * v.long, y + a * v.thick];
  fillPoly(P, [[v.x + 1, y + 1], [v.x + 6, y - deep], [end - 6, y - deep], [end - 1, y + 1]], mixC(own, WARM, 0.25), 150);
  for (let i = 0; i < (last ? 9 : 4); i++) { const R = rng(hash(key, 'top', i)), x = v.x + 9 + R() * (v.long - 36), up = y - deep * lerp(0.15, 0.7, R()); dash(P, [[x, up], [x + 18, up]], 3, mixC(own, WARM, 0.2 + R() * 0.3), PALE, R, { h: 150, nb: 3, ridge: false }); }
  paintBack(P, key, { ...v, at }, size, (a) => ({ warm: clamp(0.98 - 0.75 * a), cool: 0.1 }));
  for (const [name, points] of [['under', span(6, (u) => at(u, 1))], ['left', [at(0, 0), at(0, 1)]], ['right', [at(1, 0), at(1, 1)]]]) line(P, key + name, points, size * 0.42, SHADE, NIGHT, 88);
}

// ------------------------------------------------------------------ the hall behind them
const BACKS = pal(['#5e2d3c', '#6d3541', '#4a2745', '#233c68', '#2c4c7c', '#1f3358', '#25493f', '#33594b', '#1f3d44', '#6b5030', '#7f6138', '#40335f', '#51406f', '#5b3a33']);
const FAR = 0.34;                  // how small things are at its end

/**
 * Paint it, w × h, with the desk from `edge` down. moon: { x, half }: the middle of the window, and how far that goes to each side · open: { x, y, half }: a
 * book that was left open, or null · near: the wall on the right is so near that its shelves can be seen · row: { x0, x1, foot }: what is going to stand on the desk · candle: see layRow
 */
export function paintHall(P, { w, h, edge, moon: { x, half }, open, near, row, candle }) {
  const top = 0.075 * edge, sill = 0.76 * edge, room = {
    // the walls are given as they are where they leave the picture, see roomOf in study.js
    vx: x, vy: 0.52 * edge, far: FAR, left: -14, right: near ? w + 14 : x + (w + 4 - x) / FAR, top: -0.9 * edge, floor: 1.72 * edge, rows: 9, thick: 0.02, set: 'n',
    window: { x, half, top, sill, fine: clamp(half / 75, 0.5, 1) }, moon: { x: x + half * 0.42, y: top + half * 0.74, r: half * 0.33 },
    stars: [[-0.52, 1.24, 0.12], [0.62, 2.42, 0.1], [-0.3, 2.3, 0.08]].map(([a, b, r]) => ({ x: x + half * a, y: top + half * b, r: half * r })),
  };
  const light = {
    warm: (px, py) => Math.exp(-((px - candle.x) ** 2 + (py - candle.y + candle.tall) ** 2) / 170 ** 2),
    cool: (px, py) => Math.exp(-(((px - x) / (2 * half)) ** 2) * 1.7) * clamp((sill + 80 - py) / 160),
  };
  P.c.fillStyle = '#141838'; P.c.fillRect(0, 0, w, h);
  P.h.fillStyle = '#505050'; P.h.fillRect(0, 0, w, h);
  // the wall at the end is only seen around the window, the rest of it is full of books as well
  const gap = half + 14, high = ((room.floor - room.top) / room.rows) * FAR, base = room.vy + (room.floor - room.vy) * FAR - high * 0.03;
  paintEnd(P, { ...room, left: x - gap / FAR, right: x + gap / FAR }, edge, light);
  paintCase(P, { key: 'left', x0: x + (room.left - x) * FAR, x1: x - gap, y1: edge, high, base, light });
  paintCase(P, { key: 'right', x0: x + gap, x1: x + (room.right - x) * FAR, y1: edge, high, base, light });
  paintShelves(P, room, w, edge, light);
  if (open) paintLadder(P, { x: x - gap - 34, y0: edge + 4, y1: edge * 0.18, light });
  paintDesk(P, { w, h, edge, candle, moon: { x, half }, row });
  if (open) paintOpen(P, open);
}

/** Shelves that face us: from x0 to x1, and down to y1. high: from one to the next · base: where the lowest is */
function paintCase(P, { key, x0, x1, y1, high, base, light }) {
  if (x1 - x0 < 8) return;
  const lit = (ink, x, y, much) => mixC(mixC(ink, WARM, light.warm(x, y) * much), COOL, light.cool(x, y) * 0.3);
  fillPoly(P, [[x0, -4], [x1, -4], [x1, y1], [x0, y1]], hx('#1a1730'), 80);
  for (let r = 0, y = base; y > -high; r++, y -= high) {
    P.c.lineCap = P.h.lineCap = 'butt';
    for (let x = x0 + 3, k = 0; x < x1 - 3; k++) {
      const R = rng(hash(key, r, k)), wide = lerp(3.4, 8, R()), up = high * lerp(0.6, 0.84, R()), at = x + wide / 2;
      x += wide;
      if (R() < 0.06) { x += 4; continue; }                    // one was taken out
      const cool = light.cool(at, y), own = mixC(mixC(pick(BACKS, R), NIGHT, 0.46 - 0.16 * cool), COOL, cool * 0.26 * R());
      dash(P, [[at, y - high * 0.06], [at, y - up / 2], [at + (R() - 0.5), y - up]], wide * 1.05, lit(own, at, y, 0.4), mixC(own, COOL, 0.4), R, { h: 130 + R() * 20, nb: 2, mix: 0.5, ridge: false });
      if (wide > 5 && R() < 0.5) dash(P, [[at - wide * 0.34, y - up * 0.76], [at + wide * 0.34, y - up * 0.76]], 1.1, GOLD.dark, GOLD.base[0], R, { h: 190, nb: 2, ridge: false });
    }
    P.c.lineCap = P.h.lineCap = 'round';
    for (let x = x0; x < x1;) {
      const R = rng(hash(key, 'board', r, x | 0)), to = Math.min(x1, x + 22 + R() * 26);
      dash(P, [[x, y], [(x + to) / 2, y + R() * 0.6], [to, y]], high * 0.085, lit(pick(WOOD.base, R), x, y, 0.5), WOOD.light[0], R, { h: 170, nb: 2, mix: 0.45, ridge: false });
      dash(P, [[x, y + high * 0.075], [to, y + high * 0.075]], high * 0.05, NIGHT, SHADE, R, { h: 90, nb: 2, ridge: false });
      x = to;
    }
  }
  for (const x of [x0, x1]) for (let y = -4; y < y1; y += 34) { const R = rng(hash(key, 'post', x | 0, y)); dash(P, [[x, y], [x + R() - 0.5, y + 18], [x, y + 37]], 5, lit(pick(WOOD.base, R), x, y, 0.5), mixC(WOOD.light[1], COOL, 0.3), R, { h: 180, nb: 3, mix: 0.45, ridge: false }); }
}

/** A ladder that leans on the shelves. x: its foot, y0: there, y1: its head */
function paintLadder(P, { x, y0, y1, light }) {
  const at = (side, t) => [x + side * lerp(13, 10.4, t) - 16 * t, lerp(y0, y1, t)], n = Math.round((y0 - y1) / 17), parts = [];
  for (const side of [-1, 1]) for (let i = 0; i < 9; i++) parts.push([at(side, i / 9), at(side, (i + 1.1) / 9), 3.2, [1.4, 0]]);
  for (let i = 1; i < n; i++) parts.push([at(-1, i / n), at(1, i / n), 2.4, [0, 1.6]]);
  for (const [i, [a, b, broad, shadow]] of parts.entries()) {
    const R = rng(hash('ladder', i));
    dash(P, [a, b].map(([px, py]) => [px + shadow[0], py + shadow[1]]), broad * 0.9, NIGHT, SHADE, R, { h: 92, nb: 2, ridge: false });
    dash(P, [a, b], broad, mixC(pick(WOOD.light, R), COOL, light.cool(...a) * 0.45), DESK.lit[1], R, { h: 198, nb: 2, mix: 0.4, ridge: false });
  }
}

/** The desk: on one side in the light of the candle, and before the window the night is reflected in it. */
function paintDesk(P, { w, h, edge, candle, moon, row }) {
  const glow = (x) => Math.exp(-(((x - candle.x) / candle.reach) ** 2));
  fillPoly(P, [[-4, edge], [w + 4, edge], [w + 4, h + 4], [-4, h + 4]], DESK.dark[1], 90);
  for (const { x, y, R } of scatter('desk', 14, 6.6, 0, edge + 6, w, h)) {
    if (y < edge + 3) continue;
    const near = (y - edge) / (h - edge), warm = 1.15 * glow(x) * Math.exp(-(((y - edge - 16) / 80) ** 2)), cool = 0.9 * Math.exp(-(((x - moon.x) / (moon.half * (0.8 + near))) ** 2));
    const under = x > row.x0 - 4 && x < row.x1 + 12 && y > row.foot - 12 && y < row.foot + 7, shine = under ? 0 : clamp(cool * (1 - warm)) * 0.55, long = lerp(12, 24, R()) * (1 + near * 0.5), tilt = (R() - 0.5) * 1.4;
    const tone = warm + 0.4 * cool - (under ? 0.7 : 0) + (R() - 0.5) * 0.4 + (vnoise(x / 80, y / 7, 5) - 0.5) * 0.4, ink = pick(tone > 0.86 ? DESK.lit : tone > 0.46 ? DESK.light : tone > 0.02 ? DESK.base : DESK.dark, R);
    dash(P, [[x - long, y - tilt], [x, y], [x + long, y + tilt]], lerp(4.6, 7, R()) * (1 + near * 0.25), mixC(ink, COOL, shine * lerp(0.5, 1, R())), mixC(pick(tone > 0.4 ? DESK.lit : DESK.light, R), COOL, shine), R, { h: 130 + R() * 38, mix: 0.36 });
  }
  // its far edge catches the light, before a dark line
  for (const [off, broad, height] of [[-1.4, 3.6, 110], [2, 3.2, 190]]) for (let x = -4; x < w;) {
    const R = rng(hash('edge', off, x | 0)), long = 20 + R() * 26, y = edge + off, warm = glow(x);
    dash(P, [[x, y + R() - 0.5], [x + long / 2, y + (R() - 0.5) * 1.2], [x + long, y + R() - 0.5]], broad, off < 0 ? NIGHT : mixC(pick(DESK.light, R), warm > 0.2 ? WARM : COOL, 0.2 + 0.5 * warm), off < 0 ? SKY.deep[0] : hx('#f8f2c8'), R, { h: height, nb: 3, mix: 0.3, ridge: false });
    x += long * 0.88;
  }
}

/** A book that was left open in the light of the moon. x, y: the lower end of its fold · half: how wide a page is */
function paintOpen(P, { x, y, half }) {
  const deep = half * 0.42, k = half / 58;
  /** A point of a page: u from the fold to its outer edge, v away from us, side: -1 or 1 · down: so much lower */
  const at = (side, u, v, down = 0) => [x + side * u * half * lerp(1, 0.8, v) - 2 * v, y + down - v * deep - (Math.sin(Math.min(1, u * 1.25) ** 0.62 * Math.PI) * 0.17 + 0.05 * u) * half * lerp(1, 0.86, v)];
  for (let i = 0; i < 26; i++) { const R = rng(hash('open-shade', i)), px = x + lerp(-1.15, 1.25, R()) * half, py = y + lerp(-deep * 0.7, 5 * k, R()); dash(P, [[px - 11 * k, py], [px + 11 * k, py + 0.6]], 4.4 * k, pick(DESK.dark, R), NIGHT, R, { h: 95, nb: 2 }); }
  for (const side of [-1, 1]) {
    const near = (down) => span(9, (u) => at(side, u, 0, down * k)), outline = (down) => [...near(down), ...span(9, (u) => at(side, 1 - u, 1))];
    // its cover, the edges of its pages, and the page on top with its print
    fillPoly(P, outline(4.4), hx('#5c2233'), 120);
    line(P, 'open-cover' + side, near(4.6).map(([a, b]) => [a + side * 1.6 * k, b]), 2.6 * k, BOUND[2], BOUND[6], 180);
    fillPoly(P, outline(2.6), hx('#a8966e'), 130);
    line(P, 'open-pages' + side, near(1.9), 2.2 * k, hx('#c4b48c'), hx('#a8966e'), 150);
    fillPoly(P, outline(0), hx('#d6cba6'), 150);
    for (let i = 0; i < 64; i++) { const R = rng(hash('page', side, i)), u = R(), v = lerp(0.06, 0.96, R()), light = clamp(0.35 + 0.65 * u + 0.12 * side + (R() - 0.5) * 0.3); dash(P, span(4, (t) => at(side, clamp(u + lerp(-0.13, 0.13, t)), v)), 3 * k, mixC(mixC(hx('#8f8a86'), hx('#efe6c6'), light), COOL, 0.2), hx('#fffbe8'), R, { h: 150 + R() * 20, nb: 3, mix: 0.4, ridge: false }); }
    for (let i = 0; i < 5; i++) { const R = rng(hash('print', side, i)), to = i === 4 && side > 0 ? 0.55 : lerp(0.8, 0.88, R()); dash(P, span(6, (t) => at(side, lerp(0.17, to, t), lerp(0.2, 0.84, i / 4))), 0.95 * k, hx('#6a6478'), hx('#4a4660'), R, { h: 140, nb: 2, ridge: false, alpha: 0.8 }); }
  }
  line(P, 'open-fold', span(3, (t) => at(1, 0.015, t)), 1.8 * k, hx('#7a6c5c'), hx('#4a3f48'), 100);
  line(P, 'open-ribbon', [at(1, 0.02, 0.5), at(1, 0.05, 0.04), [x + 5 * k, y + 7 * k], [x + 2 * k, y + 14 * k]], 2.6 * k, hx('#b8402f'), hx('#f0a070'), 215);
}
