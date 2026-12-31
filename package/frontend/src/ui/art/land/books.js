// A database as a set of books: volumes bound alike, in its colour, and more of them the more authors are in it. On a shelf they stand with their
// backs to us, on a desk they lie in a pile. One that is all there, but only for another version of PostPock, is tied up and sealed. And the shelf they stand on.
import { Painter, TAU, clamp, dash, fillPoly, hash, hx, lerp, litCanvas, mixC, mk, pal, pick, rng, vnoise } from '../starry/engine.js';
import { inksOf } from './inks.js';

const MOST = 7;
/** How many volumes there are for so many authors: one for each of the first three, and then it takes more and more of them for another one. A new database is a single one that is still empty. */
export const volumesFor = (authors) => (authors <= 3 ? Math.max(1, authors) : Math.min(MOST, Math.round(3 + 0.8 * Math.log2(authors / 3))));

const span = (n, f) => Array.from({ length: n + 1 }, (_, i) => f(i / n));

// ------------------------------------------------------------------ where everything is
/** What tells the volumes of a set apart, as shares of the length of a tall one: how thick and long they are, how light, and how they lie in a pile. */
function volumesOf(seed, count) {
  const set = Array.from({ length: count }, (_, nr) => {
    const R = rng(hash(seed, 'volume', nr));
    return { nr, thick: lerp(0.15, 0.215, R()), long: lerp(0.95, 1, R()), tone: (R() - 0.5) * 0.5, turn: (nr % 2 ? -1 : 1) * lerp(0.03, 0.14, R()), slip: (R() - 0.5) * 0.06 };
  });
  const fit = Math.min(1, 1.22 / set.reduce((all, v) => all + v.thick, 0));        // the thickest seven would need more room than there is
  return set.map((v) => ({ ...v, thick: v.thick * fit }));
}

// Each side of a volume is a function from two shares (0–1) to a point. back(u, v): u from its foot to its head, v away from the light.

/** How much is seen of the upper side of those that stand, from a little above. */
export const HEAD = 0.075;
/** Upright on y = 0, from x = 0 to the right. The last one leans on the others. */
function standing(seed, count, size) {
  let next = 0;
  return volumesOf(seed, count).map((v, i) => {
    const lean = count > 2 && i === count - 1 ? lerp(0.13, 0.2, rng(hash(seed, 'lean'))()) : 0, c = Math.cos(lean), s = Math.sin(lean);
    const thick = v.thick * size, long = v.long * size, x0 = next + s * long;
    next = x0 + thick * c + 0.3;
    const put = (x, up) => [x0 + x * c - up * s, -(x * s + up * c)];
    return { ...v, thick, long, back: (u, w) => put(w * thick, u * long - 0.1 * thick * (1 - (2 * w - 1) ** 2)), top: (u, w) => put(w * thick, long + u * HEAD * size) };
  });
}

const UP = 0.95, AWAY = 0.31;      // what is left of a height, and of a depth, when it is seen from so far above
const DEEP = 0.7, TURN = 0.4;      // how deep a volume is for its length, and how far a pile is turned: its pages can be seen on the left
/** On each other, about x = 0. The corner of the lowest one that is nearest to us is on y = 0. */
function lying(seed, count, size) {
  const near = (Math.sin(TURN) + DEEP * Math.cos(TURN)) * (size / 2) * AWAY;
  let low = 0;
  return volumesOf(seed, count).map((v) => {
    const thick = v.thick * size * 0.86, long = v.long * size, x1 = long / 2, y1 = (DEEP * long) / 2, c = Math.cos(TURN + v.turn), s = Math.sin(TURN + v.turn), from = low;
    low += thick;
    /** x along its back, y away from us */
    const put = (x, y, up) => [x * c - y * s + v.slip * size, -(x * s + y * c) * AWAY - near - (from + up) * UP];
    return {
      ...v, thick, long, deep: 2 * y1 * Math.hypot(s, c * AWAY),
      back: (u, w) => put(lerp(-x1, x1, u), -y1 - 0.12 * thick * (1 - (2 * w - 1) ** 2), lerp(thick, 0, w)),
      top: (u, w) => put(lerp(-x1, x1, u), lerp(y1, -y1, w), thick),
      /** The end that is turned to us. u towards us, up: from its foot, inside: how far within the boards */
      end: (u, up, inside = 0) => put(-x1 + inside, lerp(y1, -y1, u), up),
    };
  });
}

