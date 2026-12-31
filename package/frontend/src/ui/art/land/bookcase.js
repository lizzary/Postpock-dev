// The bookcase at the top of the favorites page, seen straight on. It is higher and wider than the picture: there is nothing to be seen but its shelves,
// and all of them are full. Some are higher than the others, for large books, and before those the favorites stand (see Bookcase.jsx). It is night, and
// the light is that of a lamp outside the picture.
import { clamp, dash, fillPoly, hash, hx, lerp, mixC, pal, pick, rng, vnoise } from '../starry/engine.js';

const mod = (a, n) => ((a % n) + n) % n;

// ------------------------------------------------------------------ its shelves, and which books are on them
/** How thick a board and an upright are, seen from the front. There are heavier uprights at both ends of the part with the favorites. In units. */
const BOARD = 9, POST = 14, PILLAR = 26;
/** What the books are bound in: browns, reds, greens, blues, and a few light ones. */
const BINDINGS = [
  ['#c08a3a', '#a96a2e', '#b97f4a', '#8f5c34', '#7a4a2e', '#c99a4c'],
  ['#7c2c37', '#8a3a30', '#a04a32', '#6b2836', '#91433a'],
  ['#2f6264', '#2d5546', '#5d6a3d', '#3a7068', '#44583a'],
  ['#33527f', '#2a4070', '#46608c', '#4f3f6c', '#33406e'],
  ['#cdb685', '#c4a66e', '#bf8562', '#b9a678'],
];
export const COVERS = BINDINGS.flat();
const FIRST = BINDINGS.map((_, i) => BINDINGS.slice(0, i).flat().length);
const STYLES = 5, PLAIN = 5;       // ways to decorate the back of a book, and the one after them: there is nothing on it
const LIBRARY = 1;                 // of all the bookcases that come out of this one looks best

/**
 * The books on a shelf, from one upright to the other. y1: the board they stand on · high: from there to the one over them · large: it is one for large books
 * → [{ nr, x, thick, long, lean (radians), bound (see COVERS), style, fore (0–1: how far it stands out) }]. Of one that lies x is its left end, and there is
 * also up: how high over the board it lies
 */
