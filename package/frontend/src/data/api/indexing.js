import { kindOfExt } from '../domain/fileKinds.js';
import { events } from './events.js';
import { fileUrl } from './files.js';
import { request } from './http.js';
import { indexSettings } from './indexSettings.js';
import { owners } from './media.js';
import { tasks } from './tasks.js';

// Keep the article's own text status separate from the combined status.
// The server resolves both against current models, revisions and queued work.
async function list(authorId) {
  const path = '/index/posts?parts=true' + (authorId ? '&authorId=' + encodeURIComponent(authorId) : '');
  const [rows, { authors, platforms }] = await Promise.all([request(path), owners()]);
  const groups = new Map();
  for (const { id, title, publishedAt, authorId, author, platformId, status, text, parts } of rows) {
    if (!groups.has(authorId)) groups.set(authorId, {
      id: authorId, name: author, avatar: authors.get(authorId)?.avatar, databaseId: authors.get(authorId)?.databaseId, platformId,
      platform: platforms.get(platformId)?.name ?? '', posts: [],
    });
    groups.get(authorId).posts.push({
      id, title, publishedAt, state: status, status: text.status, cover: fileUrl(parts.coverId),
      files: parts.files, others: parts.others,
    });
  }
  return [...groups.values()];
}

// Index progress reports individual posts every few hundred milliseconds.
// Re-read just their authors while that task runs. A library change, a new
// selection, a missed event or a finished task discards this shortcut.
let batch;
const running = () => tasks.getSnapshot().some((t) => t.type === 'index' && ['running', 'queued'].includes(t.state));
events.subscribe((topic, change) => {
  if (!batch) return;
  if (topic === 'indexStatus') {
    if (!change?.postIds?.length || change.authorIds?.length) { batch = null; return; }
    for (const id of change.postIds) batch.dirty.add(id);
  } else if (['library', 'reset', 'refresh'].includes(topic) || (topic === 'tasks' && !running())) batch = null;
});

async function map() {
  const current = batch;
  const changed = new Set();
  if (current?.groups) for (const id of current.dirty) changed.add(current.byPost.get(id));
  if (changed.size && !changed.has(undefined) && changed.size <= 4) {
    current.dirty.clear();
    try {
      const fresh = new Map((await Promise.all([...changed].map(list))).flat().map((a) => [a.id, a]));
      current.groups = current.groups.map((a) => fresh.get(a.id) ?? a);
      return current.groups;
    } catch (error) {
      if (current === batch) batch = null;
      throw error;
    }
  }
  const next = batch = running() ? { dirty: new Set(), byPost: new Map() } : null;
  const groups = await list();
  if (next && next === batch) {
    next.groups = groups;
    for (const a of groups) for (const p of a.posts) next.byPost.set(p.id, a.id);
  }
  return groups;
}

async function author(id) {
  const posts = await request('/index/posts?' + new URLSearchParams({ authorId: id }));
  return {
    unindexed: posts.filter((p) => p.status === 'none').length,
    states: Object.fromEntries(posts.map((p) => [p.id, p.status])),
  };
}

// errors: why an index could not be made, for each kind of index it concerns.
async function files(postId) {
  const rows = await request('/index/posts/' + encodeURIComponent(postId) + '/files');
  return rows.map(({ id, name, size, kind, notes, text, image }) => {
    const ext = name.match(/\.([^.]+)$/)?.[1] ?? '';
    return {
      id, name, size, ext, type: kindOfExt(ext), kind, notes, text: text?.status, image: image?.status,
      url: ['image', 'video'].includes(kind) ? fileUrl(id) : null, errors: { text: text?.reason, image: image?.reason },
    };
  });
}

async function submit(ids, { again = false } = {}) {
  // A post's supported files have already been selected individually. Never
  // re-add a file the user unticked, or one added by a concurrent edit.
  const postIds = [], fileIds = [];
  for (const id of new Set(ids)) (id.startsWith('post_') ? postIds : fileIds).push(id);
  const body = { postIds, fileIds, files: false, reindex: again };
  return request('/index/runs', { method: 'POST', body });
}

export const indexing = { ...indexSettings, map, releaseMap: () => { batch = null; }, author, files, submit };
