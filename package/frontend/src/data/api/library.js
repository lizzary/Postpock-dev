import { request } from './http.js';
import { proportionsOf } from './covers.js';
import { events } from './events.js';
import { fileUrl, previewUrl } from './files.js';
import { databases, within } from './databases.js';
import { moveUploads } from './uploads.js';
import { authorInput, fetchAuthor, optional, platformInput, toAuthor, toPlatform, toPostSummary } from './catalog.js';
import { post, createPost, updatePost } from './posts.js';
import { waitTask } from './tasks.js';
import { authorView } from '../domain/authorView.js';
import { snapshotTrouble } from '../domain/snapshots.js';

const authorPath = (id) => '/authors/' + encodeURIComponent(id);
const platformPath = (id) => '/platforms/' + encodeURIComponent(id);
const viewPath = (id) => '/views/author:' + encodeURIComponent(id);

async function home() {
  const { platforms, authors, authorOrders, view, lastPost, lastViewedAt, overview } =
    await readView('/views/home', () => readView('/platforms/order', () => request('/home')));
  const list = authors.map(toAuthor);
  return {
    platforms: platforms.map(toPlatform), authors: list, authorOrders,
    view: { sort: view?.authorOrder?.length ? 'custom' : 'recent', ...view },
    lastViewed: lastPost && {
      post: toPostSummary(lastPost), author: list.find((a) => a.id === lastPost.authorId), viewedAt: lastViewedAt,
    },
    stats: {
      authors: overview.authorCount, posts: overview.postCount, files: overview.fileCount,
      bytes: overview.bytes, thisWeek: overview.weekPostCount,
    },
  };
}

/** What is in each of the open databases: Map(id → { authors, posts, bytes, faces }). faces: authors who can be recognized */
async function contents() {
  const found = await Promise.all(databases.getSnapshot().list.filter((l) => l.available).map(async ({ id }) => {
    const { authors, overview } = await request(within('/home', id), { quiet: true });
    const seen = authors.filter((a) => a.avatar).concat(authors.filter((a) => !a.avatar)).slice(0, 5).map(toAuthor);
    return [id, { authors: overview.authorCount, posts: overview.postCount, bytes: overview.bytes, faces: seen.map((a) => ({ id: a.id, name: a.name, avatar: a.avatar })) }];
  }).map((one) => one.catch(() => null)));                 // one that was just pulled out must not hide the others
  return new Map(found.filter(Boolean));
}

const orders = {
  'published-desc': { sort: 'publishedAt', order: 'desc' },
  'published-asc': { sort: 'publishedAt', order: 'asc' },
  'archived-desc': { sort: 'archivedAt', order: 'desc' },
  title: { sort: 'title', order: 'asc' },
};

/** whole: the covers are going to be shown as they are, so each has its `ratio` */
async function posts(authorId, { page, pageSize, sort, whole }) {
  const query = new URLSearchParams({ page, pageSize, ...orders[sort] });
  const read = () => optional(authorPath(authorId) + '/posts?' + query);
  let result = await read();
  const pageCount = Math.max(1, Math.ceil((result?.total ?? 0) / pageSize));
  // Deleting the last card can make the current page disappear.
  if (result?.total && page > pageCount) {
    query.set('page', pageCount);
    result = await read();
  }
  const items = (result?.posts ?? []).map(toPostSummary);
  if (whole) {
    const covers = items.map((p) => p.cover).filter(Boolean), ratioOf = await proportionsOf(covers.map((c) => c.url));
    for (const cover of covers) cover.ratio = ratioOf(cover.url);
  }
  return {
    items, total: result?.total ?? 0,
    page: Math.min(page, pageCount), pageSize, pageCount,
  };
}

/** form.databaseId: the database a new author is created in; without it that is the primary one */
async function saveAuthor(id, form, before) {
  const [banner, avatar, cover] = await moveUploads([form.banner, form.avatar, form.cover], before?.databaseId ?? form.databaseId);
  const body = authorInput({ ...form, banner, avatar, cover }, before);
  if (id && !Object.keys(body).length) return before;
  return toAuthor(await request(id ? authorPath(id) : within('/authors', form.databaseId), { method: id ? 'PATCH' : 'POST', body }));
}

const createPlatform = async (form) => toPlatform(await request(within('/platforms', form.databaseId), { method: 'POST', body: platformInput(form) }));

/**
 * platform: what is shown now. The databases that have it each keep a row of their own, and what they look like is taken
 * from the first. They are only shown as one while they are called the same, so another name goes to all of them.
 */
async function updatePlatform(platform, form) {
  const [first, ...others] = platform.sources ?? [{ id: platform.id }], body = platformInput(form);
  const change = (source, body) => request(within(platformPath(source.id), source.databaseId), { method: 'PATCH', body });
  const saved = await change(first, body);
  if (!platform.builtin && body.name !== platform.name) await Promise.all(others.map((source) => change(source, { name: body.name })));
  return toPlatform(saved);
}

// Each request is atomic for at most 200 articles. Keep the completed
// batches undoable even when a later one loses a race with another tab.
async function deletePosts(ids) {
  const tokens = [];
  let deleted = 0;
  for (let i = 0; i < ids.length; i += 200) {
    const batch = ids.slice(i, i + 200);
    try {
      const result = await request('/posts/delete', { method: 'POST', body: { ids: batch } });
      tokens.push(result.token);
      deleted += batch.length;
    } catch (error) {
      if (!deleted || error.name === 'AbortError' || error.code === 'unauthorized') throw error;
      break;
    }
  }
  return { deleted, tokens };
}

