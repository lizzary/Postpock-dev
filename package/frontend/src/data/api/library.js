import { request } from './http.js';
import { events } from './events.js';
import { fileUrl, previewUrl } from './files.js';
import { authorInput, fetchAuthor, optional, platformInput, toAuthor, toPlatform, toPostSummary } from './catalog.js';
import { post, createPost, updatePost } from './posts.js';
import { waitTask } from './tasks.js';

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

const orders = {
  'published-desc': { sort: 'publishedAt', order: 'desc' },
  'published-asc': { sort: 'publishedAt', order: 'asc' },
  'archived-desc': { sort: 'archivedAt', order: 'desc' },
  title: { sort: 'title', order: 'asc' },
};

async function posts(authorId, { page, pageSize, sort }) {
  const query = new URLSearchParams({ page, pageSize, ...orders[sort] });
  const read = () => optional(authorPath(authorId) + '/posts?' + query);
  let result = await read();
  const pageCount = Math.max(1, Math.ceil((result?.total ?? 0) / pageSize));
  // Deleting the last card can make the current page disappear.
  if (result?.total && page > pageCount) {
    query.set('page', pageCount);
    result = await read();
  }
  return {
    items: (result?.posts ?? []).map(toPostSummary), total: result?.total ?? 0,
    page: Math.min(page, pageCount), pageSize, pageCount,
  };
}

async function saveAuthor(id, form, before) {
  const body = authorInput(form, before);
  if (id && !Object.keys(body).length) return before;
  return toAuthor(await request(id ? authorPath(id) : '/authors', { method: id ? 'PATCH' : 'POST', body }));
}

async function savePlatform(id, form) {
  return toPlatform(await request(id ? platformPath(id) : '/platforms', {
    method: id ? 'PATCH' : 'POST', body: platformInput(form),
  }));
}

// Each request is atomic for at most 200 articles. Keep the completed
// batches undoable even when a later one loses a race with another tab.
async function deletePosts(ids) {
  const tokens = [];
  let deleted = 0, expiresAt;
  for (let i = 0; i < ids.length; i += 200) {
    const batch = ids.slice(i, i + 200);
    try {
      const result = await request('/posts/delete', { method: 'POST', body: { ids: batch } });
      tokens.push(result.token);
      expiresAt ??= result.expiresAt;
      deleted += batch.length;
    } catch (error) {
      if (!deleted || error.name === 'AbortError' || error.code === 'unauthorized') throw error;
      break;
    }
  }
  return { deleted, tokens, expiresAt };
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

async function wouldDelete({ authorId, platformId }) {
  const path = authorId ? authorPath(authorId) : platformPath(platformId);
  const [impact, looks, timeline] = await Promise.all([
    optional(path + '/deletion'),
    authorId
      ? request('/posts/covers?' + new URLSearchParams({ authorId, limit: 5 })).then((posts) =>
        posts.map((p) => ({ id: p.id, cover: fileUrl(p.coverId) })))
      : request('/authors').then((authors) => authors.filter((a) => a.platformId === platformId).slice(0, 5)
        .map(toAuthor).map((a) => ({ id: a.id, avatar: a.avatar, cover: a.cover ?? a.banner }))),
    request('/snapshots'),
  ]);
  return impact && {
    ...impact, looks, authors: impact.authorCount, posts: impact.postCount, files: impact.fileCount,
    snapshot: timeline.snapshots.find((s) => s.id === timeline.currentId),
  };
}

async function remove(path, { snapshot, onProgress } = {}) {
  const accepted = await request(path + (snapshot ? '?snapshot=true' : ''), { method: 'DELETE' });
  if (accepted) await waitTask(accepted.taskId, onProgress);
}

// Serialize optimistic writes per resource. Clear both pending and in-flight
// work on a library switch so a queued preference cannot reach a new database.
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

export const views = {
  async get(id) {
    const view = await readView(viewPath(id), optional);
    if (!view) return null;
    const sort = Object.keys(orders).find((k) => orders[k].sort === view.sort && orders[k].order === view.order);
    return { columns: view.columns === 1 ? 1 : 2, sort: sort ?? 'published-desc' };
  },
  save: (id, view) => saveOrder(viewPath(id), { columns: view.columns, ...orders[view.sort] }),
};
export const homeView = { save: (view) => saveOrder('/views/home', view) };

export const library = {
  home,
  platforms: async () => (await request('/platforms')).map(toPlatform),
  authors: async () => (await request('/authors')).map(toAuthor),
  async author(id) {
    const author = await fetchAuthor(id);
    if (!author?.platform.connectable || !author.handle) return author;
    const platforms = await request('/sync/scope');
    const row = platforms.find((p) => p.id === author.platformId)?.authors.find((a) => a.id === id);
    if (row) Object.assign(author.stats, { checkedAt: row.checkedAt, unsynced: row.counts.unsynced });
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
  createAuthor: (form) => saveAuthor(null, form),
  updateAuthor: saveAuthor,
  createPlatform: (form) => savePlatform(null, form),
  updatePlatform: savePlatform,
  setPlatformOrder: (ids) => saveOrder('/platforms/order', { ids }),
  postIds: async (id) => (await request(authorPath(id) + '/posts?idsOnly=true')).ids,
  deletePosts, restorePosts, wouldDelete,
  deleteAuthor: (id, options) => remove(authorPath(id), options),
  deletePlatform: (id, options) => remove(platformPath(id), options),
};
