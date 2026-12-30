// Where everything is in the night over the days. One star for each day, a column for each week, Monday on top; under
// them the wind, as high as what the last seven days came to, and the land, as high as the total. All three share the
// days from left to right, and each has a height of its own. A house stands on the land for every snapshot.
import { swell } from '../../art/land/night.js';

export const RANGES = { half: 26, year: 53, all: Infinity };        // weeks
export const METRICS = ['posts', 'files', 'bytes', 'seconds', 'views'];

// The service supplies consecutive days in the database's time zone. Only the
// two chart curves need these rolling and cumulative values for each point.
export function chartDays(days) {
  const points = [];
  for (const day of days) {
    const week = {}, total = {}, previous = points.at(-1), leaving = points.at(-7);
    for (const metric of METRICS) {
      total[metric] = (previous?.total[metric] ?? 0) + day[metric];
      week[metric] = total[metric] - (leaving?.total[metric] ?? 0);
    }
    points.push({ ...day, week, total });
  }
  return points;
}

// px. The same for every range, so that nothing under them moves; Panorama.module.css leaves the room for all of it.
const ROW = 23, WIND = 48, HILL = 128, FADE = 96;
const NARROW = { ROW: 18, FADE: 124 };                                // on a phone, where the land carries the latest numbers
const noon = (day) => new Date(`${day}T12:00`);
const pad = (n) => String(n).padStart(2, '0');
const keyOf = (d) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
const daysApart = (a, b) => Math.round((b - a) / 86_400_000);

/**
 * days, snapshots: see api.stats.overview · metric: one of METRICS · range: one of RANGES
 * box: { w (the whole width), left, right (between them the days), top, narrow (little room) }
 * → { w, h, top, bottom (of the rows), cell, row, stars, houses, names, rows: [y of each weekday], wind, land, base, at(x, y), … }
 *   star: { i, day, value, x, y, d (its width, 0 for a day without) }; i counts from the first Monday
 *   house: { x, snapshots }; those that are too close to each other share one
 */
export function layNight({ days, snapshots }, metric, range, { w, left, right, top, narrow }) {
  const last = days.at(-1), end = noon(last?.day ?? keyOf(new Date())), monday = (d) => (d.getDay() + 6) % 7;
  const since = last ? Math.ceil((daysApart(noon(days[0].day), end) + 1 + 6 - monday(end)) / 7) : 0;
  const weeks = Math.max(RANGES.half, Math.min(RANGES[range], Math.max(since, RANGES.half)) || 0);
  const count = (weeks - 1) * 7 + monday(end) + 1, first = days.length - count;           // days[first + i] is day i
  const cell = (right - left) / weeks, row = narrow ? NARROW.ROW : ROW, bottom = top + 7 * row;
  const date = (i) => { const d = new Date(end); d.setDate(d.getDate() - (count - 1 - i)); return d; };
  const has = (i) => days[first + i] ?? null;
  const xOf = (i) => left + ((i + 0.5) / 7) * cell;                                       // of the day itself, for what is read along the way

  // ------------------------------------------------------------ stars
  const most = Math.max(0, ...days.slice(Math.max(0, first)).map((d) => d[metric])), widest = Math.min(row * 1.32, cell * 1.5, 34);
  const stars = [];
  for (let i = 0; i < count; i++) {
    const x = left + (Math.floor(i / 7) + 0.5) * cell, value = has(i)?.[metric] ?? 0, jolt = (n) => { const s = Math.sin((i + 1) * n) * 43758.5453; return s - Math.floor(s) - 0.5; };
    stars.push({
      i, day: keyOf(date(i)), value, x: x + jolt(12.9898) * Math.min(6, cell * 0.2), y: top + ((i % 7) + 0.5) * row + swell(x) + jolt(78.233) * 4,
      d: value && most ? Math.max(Math.min(4.5, widest * 0.6), widest * Math.sqrt(value / most)) : 0,
    });
  }

  // ------------------------------------------------------------ wind and land
  const step = Math.max(1, Math.round(count / 60)), every = [];
  for (let i = 0; i < count - 1; i += step) every.push(i);
  every.push(count - 1);
  const reach = Math.max(3, Math.round(count / 58)), gusts = every.map((i) => {
    let sum = 0, weight = 0;
    for (let j = -2 * reach; j <= 2 * reach; j++) { const day = has(i + j); if (i + j >= count || (!day && i + j >= 0)) continue; const k = Math.exp(-(j * j) / (reach * reach)); sum += (day?.week[metric] ?? 0) * k; weight += k; }
    return weight ? sum / weight : 0;
  });
  const windBase = bottom + 52 + WIND, base = windBase + 30 + HILL, strongest = Math.max(...gusts) || 1, all = last?.total[metric] || 1;
  const windOf = (v) => windBase - (v / strongest) * WIND, landOf = (v) => base - (v / all) * HILL;
  const totals = every.map((i) => has(i)?.total[metric] ?? 0), before = (totals[0] ?? 0) - (has(0)?.[metric] ?? 0);
  const edge = right + 26;                                                                // past today both level out
  const line = (values, y, start) => smoothly([[-40, y(start)], ...every.map((i, k) => [xOf(i), y(values[k])]), [edge, y(values.at(-1))], [w + 40, y(values.at(-1))]]);

  // ------------------------------------------------------------ houses
  const houses = [];
  for (const snapshot of snapshots) {
    const i = count - 1 - daysApart(noon(snapshot.createdAt.slice(0, 10)), end), x = xOf(i), near = houses.at(-1);
    if (i < 0 || i >= count) continue;
    if (near && x - near.x < (narrow ? 22 : 30)) near.snapshots.push(snapshot); else houses.push({ x, snapshots: [snapshot] });
  }

  return {
    w, h: base + (narrow ? NARROW.FADE : FADE), narrow, left, right, top, bottom, cell, row, weeks, count, stars, houses, windBase, base, metric,
    rows: Array.from({ length: 7 }, (_, k) => top + (k + 0.5) * row + swell(left - 20)),
    names: namesOf(date, weeks, count, left, cell, bottom),
    wind: line(gusts, windOf, gusts[0]), land: line(totals, landOf, Math.max(0, before)),
    xOf, day: has,
    /** The day at a point: in the rows the star, elsewhere the one straight above. null past the ends. */
    at(x, y) {
      const inRows = y > top - row && y < bottom + 26, column = Math.floor((x - left) / cell);
      if (x < left - cell / 2 || x > right + cell / 2) return null;
      const i = inRows ? Math.min(weeks - 1, Math.max(0, column)) * 7 + Math.min(6, Math.max(0, Math.floor((y - top - swell(x)) / row))) : Math.floor(((x - left) / cell) * 7);
      return i < 0 ? 0 : i >= count ? (inRows && i >= count + 7 ? null : count - 1) : i;
    },
  };
}