function fill(key, x0, x1, y1, high, large) {
  const books = [], R = rng(hash('books', LIBRARY, key)), temper = R();       // the tidy ones have long sets on them, the untidy ones a pile, and something that leans
  let x = x0, piles = large ? (R() < 0.6 ? 1 : 0) : temper > 0.7 ? 1 : 0, leans = temper > 0.5 ? 1 : 0;
  const any = (n) => Math.floor(R() * n);
  /** More often than not it is of the same kind as what is around it, so that the colours come in patches. */
  const colour = () => { const r = R(), patch = [0, 1, 2, 3, 0, 1][Math.floor(clamp(vnoise(x / 170 + 9, y1 / 90 + 3, 21) * 1.5 - 0.25, 0, 0.999) * 6)], kind = r < 0.58 ? patch : r < 0.65 ? 4 : r < 0.8 ? 0 : 1 + any(3); return FIRST[kind] + any(BINDINGS[kind].length); };
  /** Up to `most` that lie on each other, as long as there is room for another one. */
  const pile = (nr, left, wide, up, most) => {
    for (let k = 0; k < most; k++) {
      const thick = large ? lerp(9, 17, R()) : high * lerp(0.13, 0.2, R()), long = wide * lerp(0.76, 1, R());
      if (up + thick > high * 0.96) return;
      books.push({ nr: `${nr}^${k}`, x: left + (wide - long) * R(), up, thick, long, bound: colour(), style: R() < 0.4 ? PLAIN : any(STYLES), fore: R() });
      up += thick + 0.4;
    }
  };
  for (let nr = 0; x1 - x > 5; nr++) {
    const room = x1 - x, r = R(), thin = R() < 0.22;
    if (piles && room > high * (large ? 0.6 : 1) && (r < 0.22 || room < high * (large ? 1.1 : 2))) {
      const wide = Math.min(room, large ? lerp(64, 98, R()) : high * lerp(0.8, 1.05, R()));
      pile(nr, x, wide, 0, large ? 12 : 6);
      piles--; x += wide + 1; continue;
    }
    if (leans && nr > 1 && room > high * 0.7 && r > 0.84) {
      const thick = large ? lerp(10, 18, R()) : high * lerp(0.12, 0.2, R()), long = high * lerp(0.72, 0.9, R()), lean = (R() < 0.6 ? -1 : 1) * lerp(0.08, 0.15, R());
      books.push({ nr, x, thick, long, lean, bound: colour(), style: any(STYLES), fore: R() });
      leans--; x += thick * Math.cos(lean) + Math.abs(Math.sin(lean)) * long + 0.5; continue;
    }
    // some belong together
    const many = large ? 1 + any(4) : r < 0.44 ? 1 : r < 0.72 ? 2 + any(2) : temper < 0.3 ? 7 + any(8) : 4 + any(4), from = x;
    const thick = large ? lerp(9, 25, R() ** 1.25) : high * (thin ? lerp(0.09, 0.12, R()) : many > 1 ? lerp(0.13, 0.19, R()) : lerp(0.15, 0.31, R()));
    const long = high * lerp(0.7, large ? 0.95 : 0.94, R()), style = !large && R() < 0.36 ? PLAIN : thin ? 2 : any(STYLES), bound = colour(), fore = R();
    if (thick > room) break;
    for (let k = 0; k < many && x + thick <= x1; k++) { books.push({ nr: `${nr}.${k}`, x, thick, long: long * lerp(0.985, 1.01, R()), lean: 0, bound, style, fore: clamp(fore + (R() - 0.5) * 0.36) }); x += thick; }
    // what has no place any more lies on top of them
    if (x - from > high * (large ? 0.24 : 0.6) && (large || R() < 0.4)) pile(nr, from + 1, Math.min(x - from - 2, large ? 104 : high * 1.1), long * 1.01 + 0.6, large ? 5 : 2);
  }
  // there is no gap at the end: all of them are a little wider for it
  const k = (x1 - x0) / (x - x0);
  return books.map((v) => ({ ...v, x: x0 + (v.x - x0) * k, ...(v.up != null ? { long: v.long * k } : v.lean ? null : { thick: v.thick * k }) }));
}

/** What is where on the back of a book on the board y: a function of u, from its foot to its head, and v, across it (0–1) → [x, y]. */
export function backOf({ x, thick, long, lean, up }, y) {
  if (up != null) return (u, v) => [x + u * long, y - up - thick * (1 - v)];
  const c = Math.cos(lean), s = Math.sin(lean), x0 = x + Math.max(0, s) * long, y0 = y - Math.max(0, -s) * thick;
  return (u, v) => [x0 + v * thick * c - u * long * s, y0 - v * thick * s - u * long * c];
}

const thickOf = (nr, bays) => (mod(nr, bays) ? POST : PILLAR);
/**
 * All shelves that are in a picture of w × h. from: the middle of an upright · wide: from one upright to the next · bays: how many between those from there on
 * have a shelf for large books, and the favorites · top, foot: the two boards this is between, each its upper side · row: from one board to the next · rows:
 * so many of the other shelves there are between top and foot
 * → [{ key, bay, large, x0, x1, y0, y1 (the board its books stand on), books }]
 */
export function layShelves({ w, h, from, wide, bays, top, foot, row, rows }) {
  const shelves = [], tall = foot - top - rows * row;
  for (let bay = Math.floor(-from / wide); from + bay * wide < w; bay++) {
    const x0 = from + bay * wide + thickOf(bay, bays) / 2, x1 = from + (bay + 1) * wide - thickOf(bay + 1, bays) / 2;
    const put = (nr, y1, high, large = false) => { const key = `${bay}/${nr}`; shelves.push({ key, bay, large, x0, x1, y0: y1 - high + BOARD, y1, books: fill(key, x0 + 0.5, x1 - 0.5, y1, high - BOARD, large) }); };
    // beside the words there are none for large books, and farther out every other bay has one
    const some = bay >= 0 && bay < bays, others = (bay < -2 || bay >= bays) && mod(bay, 2) === 1, at = Math.round([0.5, 0, 1, 0.35, 0.8][mod(bay, 5)] * rows), n = rows + 2 + mod(bay, 2);
    let y = foot, nr = 0;
    if (some || others) for (; nr <= rows; nr++) { const high = nr === at ? tall : row; put(nr, y, high, nr === at); y -= high; }
    else for (; nr < n; nr++) { put(nr, y, (foot - top) / n); y -= (foot - top) / n; }
    for (y = top; y > 0; y -= row) put(++nr, y, row);
    for (y = foot + row, nr = 0; y - row < h; y += row) put(--nr, y, row);
  }
  return shelves;
}