/** The ribbons round a set that is tied up, and the seal on them. → { ribbons: [points], seal: { at, r, flat: how much is left of its height, seen from where we are } } */
function tieOf(flat, volumes, size) {
  const last = volumes.at(-1), r = size * 0.105;
  if (!flat) {
    const up = size * 0.47, on = (v, w) => v.back(up / v.long, w), points = [on(volumes[0], 0), ...volumes.map((v) => on(v, 0.5)), on(last, 1)];
    return { ribbons: [points], seal: { at: [(points[0][0] + points.at(-1)[0]) / 2, -up], r, flat: 1 } };
  }
  /** Over the topmost one and down a side of all of them, where it is taut: it does not follow every edge. */
  const round = (over, side) => { const edge = over.at(-1), foot = side(volumes[0], 1), n = volumes.length; return [...over, ...volumes.slice(1).reverse().map((v, i) => { const [x, y] = side(v, 1), t = (i + 1) / n; return [lerp(lerp(edge[0], foot[0], t), x, 0.22), y]; }), foot]; };
  return {
    ribbons: [round(span(4, (t) => last.top(1 - t, 0.5)), (v, t) => v.end(0.5, v.thick * (1 - t))), round(span(4, (t) => last.top(0.5, t)), (v, t) => v.back(0.5, t))],
    seal: { at: last.top(0.5, 0.5), r, flat: 0.52 },
  };
}

const quad = (side) => [side(0, 0), side(1, 0), side(1, 1), side(0, 1)];
/** The room that some points take with the strokes about them, in whole units. */
function around(points, room) {
  const xs = points.map(([x]) => x), ys = points.map(([, y]) => y), x = Math.floor(Math.min(...xs) - room), y = Math.floor(Math.min(...ys) - room);
  return { x, y, w: Math.ceil(Math.max(...xs) + room) - x, h: Math.ceil(Math.max(...ys) + room) - y };
}
/**
 * A set as it is laid out. pose: 'standing', from x = 0 to the right, or 'lying', about x = 0; both on y = 0 · size: how long a tall volume is.
 * → { ground: what its shadow lies on, volumes: from the first on the shelf, or the lowest of the pile, tie: what is over all of them if it is tied up, wide: how
 * far it reaches on the shelf }. Of each part x, y, w, h: the room for its picture. Of a volume also sides: what can be seen of it, [{ is: 'board' | 'pages' |
 * 'back', points }] · middle: that of its back
 */
export function arrange(pose, seed, count, size, tied = false) {
  const flat = pose === 'lying', room = Math.max(2, size * 0.045);
  const volumes = (flat ? lying : standing)(seed, count, size).map((v) => {
    const pages = flat && [v.end(0, v.thick), v.end(1, v.thick), v.end(1, 0), v.end(0, 0)];
    const sides = [...(flat ? [{ is: 'board', points: quad(v.top) }, { is: 'pages', points: pages }] : [{ is: 'pages', points: quad(v.top) }]), { is: 'back', points: quad(v.back) }];
    // a ribbon hangs out of some of those in a pile
    return { ...v, sides, middle: v.back(0.5, 0.5), ...around([...sides.flatMap((side) => side.points), ...(flat ? [v.end(0.5, -v.thick * 1.3)] : [])], room) };
  });
  const [wide] = volumes.at(-1).back(0, 1);
  const ground = flat ? around([[-size * 0.55, -size * 0.36], [size * 0.86, size * 0.04]], room) : around([[0, -1], [wide + size * 0.24, size * 0.035]], 2);
  const tie = tied && tieOf(flat, volumes, size);
  return { ground, volumes, wide, tie: tie ? { ...tie, ...around([...tie.ribbons.flat(), ...[-1, 1].map((k) => [tie.seal.at[0] + k * tie.seal.r, tie.seal.at[1] + k * tie.seal.r])], room) } : null };
}

