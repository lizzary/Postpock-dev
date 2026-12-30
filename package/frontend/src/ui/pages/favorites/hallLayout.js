// How the library at the top of the favorites page is laid out for a window of some size, and how what looks out from behind its books is placed.
import { heightsOf, layRow } from '../../art/land/hall.js';
import { clamp, hash, lerp, rng } from '../../art/starry/engine.js';

const PLACE = 116, SMALL = 70;   // px of the row that each of the things behind it has at least, and on a phone
const APART = 24;                // px between two of them, when there are few
const MOST = 8;
const HELD = 18, LITTLE = 9;     // px that the books hide of each at least, so far it can come up. And on a phone
const LABEL = 84;                // px from its left side in which something may be written on one
const GLOW = 62;                 // px over the flame of the candle that are still in its light
const LEAST = 240;               // px: a window that is narrower than any phone only shows the left part of it
/** px something has to go down until nothing of it looks out any more. */
export const hidden = (peek) => Math.round(peek + 34);

/**
 * size: { w (of the painting), h, shown (the width of the window), x0, x1 (where the content of the page begins and ends), under (the lower end of the words) }
 * → { narrow, hall, row (what is painted behind them and before them, see art/land/hall.js), front: { x, y, w, h }: the place of the latter, desk: what stands there (see layRow), foot: how
 * high, room: { x0, x1, top }: where things can look out, and how high, up: how far one comes up that is pointed at }
 */
export function layHall({ w, h, shown, x0, x1, under }) {
  const narrow = shown < 760, roomy = !narrow && x1 - x0 > 980, edge = h - (narrow ? 84 : 104), foot = edge + (narrow ? 12 : 20);
  // the window is between the words and the books where there is room for that, and otherwise partly behind them
  const moon = narrow ? { x: Math.round(shown * 0.77), half: 44 } : { x: x0 + (roomy ? 421 : 362), half: roomy ? 66 : 54 };
  const to = Math.max(LEAST, x1), place = { from: narrow ? -44 : x0 + (roomy ? 490 : 372), to, foot, tall: narrow ? 88 : Math.round(clamp(h * 0.285, 118, 150)), narrow, reach: Math.round(clamp(shown * 0.3, 130, 315)) };
  const desk = layRow(place), { books, candle } = desk, last = books.at(-1), from = Math.floor(books[0].x), y = Math.floor(Math.min(foot - place.tall * 1.08, candle.y - candle.tall - GLOW));
  return {
    narrow, desk, foot, up: narrow ? LITTLE : HELD,
    hall: { edge, moon, open: roomy ? { x: moon.x - 2, y: foot - 10, half: 54 } : null, near: !narrow, row: { x0: from, x1: to, foot }, candle },
    row: { moon: { x: moon.x }, place },
    front: { x: Math.max(0, from - 6), y, w: to + 10 - Math.max(0, from - 6), h: foot + 8 - y },
    room: { x0: narrow ? 14 : from + 30, x1: last.x + last.wide - 12, top: narrow ? under + 16 : 92 },
  };
}

/**
 * things: [{ item, shape (its proportions) }]. As many of them as there is room for, from the first: [{ item, x, y, w, h, tilt (degrees), peek (px that look out), clear (px from
 * its lower edge from which on what is written on it can be read) }]
 */
export function lookOut(things, { narrow, desk, foot, up, room: { x0, x1, top } }) {
  const n = Math.min(things.length, MOST, Math.max(1, Math.floor((x1 - x0) / (narrow ? SMALL : PLACE)))), widest = Math.min(narrow ? 156 : 278, x1 - x0, ((x1 - x0) / n) * 1.5);
  const some = things.slice(0, n).map(({ item, shape }) => { const R = rng(hash('tuck', item.id)); return { item, shape, R, most: Math.min((narrow ? 118 : 178) * lerp(0.98, 1.1, R()) * Math.sqrt(shape), widest) }; });
  // each of them covers as much of the next one as any other does
  const all = some.reduce((sum, x) => sum + x.most, 0), gap = n > 1 ? Math.min(APART, (x1 - x0 - all) / (n - 1)) : 0;
  let next = (x0 + x1 - all - gap * (n - 1)) / 2;
  return some.map(({ item, shape, R, most }) => {
    const from = clamp(next + (R() - 0.5) * 12, x0, x1 - most), tilt = (R() - 0.5) * 11, sag = Math.sin((Math.abs(tilt) * Math.PI) / 180) / 2;
    next += most + gap;
    // its lower corners stay behind the books, however it leans, and however low those are there
    const edge = foot - heightsOf(desk, from, from + most).low, held = most * sag + up, h = Math.min(most / shape, (edge + held - top) * lerp(0.92, 1, R())), w = h * shape, peek = h - held, x = from + (most - w) / 2;
    const clear = Math.max(0, edge + held - foot + heightsOf(desk, x, x + LABEL).high);
    return { item, x: Math.round(x), y: Math.round(edge - peek), w: Math.round(w), h: Math.round(h), tilt: Math.round(tilt * 10) / 10, peek: Math.round(peek), clear: Math.round(clear) };
  });
}
