// How a comparison is divided. The bar at the top and the text below it are both made of these stretches, so that every block
// on the one is exactly one piece of the other.

/** What a change is, for its colour: what is moved or only laid out in another way is neither more nor less. */
const TONE = { changed: 'changed', removed: 'removed', added: 'added', away: 'moved', here: 'moved', format: 'format' };
const AROUND = 2;                // lines that stay beside a change, so that one can see where it is
const FOLDED = 4;                // fewer than these in a row are not worth folding away

const sizeOf = (line) => (!line ? 0 : line.type === 'media' ? 90 : Math.max(14, Math.min(900, line.text?.length ?? 14)));

/** Neighbouring rows of one colour (see diffPosts). → [{ tone: null if they are the same on both sides, rows, size: for its share of the bar }] */
export function divide(rows) {
  const out = [];
  for (const row of rows) {
    const tone = TONE[row.kind] ?? null, size = Math.max(sizeOf(row.before), sizeOf(row.after)), last = out.at(-1);
    if (last?.tone === tone) { last.rows.push(row); last.size += size; }
    else out.push({ tone, rows: [row], size });
  }
  return out;
}

/** An unchanged stretch: [what stays beside the change before it, what is folded away, what stays beside the one after it]. first, last: there is no change on that side */
export function fold(rows, first, last) {
  const from = first ? 0 : AROUND, to = rows.length - (last ? 0 : AROUND);
  return to - from < FOLDED ? [rows, [], []] : [rows.slice(0, from), rows.slice(from, to), rows.slice(to)];
}