// ------------------------------------------------------------------ the paints
const GOLD = { base: pal(['#d5a23c', '#c9942f', '#dfb04c']), light: pal(['#f3d675', '#f7e29a', '#ecc85c']) };
const NIGHT = pal(['#1b1c38', '#231f3c', '#171a33']), RIBBON = pal(['#c0452f', '#d4583a', '#a83a2c']), INK = [hx('#5a4a3a')];
const BAND = { base: pal(['#e6d8b2', '#dccca2', '#eee2c0']), light: pal(['#fbf5e0', '#f6ecce']) }, WAX = { base: pal(['#a92f28', '#b83a2e', '#9c2a28']), light: pal(['#e0705a', '#d65f4c']), dark: pal(['#651c26', '#74202a']) };
/** For a set in one colour (hex). shade, dusk: see inksOf. The shade only gets into the darkest places, or it looks like stains. */
function paintsOf(colour, shade, dusk) {
  const ink = inksOf(colour, shade, dusk), dim = inksOf(shade, shade, dusk), dark = (t) => mixC(ink.dark[0], dim.dark[0], t), leather = [dark(0.7), dim.dark[0]];
  // gold would not show on what looks like gold itself
  const golden = Math.hypot(...hx(colour).map((c, i) => c - GOLD.base[0][i])) < 75;
  return { base: ink.base, light: ink.light, dark: [ink.dark[0], dark(0.25)], deep: [dark(0.55), dark(0.75)], line: [mixC(dim.dark[0], NIGHT[0], 0.5)], leather, dim, gilt: golden ? { base: leather, light: [dark(0.3)] } : GOLD, pages: inksOf('#e6d5aa', '#806444', dusk), label: inksOf('#e9dcb6', '#8a7a58', dusk) };
}

// ------------------------------------------------------------------ the brush
/** Cover a side with strokes along u, where it is `long`; across them it is `wide`. tone(u, v, R) → [paints, paints on the same brush] */
function cover(P, key, at, long, wide, size, tone, { reach = 5, h = 140, vary = 20, mix = 0.4, sway = 0.05, nb = 3 } = {}) {
  const rows = Math.max(2, Math.round(wide / (size * 0.72))), step = size * reach, n = Math.max(1, Math.round(long / (step * 0.62))), strokes = [];
  for (let j = 0; j < rows; j++) for (let i = 0; i < n; i++) { const R = rng(hash(key, j, i)); strokes.push({ order: R(), u: (i + R()) / n, v: (j + lerp(0.2, 0.8, R())) / rows, R }); }
  strokes.sort((a, b) => a.order - b.order);
  for (const { u, v, R } of strokes) {
    const half = (step * lerp(0.6, 1.1, R())) / long / 2, from = clamp(u - half), to = clamp(u + half), bend = (R() - 0.5) * sway, [ink, over] = tone(u, v, R);
    dash(P, span(3, (t) => at(lerp(from, to, t), clamp(v + bend * (t - 0.5), 0.02, 0.98))), size * lerp(0.85, 1.2, R()), pick(ink, R), pick(over, R), R, { h: h + R() * vary, nb, mix });
  }
}
/** A line through some points, drawn in several goes of so many of them. */
function line(P, key, points, size, inks, over, h = 180, go = 3) {
  for (let i = 0; i < points.length - 1; i += go) { const R = rng(hash(key, i)); dash(P, points.slice(i, i + go + 1), size * lerp(0.85, 1.15, R()), pick(inks, R), pick(over, R), R, { h, nb: 2, mix: 0.4, ridge: false }); }
}

