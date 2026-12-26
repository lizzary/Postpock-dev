// What is drawn on a picture: strokes as a soft pencil leaves them, thinner where the hand was quick and at both ends.

export const PENS = { yellow: '#ffd766', red: '#ff7d6b', blue: '#74cdf4', white: '#fffaf0' };
export const PEN_WIDTH = 4.6;    // px on the screen, whatever the picture is zoomed to while it is drawn

/** Cut the corners of a line, which rounds them. */
function soften(pts) {
  if (pts.length < 3) return pts;
  const out = [pts[0]];
  for (let i = 0; i < pts.length - 1; i++) {
    const [a, b] = [pts[i], pts[i + 1]], at = (t) => [a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t, a[2] + (b[2] - a[2]) * t];
    out.push(at(0.25), at(0.75));
  }
  return [...out, pts.at(-1)];
}

/**
 * The outline of a mark ({ points: [x, y, …] as shares, width as a share of the width }) on a picture of W × H, as an SVG path.
 */
export function strokePath({ points, width }, W, H) {
  const w = width * W, raw = [];
  for (let i = 0; i < points.length; i += 2) {
    const x = points[i] * W, y = points[i + 1] * H, last = raw.at(-1), step = last ? Math.hypot(x - last[0], y - last[1]) : 0;
    if (last && step < w * 0.12) continue;
    // far from the point before: the hand was quick there, and pressed less
    raw.push([x, y, last ? last[2] * 0.6 + 0.4 * (1 - Math.min(0.5, step / (w * 16))) : 0.9]);
  }
  if (raw.length < 2) { const [x, y] = raw[0] ?? [0, 0], r = w * 0.75; return `M${x - r} ${y}a${r} ${r} 0 1 0 ${2 * r} 0a${r} ${r} 0 1 0 ${-2 * r} 0Z`; }
  const pts = soften(soften(raw)), along = [0];
  for (let i = 1; i < pts.length; i++) along.push(along[i - 1] + Math.hypot(pts[i][0] - pts[i - 1][0], pts[i][1] - pts[i - 1][1]));
  const total = along.at(-1), run = Math.min(total * 0.35, w * 7);
  const left = [], right = [];
  pts.forEach(([x, y, press], i) => {
    const a = pts[Math.max(0, i - 1)], b = pts[Math.min(pts.length - 1, i + 1)], dx = b[0] - a[0], dy = b[1] - a[1], l = Math.hypot(dx, dy) || 1;
    const end = Math.min(1, 0.3 + (0.7 * Math.min(along[i], total - along[i])) / (run || 1)), r = (w / 2) * press * end * 1.16;
    left.push([x - (dy / l) * r, y + (dx / l) * r]);
    right.push([x + (dy / l) * r, y - (dx / l) * r]);
  });
  const f = ([x, y]) => `${x.toFixed(1)} ${y.toFixed(1)}`;
  return `M${left.map(f).join('L')}L${right.reverse().map(f).join('L')}Z`;
}

/** The box around some marks, in shares: { x0, y0, x1, y1 }, or null without any. */
export function boundsOf(marks) {
  const xs = marks.flatMap((m) => m.points.filter((_, i) => i % 2 === 0)), ys = marks.flatMap((m) => m.points.filter((_, i) => i % 2));
  return xs.length ? { x0: Math.min(...xs), y0: Math.min(...ys), x1: Math.max(...xs), y1: Math.max(...ys) } : null;
}
