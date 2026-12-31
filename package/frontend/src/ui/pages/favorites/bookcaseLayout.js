// How the bookcase at the top of the favorites page is divided for a window of some size, and where in it the favorites stand.
import { layShelves } from '../../art/land/bookcase.js';
import { hash, lerp, rng } from '../../art/starry/engine.js';

const WORDS = 372;                 // px on the left that belong to the words, where there is room beside them
const BAY = 224, SLIM = 195;       // px from one upright to the next, more or less. And on a phone
const ROW = 68, LOW = 57;          // px from one shelf to the next, more or less. And on a phone
const LARGE = 2.5;                 // so many times as high is one for large books, before which a favorite stands
const HEAD = 84, FOOT = 64;        // px from the edges of the painting to the boards those are between: clear of the top bar, and of where it melts into the page (.scene in Bookcase.module.css)
const OUTSIDE = 20;                // px the last uprights are beside the window on a phone: the shelves go on there
const SIDE = 9, OVER = 10;         // px that stay free on both sides of a favorite, and over it
const LIFT = 3;                    // px one of its lower corners is over the board at most
const LEAST = 240;                 // px: a window that is narrower than any phone only shows the left part of it

/**
 * size: { w (of the painting), h, shown (the width of the window), narrow (is it a phone: the words are over all of it), x0, x1 (where the content of the page begins
 * and ends), under (the lower end of the words) }
 * → { job: what is painted, shelves (see art/land/bookcase.js), places: those of them a favorite can stand on, from left to right }
 */
export function layBookcase({ w, h, shown, narrow, x0, x1, under }) {
  const seen = Math.max(LEAST, shown), foot = h - FOOT, top = Math.min(narrow ? under + 12 : HEAD, foot - 130);
  const rows = Math.max(0, Math.round((foot - top) / (narrow ? LOW : ROW) - LARGE)), row = Math.round((foot - top) / (rows + LARGE));
  const from = narrow ? -OUTSIDE : x0 + WORDS, to = narrow ? seen + OUTSIDE : x1 + 6, bays = Math.max(narrow ? 1 : 2, Math.round((to - from) / (narrow ? SLIM : BAY)));
  const place = { from, wide: Math.round((to - from) / bays), bays, top, foot, row, rows }, shelves = layShelves({ w, h, ...place });
  return {
    shelves,
    job: { ...place, lamp: { x: Math.round((from + to) / 2), y: Math.round(h * (narrow ? 0.66 : 0.44)), rx: Math.round(Math.max(300, (to - from) * 0.56)), ry: Math.round(h * (narrow ? 0.56 : 0.76)) } },
    places: shelves.filter((s) => s.large && s.bay >= 0 && s.bay < bays).map((s) => ({ ...s, x0: Math.max(4, s.x0), x1: Math.min(seen - 4, s.x1) })),
  };
}

/**
 * things: [{ item, shape (its proportions), rim (px of paper around it) }]. As many of them as there are places, from the first:
 * [{ item, rim, x, y, w, h (all without the rim), tilt (degrees), shelf }]
 */
export function setOut(things, places) {
  const n = Math.min(things.length, places.length), left = Math.floor((places.length - n) / 2);       // a few stand in the middle
  return things.slice(0, n).map(({ item, shape, rim }, i) => {
    const shelf = places[left + i], R = rng(hash('set out', item.id)), wide = shelf.x1 - shelf.x0 - 2 * (SIDE + rim), high = shelf.y1 - shelf.y0 - OVER - 2 * rim;
    const h = Math.round(Math.min(high * lerp(0.92, 1, R()), wide / shape)), w = Math.round(h * shape);
    // put there by hand: some of them stand on one corner
    const tilt = R() < 0.4 ? 0 : Math.round((Math.asin(((R() * 2 - 1) * LIFT) / (w + 2 * rim)) * 1800) / Math.PI) / 10;
    return { item, rim, x: Math.round(shelf.x0 + SIDE + rim + (wide - w) * R()), y: shelf.y1 - rim - h, w, h, tilt, shelf };
  });
}