/** The back of a volume, rounded, with what is on all of its set: one of four ways to bind one. fall: how much darker it is at its head */
function paintBack(P, key, { back: at, long, thick, tone }, style, size, ink, fall = 0) {
  fillPoly(P, [...span(6, (v) => at(0, v)), ...span(6, (v) => at(1, 1 - v))], ink.dark[0], 100);
  cover(P, key + 'back', at, long, thick, size, (u, v, R) => {
    const light = 1.25 * Math.cos((v - 0.27) * 2.8) - 0.4 + tone + fall * (0.5 - u) + (R() - 0.5) * 0.5 + (vnoise(u * 7 + 3, v * 3, hash(key) % 97) - 0.5) * 0.45;
    return [light > 0.72 ? ink.light : light < -0.25 ? ink.deep : light < 0.1 ? ink.dark : ink.base, light > 0.4 ? ink.light : ink.base];
  });
  const small = long < 56, across = (u) => span(5, (v) => at(u, lerp(0.03, 0.97, v)));
  const gilt = (u, broad = 0.42) => line(P, key + 'gilt' + u, across(u), size * broad, ink.gilt.base, ink.gilt.light, 205, 5);
  const cord = (u) => { line(P, key + 'under' + u, across(u - (size * 0.62) / long), size * 0.6, ink.deep, ink.leather, 80, 5); line(P, key + 'cord' + u, across(u), size * 0.8, ink.light, ink.light, 200, 5); };
  /** A field from one height to another, with something written on it. */
  const field = (a, b, inks, letters) => {
    fillPoly(P, [at(a, 0.1), at(a, 0.92), at(b, 0.92), at(b, 0.1)], inks[0], 130);
    const n = Math.max(2, Math.round(thick / size)), stroke = (u0, u1, v0, v1, broad, own, h, name) => { const R = rng(hash(key, name, a)); dash(P, [at(u0, v0), at((u0 + u1) / 2, (v0 + v1) / 2), at(u1, v1)], size * broad, pick(own, R), pick(own, R), R, { h, nb: 2, ridge: false }); };
    for (let i = 0; i < n; i++) { const v = lerp(0.16, 0.86, (i + 0.5) / n); stroke(a, b, v, v, 0.95, inks, 165, 'field' + i); }
    if (!small) for (const [share, off] of [[0.3, 0.32], [0.52, 0.24], [0.72, 0.32]]) { const u = lerp(a, b, share); stroke(u, u, off, 1 - off, 0.36, letters, 215, 'letters' + share); }
  };
  if (style === 0) {
    for (const u of small ? [0.2, 0.5, 0.8] : [0.13, 0.31, 0.49, 0.67, 0.85]) cord(u);
    if (!small) for (const u of [0.05, 0.95]) gilt(u);
    field(0.7, 0.82, ink.leather, GOLD.light);
  } else if (style === 1) {
    for (const u of small ? [0.12, 0.88] : [0.07, 0.115, 0.885, 0.93]) gilt(u);
    field(0.62, 0.8, ink.label.base, INK);
  } else if (style === 2) {
    for (const u of [0.1, 0.9]) gilt(u, 0.6);
    if (small) gilt(0.5, 0.5); else for (const u of [0.3, 0.5, 0.7]) { const R = rng(hash(key, 'dot', u)); dash(P, [at(u - 0.022, 0.5), at(u + 0.022, 0.5)], size * 0.9, pick(ink.gilt.base, R), pick(ink.gilt.light, R), R, { h: 215, nb: 3 }); }
  } else for (const [a, b] of [[0.14, 0.2], [0.72, 0.84]]) { field(a, b, ink.leather, GOLD.light); gilt(a - 0.012, 0.4); gilt(b + 0.012, 0.4); }
}

