// The orders authors and posts are listed in. The home page, the author pages and the multimedia page share them, so that
// what was arranged in one place is found the same way in the others.

const AUTHORS = {
  recent: (a, b) => (b.lastPostAt ?? '').localeCompare(a.lastPostAt ?? ''),
  name: (a, b) => a.name.localeCompare(b.name),
  posts: (a, b) => b.postCount - a.postCount,
};
/** Sort one platform's authors; 'custom' follows the saved order, newcomers go last (most recent first). */
export function sortAuthors(list, sort, order) {
  if (sort !== 'custom' || !order?.length) return [...list].sort(AUTHORS[sort] ?? AUTHORS.recent);
  const at = new Map(order.map((id, i) => [id, i]));
  return [...list].sort((a, b) => (at.get(a.id) ?? 1e9) - (at.get(b.id) ?? 1e9) || AUTHORS.recent(a, b));
}

const POSTS = {
  'published-desc': (a, b) => b.publishedAt.localeCompare(a.publishedAt),
  'published-asc': (a, b) => a.publishedAt.localeCompare(b.publishedAt),
  'archived-desc': (a, b) => b.archivedAt.localeCompare(a.archivedAt),
  title: (a, b) => a.title.localeCompare(b.title, undefined, { numeric: true }),
};
export const sortPosts = (list, sort) => [...list].sort(POSTS[sort] ?? POSTS['published-desc']);
