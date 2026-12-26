// Hanging the wall: files in rows of the same number, in reading order. In their own proportions the files of a row are as
// high as it takes for the row to be as wide as the wall; cropped, all are squares. What comes from one post hangs
// closer together, under its title.

const GAP = 6, APART = 18;       // px between the files of a post, and between posts
const BELOW = 16, TITLE = 28;    // px under a row, and for the titles over it
const NARROWEST = 0.38, WIDEST = 2.8;          // what is longer still is shown whole on a ground of its own
const USUAL = 1.15;              // proportions a row is counted on that has too few files to go by

export const proportionsOf = (file) => (file?.width && file.height ? file.width / file.height : 1);
export const isExtreme = (ratio) => ratio < NARROWEST || ratio > WIDEST;

/**
 * files: [{ ratio, post }]: what has the same `post` belongs together · tallest: the most a row may be high
 * → { height, rows: [{ y, h }], tiles: [{ x, y, w, h }] for every file, titles: [{ at, to, x, y, w }] from file `at` to `to` }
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
    out.rows.push({ y, h });
    y += Math.round(h) + BELOW;
  }
  out.height = Math.max(0, y - BELOW);
  return out;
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