// ------------------------------------------------------------------ and how they are painted
const BOUND = COVERS.map(hx), NIGHT = hx('#0e1230'), SHADE = hx('#1d1838'), DUSK = hx('#2b3a76'), WARM = hx('#f9bd58'), PALE = hx('#fff0c8'), PAGES = hx('#d2b680'), INSIDE = '12, 10, 38';
const GOLD = { base: pal(['#d5a23c', '#c9942f', '#dfb04c']), light: hx('#f8e08a') };
const WOOD = { dark: pal(['#1f1832', '#281b30']), base: pal(['#6a4030', '#784a31', '#5a382f', '#824f35']), light: pal(['#c08a4c', '#ad7843', '#cf9a5a']) };

/** A colour in the light there is. t: how light, 0–1.2 · warm: how much of that is from the lamp (0–1). What it does not reach is blue */
function inked(ink, t, warm) {
  const own = t < 0.6 ? mixC(mixC(ink, NIGHT, 0.86), ink, clamp(t) / 0.6) : mixC(ink, PALE, ((Math.min(t, 1.25) - 0.6) / 0.65) * 0.5);
  return mixC(mixC(own, WARM, 0.24 * warm * warm * clamp(t)), DUSK, 0.3 * (1 - warm) * (1 - clamp(t) * 0.6));
}
/** One thin stroke. */
const line = (P, key, points, size, ink, over, h) => { const R = rng(hash(key)); dash(P, points, size * lerp(0.8, 1.2, R()), ink, over, R, { h, nb: 2, mix: 0.5, ridge: false }); };

/** Paint it, w × h. lamp: { x, y, rx, ry }: where its light falls, and how far that reaches · the rest: see layShelves */
export function paintBookcase(P, { w, h, lamp, ...place }) {
  const shelves = layShelves({ w, h, ...place }), { from, wide, bays } = place;
  const glow = (x, y) => clamp(Math.exp(-(((x - lamp.x) / lamp.rx) ** 2) - ((y - lamp.y) / lamp.ry) ** 2) * (0.94 + 0.3 * (vnoise(x / 64, y / 48, 5) - 0.5)));
  P.c.fillStyle = '#130f2a'; P.c.fillRect(0, 0, w, h);
  P.h.fillStyle = '#383838'; P.h.fillRect(0, 0, w, h);
  P.c.lineCap = P.h.lineCap = 'butt';                          // books have corners, and so has what they stand on
  for (const shelf of shelves) paintShelf(P, shelf, h, glow);
  for (const shelf of shelves) paintBoard(P, shelf, glow);
  for (let nr = Math.floor(-from / wide); from + nr * wide < w + PILLAR; nr++) paintUpright(P, nr, from + nr * wide, thickOf(nr, bays), h, glow);
  P.c.lineCap = P.h.lineCap = 'round';
  // what is far from the lamp sinks into the night, and a little of its colour lies on all that is near
  for (const [mode, stops] of [['multiply', [[0.3, '255, 255, 255'], [0.55, '203, 203, 239'], [1, '125, 125, 187']]], ['soft-light', [[0, '255, 196, 96, 0.3'], [0.3, '255, 180, 84, 0.18'], [0.7, '255, 170, 80, 0']]]]) {
    const g = P.c.createRadialGradient(0, 0, 0, 0, 0, 2.2);
    for (const [at, ink] of stops) g.addColorStop(at, `rgba(${ink})`);
    P.c.save(); P.c.globalCompositeOperation = mode; P.c.fillStyle = g; P.c.translate(lamp.x, lamp.y); P.c.scale(lamp.rx, lamp.ry); P.c.fillRect(-lamp.x / lamp.rx, -lamp.y / lamp.ry, w / lamp.rx, h / lamp.ry); P.c.restore();
  }
}

