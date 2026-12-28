// What the favorites page is set to, and where each of them hangs: in rows as wide as the wall, all about as high as was asked for.
import { cameBack } from '../../../app/router.jsx';
import { libraryActions, onDataEvent } from '../../../bridge/index.js';
import { fuzzyHabit } from '../../lib/habit.js';

export const FIELDS = [['title', 'text'], ['body', 'file'], ['image', 'image'], ['files', 'archive'], ['notes', 'note']];
export const SORTS = ['added-desc', 'added-asc', 'published-desc', 'author', 'name', 'custom'];

// ------------------------------------------------------------------ what is looked for
const opened = () => ({ text: '', fields: Object.fromEntries(FIELDS.map(([id]) => [id, true])), fuzzy: fuzzyHabit.get(), like: null, platforms: [], authors: [], kind: null });
let kept = null;                 // where somebody left it: back and forward find it again
onDataEvent((topic) => { if (topic === 'reset') kept = null; });
export function keep(state) {
  const previous = kept?.like?.url;
  kept = state;
  if (previous && previous !== state.like?.url) libraryActions.releaseImage(previous);
}
export const arrive = () => (cameBack() && kept) || opened();
export const isNarrowed = (s) => !!(s.text.trim() || s.like || s.kind || s.platforms.length || s.authors.length);

// ------------------------------------------------------------------ rows
const HEIGHTS = [104, 132, 166, 206, 254, 318];
export const SIZES = HEIGHTS.length;
/** size: as it was chosen, 1–6; null for what suits the width */
export const sizeFor = (size, width) => size ?? (width < 640 ? 2 : 4);
export const TITLES = 46;        // px under each for what it is called
const GAP = 18, UNDER = 20;      // px between two of them, and under a row
const NARROWEST = 0.68, WIDEST = 2.1;

/** Proportions to hang something in. What has none of its own is a square, or a sheet of paper. */
export function shapeOf(x) {
  const { width, height } = x.type === 'post' ? x.cover ?? {} : x;
  const ratio = width && height ? width / height : x.type === 'post' ? 1.6 : x.kind ? 1 : 0.8;
  return Math.min(WIDEST, Math.max(NARROWEST, ratio));
}

/** shapes: the proportions of each, in order → { height, rows: [{ y, h }], tiles: [{ x, y, w, h }] }, h without what is written under it */
export function layRows(shapes, { width, size, titled }) {
  const high = HEIGHTS[size - 1], under = (titled ? TITLES : 0) + UNDER, out = { height: 0, rows: [], tiles: [] };
  let row = [], sum = 0, y = 0;
  const heightOf = (n, all) => (width - GAP * (n - 1)) / all;
  const hang = (h, full) => {
    let x = 0;
    row.forEach((shape, i) => {
      const left = Math.round(x), right = full && i === row.length - 1 ? width : Math.round(x + shape * h);
      out.tiles.push({ x: left, y, w: right - left, h: Math.round(h) });
      x += shape * h + GAP;
    });
    out.rows.push({ y, h: Math.round(h) });
    y += Math.round(h) + under;
    row = []; sum = 0;
  };
  for (const shape of shapes) {
    // does it come nearer to the height that was asked for with this one, or without it?
    if (row.length && heightOf(row.length + 1, sum + shape) < high && heightOf(row.length, sum) / high < high / heightOf(row.length + 1, sum + shape)) hang(heightOf(row.length, sum), true);
    row.push(shape);
    sum += shape;
  }
  // the last row is not blown up to the whole width
  if (row.length) { const h = heightOf(row.length, sum); hang(Math.min(h, high * 1.08), h <= high * 1.08); }
  out.height = Math.max(0, y - UNDER);
  return out;
}
