// How far back a status check reads, by the day posts were published. Usually only what is new is wanted, and going through
// the whole history of an author for that takes long. A range is one of these, or { from, to }: days ('YYYY-MM-DD') that both
// count, and without `to` everything up to now.
//
//   last      what came after each author was last checked, and everything of those who never were
//   d7, d30   the last 7 or 30 days, today included
//   all       everything
export const CHECK_RANGES = ['last', 'd7', 'd30', 'all'];
const LENGTH = { d7: 7, d30: 30 };

// Counted in UTC, where no day is shorter or longer than the others.
function back(day, n) {
  const date = new Date(day + 'T00:00Z');
  date.setUTCDate(date.getUTCDate() - n);
  return date.toISOString().slice(0, 10);
}

/** The days of a range, { from, to }. Null for 'all', and for 'last', where they differ between authors. today: 'YYYY-MM-DD' */
export const daysOf = (range, today) => (typeof range === 'object' ? range : LENGTH[range] ? { from: back(today, LENGTH[range] - 1) } : null);

/** Was a post published on these days? publishedAt: a date and time of the database, '' if the platform has not told */
export function isWithin({ from, to }, publishedAt) {
  const day = publishedAt.slice(0, 10);
  return day >= from && (!to || day <= to);
}
