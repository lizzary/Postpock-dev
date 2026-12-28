// Statistics: how single days add up, the sizes files are sorted into, and what counts as time in use.

/** What is counted for every day. posts, files and bytes: saved that day · seconds: in use · views: posts opened. */
const COUNTED = ['posts', 'files', 'bytes', 'seconds', 'views'];

const pad = (n) => String(n).padStart(2, '0');
const keyOf = (d) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;

/**
 * Days in a row without gaps, from the first one on record to `today` ('YYYY-MM-DD').
 * days: [{ day, …what was counted }], in any order → [{ day, …COUNTED, week, total }] with the sums, each { …COUNTED },
 * of the seven days that end there (week) and of everything up to there (total)
 */
export function daySeries(days, today) {
  const known = new Map(days.map((x) => [x.day, x])), first = [...known.keys()].sort()[0];
  const out = [];
  if (!first) return out;
  // at noon, so that a day that is an hour shorter or longer is still one day
  for (let d = new Date(`${first}T12:00`); keyOf(d) <= today; d.setDate(d.getDate() + 1)) {
    out.push(known.get(keyOf(d)) ?? { day: keyOf(d) });
  }
  return runningDays(out);
}

// The API supplies consecutive dates in the server's time zone. The two
// curves of the panorama are drawn over those exact labels.
export function runningDays(days) {
  const out = [], sum = (f) => Object.fromEntries(COUNTED.map((k) => [k, f(k)]));
  for (const own of days) {
    const now = sum((k) => own[k] ?? 0), last = out.at(-1), gone = out.at(-7);
    out.push({ day: own.day, ...now, week: sum((k) => now[k] + (last?.week[k] ?? 0) - (gone?.[k] ?? 0)), total: sum((k) => now[k] + (last?.total[k] ?? 0)) });
  }
  return out;
}

const MB = 1024 ** 2;
/** Files by size, the largest first. A file belongs to the first class whose `from` it reaches. */
export const SIZE_CLASSES = [{ id: 'huge', from: 500 * MB }, { id: 'large', from: 100 * MB }, { id: 'medium', from: 10 * MB }, { id: 'small', from: MB }, { id: 'tiny', from: 0 }];
export const sizeClassOf = (bytes) => SIZE_CLASSES.find((x) => bytes >= x.from).id;

/** PostPock is in use while it is in front and somebody has done something in the last few minutes. */
export const IDLE_AFTER = 5 * 60_000;
