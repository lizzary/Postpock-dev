/** The outline of a recording as `n` bars, 0–1. Drawn from its id: the real one would take reading the whole file. */
export function waveOf(id, n) {
  let h = [...String(id)].reduce((a, c) => (a * 33 + c.charCodeAt(0)) >>> 0, 5381);
  return Array.from({ length: n }, (_, i) => { h = (h * 1664525 + 1013904223) >>> 0; return 0.25 + 0.75 * Math.abs(Math.sin(i * (26.6 / n))) * (0.45 + 0.55 * (h / 4294967296)); });
}
