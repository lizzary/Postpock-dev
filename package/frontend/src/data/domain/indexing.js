// Indexing: what can be indexed, how the parts of a post add up, and when the automatic rules speak up.
//
//   text index    the post itself (title, author name and text) and the documents in it; fuzzy search looks here
//   image index   the pictures in it; search by image looks here
// Any other file is only ever found by its name. Keyword search needs neither index: it follows the library by itself.

const DOCUMENTS = ['txt', 'pdf', 'docx', 'xlsx', 'pptx', 'odt', 'html', 'htm', 'epub'];
const PICTURES = ['jpg', 'jpeg', 'png', 'webp', 'gif', 'bmp', 'tif', 'tiff', 'avif'];
const KIND = new Map([...DOCUMENTS.map((e) => [e, 'text']), ...PICTURES.map((e) => [e, 'image'])]);
/** The index a file goes into: 'text' | 'image', or null when it cannot be indexed. */
export const indexKindOf = (ext) => KIND.get(String(ext).toLowerCase()) ?? null;

/**
 * How a post stands as a whole, from the status of the post itself and those of its files
 * (each 'none' | 'indexed' | 'stale' | 'failed' | 'queued'):
 *   queued · none (not even the post) · stale · failed · partial (the post, but not all its files) · indexed
 */
export function postState(own, files) {
  const all = [own, ...files];
  if (all.includes('queued')) return 'queued';
  if (own === 'none') return 'none';
  if (all.includes('stale')) return 'stale';
  if (all.includes('failed')) return 'failed';
  return all.includes('none') ? 'partial' : 'indexed';
}

// ------------------------------------------------------------------ automatic rules
const HOUR = 3_600_000;
export const hoursSince = (at, now = Date.now()) => (at ? (now - Date.parse(at)) / HOUR : Infinity);

/** The count rule speaks up at every multiple of its x, but never more often than every 5 posts. */
export const reminderStep = (x) => Math.max(5, x);

/** Does a rule's condition hold right now? */
export const ruleHolds = {
  count: (rule, { unindexed }) => unindexed >= reminderStep(rule.x),
  age: (rule, { lastIndexedAt, now }) => hoursSince(lastIndexedAt, now) > rule.x,
};

/**
 * Which rules have just become due.
 *   count — another multiple of the step was reached; once, however many posts arrived together
 *   age   — more than x hours since the last index; again every 24 hours
 * seen: what was announced before, { level, agedAt }. → { due: ['count' | 'age'], seen } to pass in next time
 */
export function dueRules(rules, now, seen) {
  const due = [];
  const level = Math.floor(now.unindexed / reminderStep(rules.count.x));
  if (rules.count.on && level > (seen.level ?? 0)) due.push('count');
  const rested = !seen.agedAt || now.now - seen.agedAt >= 24 * HOUR;
  if (rules.age.on && rested && ruleHolds.age(rules.age, now)) due.push('age');
  return { due, seen: { level, agedAt: due.includes('age') ? now.now : seen.agedAt ?? null } };
}
