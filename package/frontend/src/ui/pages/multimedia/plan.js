// What the multimedia page is set to, what it asks the library for, and which files are on a page of it.
import { fuzzyHabit } from '../../lib/habit.js';
import { pageCountOf, pageOf } from '../../lib/pages.js';
import { pageWidth } from '../../lib/stick.js';

/** Where words are looked for, and the icons for that. */
export const FIELDS = [['title', 'text'], ['image', 'image'], ['notes', 'note']];
export const SORTS = ['library', 'published-desc', 'published-asc', 'archived-desc', 'size-desc', 'random'];

/** The part of the library an address of the multimedia page stands for, as a name for it: its page settings are kept by it. */
export const scopeOf = ({ platformId, authorId }) => (authorId ? `author:${authorId}` : platformId ? `platform:${platformId}` : 'all');
/** What the page is set to when it is opened. like: a picture { url, name } to look for others like it · whole: see stretchesOf · deal: another one whenever other files are shown */
export const opened = (part) => ({
  scope: scopeOf(part), text: '', fields: { title: true, image: true, notes: true }, fuzzy: fuzzyHabit.get(), like: null,
  kind: null, noted: false, unindexed: false, sort: 'library', seed: 1, page: 1, whole: {}, deal: 0,
});

export const placesOf = ({ platformId, authorId }) => ({ platforms: platformId ? [platformId] : [], authors: authorId ? [authorId] : [] });
const filtersOf = ({ kind, noted, unindexed }) => ({ ...(kind && { kind }), ...(noted && { noted }), ...(unindexed && { unindexed }) });
/** All files of a part of the library (see api.media.find). */
export const listOf = (part, state) => ({ ...placesOf(part), ...filtersOf(state), sort: state.sort, ...(state.sort === 'random' && { seed: state.seed }) });
/** What is searched for among them (see useMediaSearch), or null. can: { text, image }: which models work, for what needs one */
export function questionOf(part, state, can) {
  const text = state.text.trim(), picture = can.image ? state.like?.url ?? null : null;
  return text || picture ? { text, fields: state.fields, ...placesOf(part), ...filtersOf(state), fuzzy: state.fuzzy && can.text, picture } : null;
}
export const isFiltered = (s) => !!(s.kind || s.noted || s.unindexed);

// ------------------------------------------------------------------ columns
export const mostColumns = (width) => Math.min(12, Math.max(2, Math.floor(width / 58)));
/** chosen: how many were asked for; null for as many as suit the width */
export const columnsFor = (width, chosen) => Math.min(mostColumns(width), chosen ?? Math.min(6, Math.max(2, Math.round(width / 262))));

// ------------------------------------------------------------------ pages
/** Rows that are shown at first of what was found by its look, while there are files with the words under them: as in the results of the library. */
const FEW = { picture: 2, scenes: 1 };
const WAYS = ['picture', 'scenes', 'words', 'meaning'];
const FIRST = 120;               // files that are read before a page is shown: more than are in view

/**
 * What hangs on all pages together: [{ group, from, to, left, rows }]
 * from, to: a stretch of `ids` · left: how many more of the group are behind it, until `whole` has its way · rows: there is nothing
 * yet, but this way to search may still find something: a place of so many rows is kept for it
 */
function stretchesOf({ ids, groups, ways = [] }, { pageSize, whole, columns }) {
  const looking = (id) => ways.some((w) => w.id === id && w.state !== 'done' && w.state !== 'failed');
  const few = ({ way }) => (pageSize !== 'all' && !whole[way] && FEW[way] * columns) || Infinity;
  const folds = looking('words') || groups.some((g) => g.way === 'words');
  const hang = (group) => { const count = folds ? Math.min(group.count, few(group)) : group.count; return { group, from: group.start, to: group.start + count, left: group.count - count }; };
  if (ways.length) return WAYS.flatMap((way) => { const group = groups.find((g) => g.way === way); return group ? [hang(group)] : looking(way) ? [{ group: { way }, from: 0, to: 0, left: 0, rows: FEW[way] ?? 1 }] : []; });
  return groups.length ? groups.map(hang) : [{ group: null, from: 0, to: ids.length, left: 0 }];
}
/** A page: { page, pageCount, total (files on all pages), sections: the parts of stretchesOf that are on it }. place: { page, pageSize, whole, columns } */
export function layPage(found, place) {
  const all = stretchesOf(found, place), total = all.reduce((n, x) => n + x.to - x.from, 0), { pageSize } = place;
  const pageCount = pageCountOf(total, pageSize), page = Math.min(Math.max(1, place.page), pageCount), sections = [];
  let skip = pageSize === 'all' ? 0 : (page - 1) * pageSize, room = pageSize === 'all' ? Infinity : pageSize;
  for (const x of all) {
    const from = Math.min(x.to, x.from + skip), to = Math.min(x.to, from + room);
    skip -= from - x.from;
    if (x.rows ? room > 0 && !skip : to > from) sections.push({ ...x, from, to, left: to === x.to ? x.left : 0 });
    room -= to - from;
  }
  return { page, pageCount, total, sections };
}
/** Where the i-th file is: { page, whole }, with what has to be unfolded for it. */
export function placeOf(found, i, { pageSize, whole, columns }) {
  let before = 0;
  for (const { group, from, to, left } of stretchesOf(found, { pageSize, whole, columns })) {
    if (i >= from && i < to) return { page: pageOf(before + i - from, pageSize), whole };
    if (i >= to && i < to + left) return placeOf(found, i, { pageSize, whole: { ...whole, [group.way]: true }, columns });
    before += to - from;
  }
  return { page: 1, whole };
}
/** The files a page begins with, so that they are there when it is shown. */
export const filesOn = (found, place) => layPage(found, place).sections.flatMap(({ from, to }) => found.ids.slice(from, Math.min(to, from + FIRST))).slice(0, FIRST);
/** …the one the multimedia page opens with */
export const firstFiles = (state) => (found, view) => filesOn(found, { ...state, ...view, columns: columnsFor(pageWidth(), view.columns) });

/** Which post the i-th file belongs to: { k, from, count }, by where the posts begin. */
export function postAt({ ids, starts }, i) {
  let lo = 0, hi = starts.length - 1;
  while (lo < hi) { const mid = (lo + hi + 1) >> 1; if (starts[mid] <= i) lo = mid; else hi = mid - 1; }
  return { k: lo, from: starts[lo], count: (starts[lo + 1] ?? ids.length) - starts[lo] };
}
