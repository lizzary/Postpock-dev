// What the multimedia page is set to, what it asks the library for, and which files are on a page of it.
import { fuzzyHabit } from '../../lib/habit.js';

const FILES = 120;               // on a page: whole rows, whether there are 2, 3, 4, 5, 6, 8, 10 or 12 files in each
const AUTHORS = 12;              // on a page, when every author has a wall of their own
const ROWS = 2;                  // of such a wall that are shown until it is unfolded; a third one looks out under them

export const FIELDS = ['title', 'name', 'notes'];
export const SORTS = ['library', 'published-desc', 'published-asc', 'archived-desc', 'size-desc', 'random'];

/** The part of the library an address of the multimedia page stands for, as a name for it: its page settings are kept by it. */
export const scopeOf = ({ platformId, authorId }) => (authorId ? `author:${authorId}` : platformId ? `platform:${platformId}` : 'all');
/** What the page is set to when it is opened. like: a picture { url, name } to look for others like it */
export const opened = ({ platformId, authorId }) => ({
  scope: scopeOf({ platformId, authorId }), platforms: platformId ? [platformId] : [], authors: authorId ? [authorId] : [],
  text: '', fields: { title: true, name: true, notes: true }, fuzzy: fuzzyHabit.get(), like: null,
  kind: null, noted: false, unindexed: false, sort: 'library', seed: 1, page: 1, unfolded: {},
});
/** The address for these platforms and authors, or null when there is none. */
export const partFor = (platforms, authors) => (platforms.length + authors.length > 1 ? null : { platformId: platforms[0], authorId: authors[0] });

/** The question to the library (see api.media.find). can: { text, image }: which models work, for what needs one */
export function queryOf({ platforms, authors, text, fields, fuzzy, like, kind, noted, unindexed, sort, seed }, can) {
  const words = text.trim();
  return {
    platforms, authors, sort,
    ...(kind && { kind }), ...(noted && { noted }), ...(unindexed && { unindexed }), ...(sort === 'random' && { seed }),
    ...(words && { text: words, fields, ...(fuzzy && can.text && { fuzzy }) }), ...(like && can.image && { like: like.url }),
  };
}
/**
 * How far each way to search is, and what it has found (see SearchProgress). asked: the question the controls stand for ·
 * found: the answer to it (see api.media.find), null as long as there is none · done, failed: whether what is close in
 * meaning is in it
 */
export function waysOf(asked, found, { done, failed }) {
  const first = found ? 'done' : 'running';
  return [
    asked.text && { id: 'words', state: first, found: !found || asked.like ? null : found.ids.length - found.similar },
    asked.fuzzy && { id: 'meaning', state: !found || !done ? 'running' : failed ? 'failed' : 'done', found: found && done ? found.similar : null },
    asked.like && { id: 'picture', state: first, found: found && found.ids.length },
  ].filter(Boolean);
}
export const isNarrowed = (s) => !!(s.text.trim() || s.like || s.kind || s.noted || s.unindexed);

// ------------------------------------------------------------------ columns
/** How wide the wall is, before it is there to be measured: the page without its margins (see --gutter and --maxw). */
export const likelyWidth = () => { const w = document.documentElement.clientWidth; return Math.min(1520, w - 2 * Math.min(64, Math.max(20, w * 0.042))); };
export const mostColumns = (width) => Math.min(12, Math.max(2, Math.floor(width / 58)));
/** chosen: how many were asked for; null for as many as suit the width */
export const columnsFor = (width, chosen) => Math.min(mostColumns(width), chosen ?? Math.min(6, Math.max(2, Math.round(width / 262))));

// ------------------------------------------------------------------ pages
/** With several authors in the order of the library each has a wall, and pages are counted in walls; otherwise in files. */
const inWalls = (groups) => groups.length > 1 && !!groups[0].author;

/**
 * A page: { page, pageCount, walls, sections: [{ group, from, to, folded, left }] }
 * from, to: the stretch of `ids` a section shows · folded: whether only its first rows are (with one more looking out) ·
 * left: how many of its files are not shown; null when there is nothing to unfold
 */
export function layPage({ ids, groups }, { page, unfolded, columns }) {
  const walls = inWalls(groups), pageCount = Math.max(1, Math.ceil(walls ? groups.length / AUTHORS : ids.length / FILES)), at = Math.min(Math.max(1, page), pageCount);
  if (walls) {
    const sections = groups.slice((at - 1) * AUTHORS, at * AUTHORS).map((group) => {
      const { start: from, count, author } = group, few = ROWS * columns;
      if (count <= few + columns) return { group, from, to: from + count, folded: false, left: null };
      const shown = Math.min(count, unfolded[author.id] ?? 0);
      return shown ? { group, from, to: from + shown, folded: false, left: count - shown } : { group, from, to: from + few + columns, folded: true, left: count - few };
    });
    return { page: at, pageCount, walls, sections };
  }
  const from = (at - 1) * FILES, to = Math.min(ids.length, at * FILES), on = groups.filter((g) => g.start < to && g.start + g.count > from);
  const sections = (on.length ? on : [null]).map((group) => ({ group, from: Math.max(from, group?.start ?? 0), to: Math.min(to, group ? group.start + group.count : to), folded: false, left: null }));
  return { page: at, pageCount, walls, sections };
}
/** How many files of a wall are shown once it is unfolded, and with every further step. */
export const unfoldTo = (now = 0) => now + FILES;

/** What has to be set for the i-th file to be on the page: { page, unfolded }. */
export function placeOf({ groups }, i, { unfolded, columns }) {
  if (!inWalls(groups)) return { page: Math.floor(i / FILES) + 1, unfolded };
  const k = groups.findIndex((g) => i < g.start + g.count), { author, start, count } = groups[k], at = i - start;
  const seen = count <= (ROWS + 1) * columns || at < (unfolded[author.id] ?? ROWS * columns);
  return { page: Math.floor(k / AUTHORS) + 1, unfolded: seen ? unfolded : { ...unfolded, [author.id]: Math.ceil((at + 1) / FILES) * FILES } };
}

/** The files that are on a page. */
export const filesOn = (found, place) => layPage(found, place).sections.flatMap(({ from, to }) => found.ids.slice(from, to));
/** …on the one the multimedia page opens with, so that they can be read before it is shown. */
export const firstFiles = (state) => (found, view) => filesOn(found, { ...state, columns: columnsFor(likelyWidth(), view.columns) });

/** Which post the i-th file belongs to: { k, from, count }, by where the posts begin. */
export function postAt({ ids, starts }, i) {
  let lo = 0, hi = starts.length - 1;
  while (lo < hi) { const mid = (lo + hi + 1) >> 1; if (starts[mid] <= i) lo = mid; else hi = mid - 1; }
  return { k: lo, from: starts[lo], count: (starts[lo + 1] ?? ids.length) - starts[lo] };
}