async function restorePosts(tokens) {
  const ids = [];
  for (const token of tokens) {
    try {
      const restored = await request('/posts/restore', { method: 'POST', body: { token }, quiet: ['conflict'] });
      ids.push(...restored);
    } catch (error) {
      if (error.code !== 'conflict') throw error;
    }
  }
  return ids;
}

/**
 * What goes with an author or a platform in one database: { authorId | platformId, databaseId }. A platform has an ID of
 * its own in every database, see `sources`.
 * → …, snapshot: the one the database is based on, if there is one · trouble: the snapshots cannot be read, see snapshotTrouble
 */
async function wouldDelete({ authorId, platformId, databaseId }) {
  const path = authorId ? authorPath(authorId) : platformPath(platformId);
  const [impact, looks, timeline] = await Promise.all([
    optional(within(path + '/deletion', databaseId)),
    authorId
      ? request('/posts/covers?' + new URLSearchParams({ authorId, limit: 5 })).then((posts) =>
        posts.map((p) => ({ id: p.id, cover: fileUrl(p.coverId) })))
      : request(within('/authors', databaseId)).then((authors) => authors.filter((a) => a.platformId === platformId).slice(0, 5)
        .map(toAuthor).map((a) => ({ id: a.id, avatar: a.avatar, cover: a.cover ?? a.banner }))),
    // It is good to know whether it could be brought back. But not knowing is no reason to keep what is not wanted any more.
    request(within('/snapshots', databaseId), { quiet: true }).catch((error) => {
      if (error.name === 'AbortError') throw error;
      return { snapshots: [], trouble: snapshotTrouble(error) ?? { kind: 'other' } };
    }),
  ]);
  return impact && {
    ...impact, authorId, platformId, databaseId, looks, authors: impact.authorCount, posts: impact.postCount, files: impact.fileCount,
    snapshot: timeline.snapshots.find((s) => s.id === timeline.currentId), trouble: timeline.trouble ?? null,
  };
}

async function remove(path, { databaseId, snapshot, onProgress } = {}) {
  const accepted = await request(within(path + (snapshot ? '?snapshot=true' : ''), databaseId), { method: 'DELETE' });
  if (accepted) await waitTask(accepted.taskId, onProgress);
}

// Serialize optimistic writes per resource. Clear both pending and in-flight
// work on a database switch so a queued preference cannot reach a new database.
const pending = new Map();
events.subscribe((topic) => { if (topic === 'reset') pending.clear(); });
export async function readView(path, read = request) {
  // A sheet can reopen while the last optimistic edit is still in flight.
  if (pending.has(path)) await pending.get(path);
  return read(path);
}
export function saveOrder(path, body) {
  const previous = pending.get(path);
  const send = () => request(path, { method: 'PUT', body });
  const next = (previous ? previous.then(() => { if (pending.get(path) === next) return send(); }) : send())
    .catch(() => {}).finally(() => { if (pending.get(path) === next) pending.delete(path); });
  pending.set(path, next);
  return next;
}

/** Resolves once every page setting changed so far has been saved. */
export const viewsSaved = () => Promise.all(pending.values());

/** How the posts of an author are shown, see domain/authorView.js. The order is kept as the service names it: the multimedia page goes by it too. */
export const views = {
  async get(id) {
    const saved = await readView(viewPath(id), optional);
    return authorView({ ...saved, sort: Object.keys(orders).find((k) => orders[k].sort === saved?.sort && orders[k].order === saved.order) });
  },
  save: (id, { sort, ...view }) => saveOrder(viewPath(id), { ...view, ...orders[sort] }),
};
export const homeView = { save: (view) => saveOrder('/views/home', view) };

export const library = {
  home, contents,
  platforms: async () => (await request('/platforms')).map(toPlatform),
  authors: async () => (await request('/authors')).map(toAuthor),
  async author(id) {
    const author = await fetchAuthor(id);
    if (!author?.platform.connectable || !author.handle) return author;
    const platforms = await request('/sync/scope');
    const row = platforms.find((p) => p.id === author.platformId)?.authors.find((a) => a.id === id);
    if (row) Object.assign(author.stats, { fetchedAt: row.fetchedAt, unsynced: row.counts.unsynced });
    return author;
  },
  posts, post, createPost, updatePost,
  recordView: (id) => request('/posts/' + encodeURIComponent(id) + '/views', { method: 'POST' }).catch(() => {}),
  async randomPost(excludeId) {
    let item = await optional('/posts/random');
    if (item && item.id === excludeId) item = await optional('/posts/random');
    return item && toPostSummary(item);
  },
  async sampleCovers(limit) {
    const covers = await request('/posts/covers?limit=' + limit);
    return covers.map((p) => previewUrl(fileUrl(p.coverId), 400));
  },
  /** Covers from the posts of a few authors, one of each first: [{ id, url }] */
  async coversOf(authorIds, limit) {
    const lists = await Promise.all(authorIds.map((authorId) => request('/posts/covers?' + new URLSearchParams({ authorId, limit }))));
    return Array.from({ length: limit }, (_, i) => lists.map((posts) => posts[i])).flat().filter(Boolean).slice(0, limit).map((p) => ({ id: p.id, url: fileUrl(p.coverId) }));
  },
  createAuthor: (form) => saveAuthor(null, form),
  updateAuthor: saveAuthor,
  createPlatform, updatePlatform,
  setPlatformOrder: (ids) => saveOrder('/platforms/order', { ids }),
  postIds: async (id) => (await request(authorPath(id) + '/posts?idsOnly=true')).ids,
  deletePosts, restorePosts, wouldDelete,
  deleteAuthor: (id, options) => remove(authorPath(id), options),
  deletePlatform: (id, options) => remove(platformPath(id), options),
};
