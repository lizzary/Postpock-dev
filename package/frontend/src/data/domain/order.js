// The orders authors, posts and favorites are listed in. The home page, the author pages and the multimedia page share them, so
// that what was arranged in one place is found the same way in the others.
import { nameOf } from './favorites.js';

/** Sort a list; 'custom' follows the saved order of ids, and newcomers go last, among themselves in the order `first`. */
function sorted(BY, first, list, sort, order) {
  if (sort !== 'custom' || !order?.length) return [...list].sort(BY[sort] ?? BY[first]);
  const at = new Map(order.map((id, i) => [id, i]));
  return [...list].sort((a, b) => (at.get(a.id) ?? 1e9) - (at.get(b.id) ?? 1e9) || BY[first](a, b));
}

// Match SQLite NOCASE in the media query. Browser locale-dependent sorting
// otherwise moves authors when switching between the library and media pages.
function compareAuthorNames(a, b) {
  const fold = (code) => code >= 65 && code <= 90 ? code + 32 : code;
  const left = a.name, right = b.name;
  for (let i = 0; i < left.length && i < right.length; i++) {
    const delta = fold(left.codePointAt(i)) - fold(right.codePointAt(i));
    if (delta) return delta;
  }
  return left.length - right.length;
}

const AUTHORS = {
  recent: (a, b) => (b.lastPostAt ? Date.parse(b.lastPostAt) : -Infinity) - (a.lastPostAt ? Date.parse(a.lastPostAt) : -Infinity),
  name: compareAuthorNames,
  posts: (a, b) => b.postCount - a.postCount,
};
/** Sort one platform's authors; in the custom order newcomers go last (most recent first). */
export const sortAuthors = (list, sort, order) => sorted(AUTHORS, 'recent', list, sort, order);

const POSTS = {
  'published-desc': (a, b) => b.publishedAt.localeCompare(a.publishedAt),
  'published-asc': (a, b) => a.publishedAt.localeCompare(b.publishedAt),
  'archived-desc': (a, b) => b.archivedAt.localeCompare(a.archivedAt),
  title: (a, b) => a.title.localeCompare(b.title, undefined, { numeric: true }),
};
export const sortPosts = (list, sort) => [...list].sort(POSTS[sort] ?? POSTS['published-desc']);

const FAVORITES = {
  'added-desc': (a, b) => b.addedAt.localeCompare(a.addedAt),
  'added-asc': (a, b) => a.addedAt.localeCompare(b.addedAt),
  'published-desc': POSTS['published-desc'],
  author: (a, b) => a.author.name.localeCompare(b.author.name) || POSTS['published-desc'](a, b),
  name: (a, b) => nameOf(a).localeCompare(nameOf(b), undefined, { numeric: true }),
};
/** Sort favorites, by the same rules as authors: in the custom order newcomers go last (the last added first). */
export const sortFavorites = (list, sort, order) => sorted(FAVORITES, 'added-desc', list, sort, order);