/** A smooth line through points that never goes beyond them (monotone cubic), every few px: [[x, y], …]. */
function smoothly(points) {
  const n = points.length, rise = points.slice(1).map(([x, y], i) => (y - points[i][1]) / (x - points[i][0]));
  const slope = points.map((_, i) => {
    const a = rise[i - 1] ?? rise[i], b = rise[i] ?? rise[i - 1];
    return a * b <= 0 ? 0 : (2 * a * b) / (a + b);
  });
  const out = [points[0]];
  for (let i = 0; i < n - 1; i++) {
    const [x0, y0] = points[i], [x1, y1] = points[i + 1], w = x1 - x0, steps = Math.max(1, Math.round(w / 9), Math.round(Math.abs(y1 - y0) / 5));
    for (let k = 1; k <= steps; k++) {
      const t = k / steps, t2 = t * t, t3 = t2 * t;
      out.push([x0 + w * t, y0 * (2 * t3 - 3 * t2 + 1) + slope[i] * w * (t3 - 2 * t2 + t) + y1 * (3 * t2 - 2 * t3) + slope[i + 1] * w * (t3 - t2)]);
    }
  }
  return out;
}

/** What is written under the days, as much as there is room for: [{ date, x, y, as: 'month' | 'monthYear' | 'year' }]. */
function namesOf(date, weeks, count, left, cell, bottom) {
  const month = cell * 4.35, every = month >= 30 ? 1 : month >= 11 ? 3 : 12 * Math.ceil(38 / (12 * month)), out = [];      // months from one name to the next
  let free = -Infinity, last = null;
  for (let c = 0; c < weeks && c * 7 < count; c++) {
    const d = date(c * 7), n = d.getFullYear() * 12 + d.getMonth(), x = left + c * cell;
    if (n === last) continue;
    const begins = last !== null || d.getDate() <= 7;
    last = n;
    if (!begins || n % every || x < free) continue;
    const as = every >= 12 ? 'year' : d.getMonth() === 0 || (!out.length && every * month >= 62) ? 'monthYear' : 'month';
    out.push({ date: d, x, y: bottom + 6 + swell(x), as });
    free = x + { month: 34, monthYear: 84, year: 38 }[as];
  }
  return out;
}