function paintShelf(P, shelf, h, glow) {
  const { key, x0, x1, y0, y1, books } = shelf, wide = x1 - x0, high = y1 - y0;
  for (let x = x0; x < x1; x += 7) { const R = rng(hash(key, 'behind', x | 0)); dash(P, [[x + R() * 4, y0], [x + R() * 4, y1]], 8, mixC(NIGHT, DUSK, 0.2 * R()), SHADE, R, { h: 60 + R() * 20, nb: 3, ridge: false }); }
  books.forEach((book, i) => paintBook(P, `${key}:${book.nr}`, book, books[i - 1], shelf, h, glow));
  // it is dark under the board over them, and beside the upright on their left
  const deep = Math.min(high * 0.46, 36);
  for (const [box, to] of [[[x0 - 2, y0 - 1, wide + 4, deep], [0, y0 - 1, 0, y0 + deep]], [[x0 - 2, y0, 16, high], [x0, 0, x0 + 13, 0]]]) {
    const g = P.c.createLinearGradient(...to);
    for (const [at, alpha] of [[0, 0.88], [0.34, 0.5], [1, 0]]) g.addColorStop(at, `rgba(${INSIDE}, ${alpha})`);
    P.c.fillStyle = g; P.c.fillRect(...box);
  }
}

/** before: the one on its left */
function paintBook(P, key, book, before, { y1, large }, h, glow) {
  const { long, thick, style, fore } = book, lies = book.up != null, own = BOUND[book.bound], R0 = rng(hash(key, 'tone')), place = backOf(book, y1), size = large ? 4 : 2.9;
  // no two of its edges are quite parallel
  const [a0, b0] = [R0() - 0.5, R0() - 0.5].map((x) => x * (large ? 1.5 : 1.1)), at = (u, v) => { const [x, y] = place(u, v); return lies ? [x, y + a0 * 0.4 * u] : [x + a0 * 0.5 * u, y + b0 * (v - 0.5) * u]; };
  const warm = glow(...at(0.5, 0.5)), tone = 0.12 + 0.9 * warm + (R0() - 0.5) * 0.18 + (fore - 0.5) * 0.26, dim = 1 - clamp(0.22 + 0.86 * warm + (fore - 0.5) * 0.2);
  /** The light falls on it from the left, and its back is round. by: how much lighter this is than the rest */
  const lit = (ink, v, by = 0) => inked(ink, tone + 0.28 * Math.cos((v - 0.3) * 3) - 0.14 + by, warm);
  // the edges of its pages can be seen over it, if it stands lower than our eyes
  const over = lies ? 0 : clamp(y1 / h - 0.5) * 7;
  if (over > 0.8) { const [a, b] = [at(1, 0.06), at(1, 0.94)]; fillPoly(P, [a, b, [b[0] - 0.6, b[1] - over], [a[0] + 0.6, a[1] - over]], mixC(mixC(PAGES, NIGHT, 0.7 * (1 - warm)), own, 0.2), 120); }
  fillPoly(P, [at(0, 0), at(1, 0), at(1, 1), at(0, 1)], inked(own, tone - 0.42, warm), 92);
  // long strokes from its foot to its head, and over them a few short ones, in which the colour breaks
  const n = Math.max(1, Math.round(thick / (size * 1.25))), go = large && !lies ? 2 : 1, strokes = [];
  for (let j = 0; j < n; j++) for (let i = 0; i < go; i++) { const R = rng(hash(key, 'long', j, i)); strokes.push({ order: R(), v: (j + 0.5 + (R() - 0.5) * 0.5) / n, u: (i + 0.5 + (R() - 0.5) * 0.24) / go, half: (0.5 + 0.12 * R()) / go, broad: (thick / n) * lerp(1, 1.45, R()), by: (R() - 0.5) * 0.2, nb: 4, tint: 0, R }); }
  strokes.sort((a, b) => a.order - b.order);
  for (let k = 0; k < (long * thick) / (size * size * 13); k++) { const R = rng(hash(key, 'short', k)); strokes.push({ v: R(), u: R(), half: (size * lerp(1.6, 3.6, R())) / long, broad: size * lerp(0.6, 1.1, R()), by: (R() - 0.46) * 0.46, nb: 2, tint: R(), R }); }
  for (const { u, v, half, broad, by, nb, tint, R } of strokes) {
    // as broad as it is, it stays on the back
    const side = Math.min(0.5, (broad * 0.42) / thick), across = clamp(v, side, 1 - side), u0 = clamp(u - half, 0.006, 0.98), u1 = clamp(u + half, 0.02, 0.994), ink = tint > 0.86 ? mixC(own, warm > 0.4 ? WARM : DUSK, large ? 0.22 : 0.4) : own;
    dash(P, [at(u0, across), at((u0 + u1) / 2, clamp(across + (R() - 0.5) * 0.1, side, 1 - side)), at(u1, across)], broad, lit(ink, across, by), lit(ink, across, by + 0.26), R, { h: 126 + R() * 40, nb, mix: 0.55, ridge: false });
  }
  if (style !== PLAIN) decorate(P, key, { at, thick, style, large, own, size, lit, dim, cord: inked(own, tone + 0.26, warm) });

  // one that stands out farther than the last catches the light on its left side, and otherwise it is in the shadow of that
  const light = inked(own, tone + 0.37, warm), step = before && before.up == null ? fore - before.fore : 0.4;
  if (!lies && step > 0.04) line(P, key + 'side', [at(0.03, 0.07), at(0.5, 0.06), at(0.97, 0.07)], size * 0.4, light, mixC(PALE, own, 0.3), 200);
  else if (!lies) { const wide = Math.min(0.6, (1.8 - step * 6) / thick); P.c.fillStyle = `rgba(${INSIDE}, 0.55)`; P.c.beginPath(); for (const [x, y] of [at(0, 0), at(0.985, 0), at(0.95, wide), at(0, wide)]) P.c.lineTo(x, y); P.c.fill(); }
  line(P, key + 'edge', [at(0, 0.985), at(0.5, 0.99), at(1, 0.985)], size * 0.44, NIGHT, SHADE, 80);
  line(P, key + 'head', lies ? [at(0.02, 0.06), at(0.5, 0.05), at(0.98, 0.06)] : [at(0.99, 0.08), at(0.99, 0.92)], size * 0.5, light, mixC(PALE, own, 0.35), 195);
}