function paintStanding(P, key, v, style, size, ink) {
  const { back, top, thick } = v;
  // its pages, between the boards
  fillPoly(P, [top(-0.2, 0), top(-0.2, 1), top(1, 0.97), top(1, 0.03)], ink.dark[0], 90);
  const n = Math.max(2, Math.round(thick / size));
  for (let i = 0; i < n; i++) { const R = rng(hash(key, 'pages', i)), w = lerp(0.17, 0.83, (i + 0.5) / n); dash(P, [top(0, w), top(0.95, w)], size * 0.8, pick(R() < 0.55 ? ink.pages.light : ink.pages.base, R), pick(ink.pages.dark, R), R, { h: 150, nb: 2, ridge: false }); }
  for (const w of [0.05, 0.95]) line(P, key + 'board' + w, [top(-0.1, w), top(1, w)], size * 0.55, ink.light, ink.base, 190);
  paintBack(P, key, v, style, size, ink);
  line(P, key + 'edge', span(9, (u) => back(u, 0.985)), size * 0.5, ink.line, NIGHT, 90);
  line(P, key + 'head', span(5, (w) => back(0.995, lerp(0.05, 0.95, w))), size * 0.6, ink.light, ink.light, 200, 5);
  line(P, key + 'foot', span(5, (w) => back(0.004, lerp(0.02, 0.98, w))), size * 0.5, ink.line, NIGHT, 90, 5);
}

/** last: nothing lies on it · ribbon: one hangs out of it */
function paintLying(P, key, v, style, size, ink, { last, ribbon }) {
  const { back, top, end, thick, long, deep, tone } = v, board = Math.max(size * 0.5, thick * 0.09), inside = long * 0.022;
  // what it throws on the one below
  line(P, key + 'cast', [...span(4, (t) => end(t, -board * 0.35)), ...span(8, (t) => { const [x, y] = back(t * 0.97, 1); return [x, y + board * 0.35]; })], size * 0.8, ink.line, ink.leather, 80, 2);
  fillPoly(P, quad(top), ink.dark[0], 110);
  if (!last) cover(P, key + 'top', top, long, long * 0.29, size, (u, w, R) => [R() < 0.5 ? ink.dark : ink.base, ink.base]);
  else {
    cover(P, key + 'top', top, long, long * 0.29, size * 1.3, (u, w, R) => { const light = 0.95 - u * 0.75 + tone * 0.6 + (R() - 0.5) * 0.5 + (vnoise(u * 5, w * 3, 5) - 0.5) * 0.45; return [light > 0.72 ? ink.light : light < 0.06 ? ink.dark : ink.base, light > 0.3 ? ink.light : ink.base]; }, { h: 145, reach: 4.4, nb: 4 });
    // a frame of gold, with a star in it
    const corners = [[0.08, 0.13], [0.92, 0.13], [0.92, 0.87], [0.08, 0.87], [0.08, 0.13]], R = rng(hash(key, 'star'));
    for (let k = 0; k < 4; k++) line(P, key + 'frame' + k, span(6, (t) => top(lerp(corners[k][0], corners[k + 1][0], t), lerp(corners[k][1], corners[k + 1][1], t))), size * 0.44, ink.gilt.base, ink.gilt.light, 205);
    for (let k = 0; k < 4; k++) { const a = (k * TAU) / 8, far = k % 2 ? 0.075 : 0.13; dash(P, [-1, 0, 1].map((t) => top(0.5 + t * Math.cos(a) * far * 0.7, 0.5 + t * Math.sin(a) * far)), size * 0.6, pick(ink.gilt.base, R), pick(ink.gilt.light, R), R, { h: 215, nb: 2, ridge: false }); }
  }
  // its pages, a little within the boards, and those
  fillPoly(P, [end(0, thick), end(1, thick), end(1, 0), end(0, 0)], ink.line[0], 80);
  cover(P, key + 'pages', (u, w) => end(lerp(0.03, 0.95, u), lerp(thick - board, board, w), inside), deep, thick - board * 2, size * 0.62, (u, w, R) => {
    const light = 1.05 - w * 0.6 - (w < 0.12 ? 0.8 : 0) - u * 0.25 + (R() - 0.5) * 0.7;
    return [light > 0.6 ? ink.pages.light : light > 0.1 ? ink.pages.base : [ink.pages.dark[0]], light > 0.4 ? ink.pages.base : ink.pages.dark];
  }, { h: 130, vary: 14, sway: 0.02, reach: 9, mix: 0.6 });
  line(P, key + 'upper', span(4, (u) => end(u, thick - board * 0.5)), board * 1.15, ink.light, ink.light, 190, 4);
  line(P, key + 'lower', span(4, (u) => end(u, board * 0.5)), board * 1.15, ink.base, ink.dark, 190, 4);
  paintBack(P, key, v, style, size * 1.06, ink, 0.55);
  line(P, key + 'rim', span(9, (u) => back(u, 0.03)), size * 0.5, ink.light, ink.light, 200);
  line(P, key + 'foot', span(9, (u) => back(u, 0.985)), size * 0.45, ink.line, NIGHT, 90);
  line(P, key + 'cap', span(4, (w) => back(0.992, lerp(0.06, 0.94, w))), size * 0.75, ink.dark, ink.base, 170, 4);
  if (last) for (const [name, at] of [['far', (t) => top(0.996, lerp(0.02, 0.98, t))], ['behind', (t) => top(lerp(0.01, 0.99, t), 0.01)]]) line(P, key + name, span(8, at), size * 0.7, ink.base, ink.light, 175, 4);
  line(P, key + 'joint', span(3, (w) => back(0.006, w)), size * 0.6, ink.light, GOLD.light, 200);
  if (ribbon) {
    const R = rng(hash(key, 'ribbon')), [x, y] = end(lerp(0.35, 0.6, R()), thick * 0.55, inside), hang = thick * lerp(1.1, 1.7, R());
    dash(P, [[x, y], [x - size * 0.9, y + hang * 0.3], [x - size * 0.4, y + hang * 0.7], [x - size * 1.2, y + hang]], size * 0.72, pick(RIBBON, R), hx('#f0a070'), R, { h: 220, nb: 3, ridge: false });
  }
}

