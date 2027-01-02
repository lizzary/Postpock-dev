// What a key reaches, as streams that run from the database on the left to the assistant on the right. Every author is a
// strand, as wide as there are posts, and the strands of a platform run side by side in its colour. They pass three gates:
// at the first one only the platforms in the scope go on, at the second one the authors in it, and at the third one all of
// them do as soon as something may be done with posts. What does not go on dries up before the gate.

const GAP = 7;                      // px between two platforms
const CLOSER = [1, 0.7, 0.5, 0];    // …and how much of that is left in each part: on the way to the assistant they become one stream
const LEAST = 12;                   // px: how wide together is what gets through, however little that is
const BEND = [118, 26];             // px before and behind a gate in which the strands move to their new places

/**
 * The strands, in the order of the page: { id, platform (its index), width (how much there is, without a unit), empty }.
 * A platform without authors has one of its own, under its ID.
 */
export function strandsOf({ platforms, authors }) {
  const own = Map.groupBy(authors, (a) => a.platformId);
  return platforms.flatMap((p, platform) => own.get(p.id)?.map((a) => ({ id: a.id, platform, width: Math.sqrt(1 + (a.postCount ?? 0)), empty: false })) ?? [{ id: p.id, platform, width: 0.8, empty: true }]);
}

/** How much of a strand there is in the four parts between the gates. open: how far each gate is open for it (0–1) */
const shares = ([a, b, c]) => [1, a, a * b, a * b * c];

/**
 * Where the strands are in each of the four parts: [{ y, h } × 4] for each, their upper edge and their width in px.
 * strands: with `open`, see shares · y0, y1: what there is room for
 */
export function lay(strands, { y0, y1 }) {
  const room = y1 - y0, count = new Set(strands.map((s) => s.platform)).size, gap = Math.min(GAP, (room * 0.3) / Math.max(1, count - 1));
  const unit = (Math.min(1, 0.3 + 0.08 * strands.length) * room - gap * (count - 1)) / (strands.reduce((sum, s) => sum + s.width, 0) || 1);
  const out = strands.map(() => []), parts = strands.map((s) => shares(s.open));
  for (let part = 0; part < CLOSER.length; part++) {
    const sum = strands.reduce((total, s, i) => total + s.width * parts[i][part] * unit, 0), scale = sum > 0 ? Math.max(1, LEAST / sum) : 1;
    // behind a platform that does not get here is no gap either
    const there = new Map();
    strands.forEach((s, i) => there.set(s.platform, Math.max(there.get(s.platform) ?? 0, parts[i][part])));
    const gaps = [...there.values()], between = gap * CLOSER[part], tall = sum * scale + between * Math.max(0, gaps.reduce((a, b) => a + b, 0) - Math.max(0, ...gaps));
    let y = (y0 + y1 - tall) / 2, last = null;
    strands.forEach((s, i) => {
      if (last !== null && last !== s.platform) y += between * there.get(last);
      last = s.platform;
      const h = s.width * parts[i][part] * unit * scale;
      out[i].push({ y, h });
      y += h;
    });
  }
  return out;
}

const smooth = (t) => { const x = Math.min(1, Math.max(0, t)); return x * x * (3 - 2 * x); };
/** The upper edge and the width of a strand at x. parts: what lay gives for it · gates: the three of them, in px */
export function at(parts, gates, x) {
  let { y, h } = parts[0];
  for (let i = 0; i < gates.length; i++) {
    const t = smooth((x - gates[i] + BEND[0]) / (BEND[0] + BEND[1]));
    if (t === 0) break;
    y += (parts[i + 1].y - y) * t;
    h += (parts[i + 1].h - h) * t;
  }
  return { y, h };
}
/** The long waves they all run in. */
export const swell = (x) => 7 * Math.sin(x / 118 + 0.6) + 2.6 * Math.sin(x / 47 + 2);
/** Where the middle of a strand is at x. */
export const middle = (parts, gates, x) => { const { y, h } = at(parts, gates, x); return y + h / 2 + swell(x); };

/**
 * Places side by side for a few things that ride on the streams, so that those on neighbouring strands are far from each
 * other. from, to: px → x for the i-th of n
 */
export function placed(i, n, from, to) {
  const half = n >> 1, slot = n < 4 ? i : i < half ? 2 * i + 1 : 2 * (i - half);
  return from + (slot + 0.5) * ((to - from) / n);
}