/** What is on the back of a book: cords under the leather, gold, or a field with something written on it. cord: the colour of the first · dim: how little light there is */
function decorate(P, key, { at, thick, style, large, own, size, lit, dim, cord }) {
  const across = (u, a = 0.05, b = 0.95) => [at(u, a), at(u, (a + b) / 2), at(u, b)];
  const band = (u, broad, ink, over, h) => line(P, key + u, across(u), size * broad, mixC(ink, NIGHT, 0.76 * dim), mixC(over, NIGHT, 0.6 * dim), h);
  const gilt = (...all) => { for (const u of all) band(u, 0.44, pick(GOLD.base, rng(hash(key, u))), GOLD.light, 208); };
  /** From one height to another. lines: how many are written on it */
  const field = (a, b, ink, letters, lines) => {
    const n = Math.max(1, Math.round((thick * 0.8) / (size * 1.1)));
    for (let i = 0; i < n; i++) { const v = lerp(0.12, 0.88, (i + 0.5) / n); line(P, key + 'field' + a + i, [at(a, v), at((a + b) / 2, v), at(b, v)], (thick * 0.84) / n, lit(ink, v), lit(ink, v, 0.2), 150); }
    if (thick > size * 3) for (let i = 0; i < lines; i++) { const half = lerp(0.2, 0.34, rng(hash(key, 'wide', a, i))()); line(P, key + 'letters' + a + i, across(lerp(b, a, (i + 0.75) / (lines + 0.5)), 0.5 - half, 0.5 + half), size * 0.36, mixC(letters, NIGHT, 0.6 * dim), letters, 205); }
  };
  if (style === 0) {
    for (const u of large ? [0.13, 0.31, 0.49, 0.67, 0.85] : [0.2, 0.42, 0.64, 0.86]) band(u, 0.6, cord, mixC(own, PALE, 0.4), 198);
    field(large ? 0.7 : 0.67, 0.82, hx('#3a1c26'), GOLD.light, large ? 2 : 1);
  } else if (style === 1) {
    gilt(0.08, 0.92);
    field(0.6, 0.8, hx('#c7b27c'), hx('#4a3a34'), large ? 3 : 1);
  } else if (style === 2) {
    const light = own[0] + own[1] + own[2] > 460;              // what is printed on a light one is dark
    for (const [u, half] of [[0.82, 0.3], [0.16, 0.24]]) line(P, key + 'print' + u, across(u, 0.5 - half, 0.5 + half), size * 0.42, mixC(hx(light ? '#5a3a34' : '#d8c490'), NIGHT, 0.5 * dim), light ? NIGHT : PALE, 170);
  } else if (style === 3) {
    gilt(0.1, 0.28, 0.72, 0.9);
    if (large && thick > 14) for (const u of [0.19, 0.5, 0.81]) line(P, key + 'dot' + u, [at(u - 0.012, 0.5), at(u + 0.012, 0.5)], size * 0.95, mixC(GOLD.base[0], NIGHT, 0.7 * dim), GOLD.light, 215);
  } else {
    field(0.7, 0.86, hx('#2a2440'), GOLD.light, 1);
    gilt(0.1, 0.2);
  }
}