/** The ribbons, light enough for a set of any colour, and the wax that holds them. */
function paintTie(P, key, { ribbons, seal: { at: [x, y], r, flat } }, size) {
  const wide = Math.max(1.7, size * 1.45), by = (points, d) => points.map(([a, b]) => [a + d, b + d]);
  for (const [i, points] of ribbons.entries()) {
    line(P, `${key}under${i}`, by(points, wide * 0.36), wide * 0.95, NIGHT, NIGHT, 85, 4);
    line(P, `${key}band${i}`, points, wide, BAND.base, BAND.light, 190, 4);
    line(P, `${key}light${i}`, by(points, -wide * 0.2), wide * 0.36, BAND.light, BAND.light, 225, 4);
  }
  const ring = (k, n = 14) => span(n, (t) => [x + Math.cos(t * TAU) * r * k, y + Math.sin(t * TAU) * r * k * flat]);
  // wax runs a little as it is pressed
  const blot = span(16, (t) => { const k = 1 + 0.13 * Math.sin(t * TAU * 3 + 1) + 0.06 * Math.sin(t * TAU * 5); return [x + Math.cos(t * TAU) * r * k, y + Math.sin(t * TAU) * r * k * flat]; });
  fillPoly(P, by(blot, r * 0.17), NIGHT[0], 70, 0.8);
  fillPoly(P, blot, WAX.base[0], 165);
  for (const [k, inks, over, broad, h] of [[0.84, WAX.base, WAX.light, 0.34, 200], [0.42, WAX.base, WAX.dark, 0.5, 130]]) line(P, `${key}wax${k}`, ring(k), r * broad, inks, over, h, 5);
  line(P, key + 'shine', ring(0.86).slice(7, 12), r * 0.18, WAX.light, BAND.light, 235, 5);
  if (r < 5) return;
  // the pocket of PostPock is pressed into it, which makes a good shield
  const pocket = (k) => [[-0.4, -0.34], [0.4, -0.34], ...span(8, (t) => [Math.cos(t * Math.PI) * 0.4, 0.04 + Math.sin(t * Math.PI) * 0.4])].map(([a, b]) => [x + a * k * r, y + b * k * r * flat]);
  fillPoly(P, pocket(1.12), WAX.dark[0], 90);
  fillPoly(P, pocket(0.94), WAX.light[0], 200);
  line(P, key + 'hem', span(2, (t) => [x + lerp(-0.3, 0.3, t) * r, y - 0.16 * r * flat]), r * 0.09, WAX.dark, WAX.base, 120);
}

