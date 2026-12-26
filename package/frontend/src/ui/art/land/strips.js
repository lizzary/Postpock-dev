// How a field is divided: one strip for each part, side by side across the longer side of the field. The cuts between
// them lean a little, all by the same angle and each about its own middle, so that every strip keeps exactly the share
// of the field it stands for. The painter plants the strips, and the page finds them again under the pointer.

/** How far the strokes may reach over the edge of a field, in units. */
export const EDGE = 4;

/** field: { w, h, seed, strips: [{ value }] } → its division, for the functions below. */
export function divide({ w, h, seed, strips }) {
  const wide = w >= h, length = wide ? w : h, depth = wide ? h : w;
  const total = strips.reduce((sum, x) => sum + x.value, 0) || 1;
  let at = 0;
  const cuts = strips.slice(0, -1).map((x) => (at += (x.value / total) * length));
  // no more lean than the first and the last strip have room for
  const room = cuts.length ? Math.min(cuts[0], length - cuts.at(-1)) : 0;
  const lean = Math.min(0.3, (1.6 * room) / depth) * (seed & 1 ? 1 : -1);
  return { w, h, wide, length, depth, cuts, lean };
}

/** The strip at a point of the field. */
export function stripAt({ wide, depth, cuts, lean }, x, y) {
  const along = (wide ? x : y) - lean * ((wide ? y : x) - depth / 2);
  let i = 0;
  while (i < cuts.length && along > cuts[i]) i++;
  return i;
}

/** The outline of a strip: [[x, y] × 4]. */
export function stripShape({ wide, length, depth, cuts, lean }, i) {
  const edge = (cut, side) => (cut == null ? null : cut + lean * side * (depth / 2));
  const from = (side) => edge(cuts[i - 1], side) ?? 0, to = (side) => edge(cuts[i], side) ?? length;
  const pts = [[from(-1), 0], [to(-1), 0], [to(1), depth], [from(1), depth]];
  return wide ? pts : pts.map(([a, b]) => [b, a]);
}

/** Which way a strip runs, as an angle. */
export const heading = ({ wide, lean }) => (wide ? Math.PI / 2 - Math.atan(lean) : Math.atan(lean));