/** Strokes along a piece of wood, from a to b. put(along, across) → a point of it, across from its middle · bands: [[across, how broad, inks, the other paint on the brush, height, long]] */
function paintWood(P, key, a, b, put, bands, glow) {
  for (const [off, broad, inks, over, h, long] of bands) for (let s = a; s < b;) {
    const R = rng(hash(key, off, s | 0)), to = Math.min(b, s + long * lerp(0.6, 1.3, R())), warm = glow(...put((s + to) / 2, off)), t = 0.18 + 0.86 * warm + (R() - 0.5) * 0.22, sway = () => off + (R() - 0.5);
    const own = inks === WOOD.dark ? [pick(inks, R), over] : [inked(pick(inks, R), t, warm), inked(over, t, warm)];
    dash(P, [put(s, sway()), put((s + to) / 2, sway()), put(to, sway())], broad * lerp(0.83, 1.14, R()), ...own, R, { h: h + R() * 22, nb: 3, mix: 0.5, ridge: false });
    s = to;
  }
}
/** A board: light where it comes towards us, and dark below. */
function paintBoard(P, { key, x0, x1, y1 }, glow) {
  const half = BOARD / 2, y = y1 + half;
  fillPoly(P, [[x0 - 2, y1], [x1 + 2, y1], [x1 + 2, y1 + BOARD], [x0 - 2, y1 + BOARD]], WOOD.dark[0], 100);
  paintWood(P, key + 'board', x0 - 2, x1 + 2, (s, off) => [s, y + off], [[half - 1.1, 2.4, WOOD.dark, NIGHT, 80, 40], [0, BOARD * 0.68, WOOD.base, WOOD.light[0], 158, 30], [1 - half, 2.6, WOOD.light, PALE, 205, 38]], glow);
}
/** An upright from the top of the picture to its foot, with grooves in it. x: its middle */
function paintUpright(P, nr, x, thick, h, glow) {
  const half = thick / 2, grooves = thick > POST ? [-3.4, 0.8, 5] : [1.8];
  fillPoly(P, [[x - half, -4], [x + half, -4], [x + half, h + 4], [x - half, h + 4]], WOOD.dark[1], 120);
  paintWood(P, 'upright' + nr, -6, h + 6, (s, off) => [x + off, s], [[half - 1, 2.4, WOOD.dark, NIGHT, 80, 40], [0.2, thick * 0.74, WOOD.base, WOOD.light[0], 166, 38], ...grooves.map((off) => [off, 1.7, WOOD.dark, WOOD.base[0], 104, 44]), [1.6 - half, 2.8, WOOD.light, PALE, 208, 40]], glow);
}