/** The shadow of a set, to its right, on whatever it is on. */
function paintGround(P, seed, { pose, size, wide }, stroke, ink) {
  const flat = pose === 'lying';
  for (let i = 0; i < (flat ? 40 + size / 2 : 10 + wide / 3); i++) {
    const R = rng(hash(seed, 'ground', i)), a = R() * TAU, r = Math.sqrt(R());
    const [x, y] = flat ? [size * (0.15 + Math.cos(a) * r * 0.62), size * (Math.sin(a) * r * 0.17 - 0.16)] : [lerp(0, wide + size * 0.19, R()), lerp(0.1, size * 0.028, R())];
    dash(P, [[x - stroke * 3, y + 0.4], [x, y], [x + stroke * 3, y - 0.4]], stroke * (flat ? 1 : 0.7), pick(R() < 0.5 ? ink.dim.base : ink.dim.dark, R), pick(ink.dim.base, R), R, { h: 105, nb: 3, mix: 0.5 });
  }
}

/** Paint a set of so many volumes: every part of it by itself, side by side in the order of arrange, so that each can be moved on the page. → a canvas */
export function paintBooks({ S, pose, seed, count, size, tied, colour, shade, dusk }) {
  const { ground, volumes, tie, wide } = arrange(pose, seed, count, size, tied), ink = paintsOf(colour, shade, dusk), stroke = clamp(size / 32, 1.15, 4.7), style = seed % 4;
  const marked = Math.max(0, count - 1 - (seed % 2)), parts = [ground, ...volumes, ...(tie ? [tie] : [])].map((part) => {
    const P = new Painter(S, part.x, part.y, part.w, part.h), key = `${seed}/${part.nr}`;
    P.clear();
    if (part === ground) paintGround(P, seed, { pose, size, wide }, stroke, ink);
    else if (part === tie) paintTie(P, `${seed}/tie`, tie, stroke);
    else if (pose === 'lying') paintLying(P, key, part, style, stroke, ink, { last: part.nr === count - 1, ribbon: part.nr === marked || (count > 4 && part.nr === marked - 3) });
    else paintStanding(P, key, part, style, stroke, ink);
    return litCanvas(P, { relief: 0.02 });
  });
  const sheet = mk(parts.reduce((all, part) => all + part.width, 0), Math.max(...parts.map((part) => part.height))), c = sheet.getContext('2d');
  let x = 0;
  for (const part of parts) { c.drawImage(part, x, 0); x += part.width; }
  return sheet;
}

// ------------------------------------------------------------------ the shelf
/** How high the painting of a shelf is, for one of full size: seen from a little above, its upper side is the first 4 units, its front reaches to 10, and below it is its shadow. */
export const SHELF = 15;
/** Paint a shelf that is w long. scale: 1 is the full size · wood: hex · shade, dusk: see inksOf */
export function paintShelf(P, { w, seed, scale, wood, shade, dusk }) {
  const ink = inksOf(wood, shade, dusk), dim = inksOf(shade, shade, dusk);
  for (const [y, thick, inks, over, h, long] of [[12, 2.6, dim.base, dim.light, 90, 26], [2, 4.2, ink.light, ink.light, 160, 44], [7, 4.6, ink.base, ink.light, 140, 38], [4.4, 1.4, ink.light, [hx('#fffbee')], 200, 52], [9.8, 1.4, ink.dark, dim.dark, 110, 34]]) for (let x = 0; x < w;) {
    const R = rng(hash(seed, y, x | 0)), to = Math.min(w, x + long * lerp(0.6, 1.3, R())), at = (px) => [px, (y + (R() - 0.5) * 0.8) * scale];
    dash(P, [at(x), at((x + to) / 2), at(to)], thick * scale * lerp(0.85, 1.12, R()), pick(inks, R), pick(over, R), R, { h: h + R() * 24, nb: 3, mix: 0.5, ridge: false });
    x = Math.max(x + 1, to - long * 0.12);
    if (to >= w) break;
  }
}
