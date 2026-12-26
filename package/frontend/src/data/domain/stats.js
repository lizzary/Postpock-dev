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
  const out = [], sum = (f) => Object.fromEntries(COUNTED.map((k) => [k, f(k)]));
  if (!first) return out;
  // at noon, so that a day that is an hour shorter or longer is still one day
  for (let d = new Date(`${first}T12:00`), i = 0; keyOf(d) <= today; d.setDate(d.getDate() + 1), i++) {
    const own = known.get(keyOf(d)) ?? {}, last = out[i - 1], gone = out[i - 7];
    const now = sum((k) => own[k] ?? 0);
    out.push({ day: keyOf(d), ...now, week: sum((k) => now[k] + (last?.week[k] ?? 0) - (gone?.[k] ?? 0)), total: sum((k) => now[k] + (last?.total[k] ?? 0)) });
  }
  return out;
}

const MB = 1024 ** 2;
/** Files by size, the largest first. A file belongs to the first class whose `from` it reaches. */
export const SIZE_CLASSES = [{ id: 'huge', from: 500 * MB }, { id: 'large', from: 100 * MB }, { id: 'medium', from: 10 * MB }, { id: 'small', from: MB }, { id: 'tiny', from: 0 }];
export const sizeClassOf = (bytes) => SIZE_CLASSES.find((x) => bytes >= x.from).id;

/** PostPock is in use while it is in front and somebody has done something in the last few minutes. */
export const IDLE_AFTER = 5 * 60_000;
