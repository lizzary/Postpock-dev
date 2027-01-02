// Hanging the wall: files in rows of the same number, in reading order. In their own proportions the files of a row are as
// high as it takes for the row to be as wide as the wall; cropped, all are squares. What comes from one post hangs
// closer together, under its title.

import { postAt } from './plan.js';

const GAP = 6, APART = 18;       // px between the files of a post, and between posts
const BELOW = 16, TITLE = 28;    // px under a row, and for the titles over it
const NARROWEST = 0.38, WIDEST = 2.8;          // what is longer still is shown whole on a ground of its own
const USUAL = 1.15;              // proportions a row is counted on that has too few files to go by
const LIKELY = [0.72, 1.4, 1, 0.75, 1.5, 0.8, 1.3];           // such as they come, for a place that is kept for some
const HEAD = 48, BETWEEN = 34;   // px: the heading of a wall, and what is between two walls

export const proportionsOf = (file) => (file?.width && file.height ? file.width / file.height : 1);
export const isExtreme = (ratio) => ratio < NARROWEST || ratio > WIDEST;

/**
 * files: [{ ratio, post }]: what has the same `post` belongs together · tallest: the most a row may be high
 * → { height, rows: [{ y, h, from, to }], tiles: [{ x, y, w, h }] for every file, titles: [{ at, to, x, y, w }] from file `at` to `to` }
 */
export function layWall(files, { width, columns, crop, titled, tallest }) {
  const out = { height: 0, rows: [], tiles: [], titles: [] };
  let y = 0;
  for (let first = 0; first < files.length; first += columns) {
    const row = files.slice(first, first + columns);
    const gaps = row.map((f, i) => (!i ? 0 : !crop && titled && f.post !== row[i - 1].post ? APART : GAP));
    const shares = row.map((f) => (crop ? 1 : Math.min(WIDEST, Math.max(NARROWEST, f.ratio)))), sum = shares.reduce((a, b) => a + b, 0);
    let h = crop ? (width - (columns - 1) * GAP) / columns : (width - gaps.reduce((a, b) => a + b, 0)) / sum;
    // a row that is not full is not blown up to the width of the wall
    if (!crop && row.length < columns) h = Math.min(h, out.rows.at(-1)?.h ?? (width - (columns - 1) * GAP) / (columns * USUAL));
    h = Math.min(h, tallest);
    if (titled) y += TITLE;
    let x = 0;
    row.forEach((f, i) => {
      x += gaps[i];
      const left = Math.round(x), right = Math.min(width, Math.round(x + shares[i] * h)), last = out.titles.at(-1);
      out.tiles.push({ x: left, y, w: right - left, h: Math.round(h) });
      if (i && f.post === row[i - 1].post) Object.assign(last, { to: first + i, w: right - last.x });
      else out.titles.push({ at: first + i, to: first + i, x: left, y: y - TITLE, w: right - left });
      x += shares[i] * h;
    });
    out.rows.push({ y, h, from: first, to: first + row.length });
    y += Math.round(h) + BELOW;
  }
  out.height = Math.max(0, y - BELOW);
  return out;
}

/**
 * All walls of a page, one under the other. sections: see layPage · headed: each has a heading · gone: a Set of files that are not in the
 * library any more · hang: see layWall
 * → { height, walls: [{ …section, y, height, head (px for its heading), files: [{ i (its place in the list), ratio, post }], laid: see layWall }] }
 */
export function layWalls(found, sections, { headed, gone, ...hang }) {
  const { ids, ratios, starts } = found, head = headed ? HEAD : 0;
  let y = 0;
  const walls = sections.map((section) => {
    const { from, to, rows } = section, files = [];
    if (rows) for (let k = 0; k < rows * hang.columns; k++) files.push({ i: -1, ratio: LIKELY[k % LIKELY.length], post: k });
    else for (let i = from, { k: post } = postAt(found, from); i < to; i++) {
      if (starts[post + 1] === i) post++;
      if (!gone.has(ids[i])) files.push({ i, ratio: ratios[i] || 1, post });
    }
    const laid = layWall(files, hang), wall = { ...section, y, height: head + laid.height, head, files, laid };
    y += wall.height + BETWEEN;
    return wall;
  });
  return { height: Math.max(0, y - BETWEEN), walls };
}

/** Where the i-th file of the list hangs: { top, height } in px from the top of the first wall; null if it is not on the page. */
export function placeIn({ walls }, i) {
  const wall = walls.find((w) => i >= w.from && i < w.to), k = wall ? wall.files.findIndex((f) => f.i === i) : -1;
  if (k < 0) return null;
  const { y, h } = wall.laid.tiles[k];
  return { top: wall.y + wall.head + y, height: h };
}

/** Which files of a wall are in the rows between two heights: [first, last + 1]. */
export function filesBetween({ y, head, laid: { rows } }, [from, to]) {
  const top = y + head;
  let lo = 0, hi = rows.length;
  while (lo < hi) { const mid = (lo + hi) >> 1; if (top + rows[mid].y + rows[mid].h < from) lo = mid + 1; else hi = mid; }
  let end = lo;
  while (end < rows.length && top + rows[end].y < to) end++;
  return lo < end ? [rows[lo].from, rows[end - 1].to] : [0, 0];
}

/** The file next to file i in a direction ('ArrowLeft' …), as the wall hangs; i itself at its edges. */
export function neighbour({ tiles, rows }, i, key) {
  if (key === 'ArrowLeft') return Math.max(0, i - 1);
  if (key === 'ArrowRight') return Math.min(tiles.length - 1, i + 1);
  const from = tiles[i], row = rows.findIndex((r) => r.y === from.y) + (key === 'ArrowDown' ? 1 : -1);
  if (!rows[row]) return i;
  const middle = from.x + from.w / 2, off = (t) => Math.abs(t.x + t.w / 2 - middle);
  return tiles.reduce((best, t, k) => (t.y === rows[row].y && (best < 0 || off(t) < off(tiles[best])) ? k : best), -1);
}
