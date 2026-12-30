import { optional } from './catalog.js';
import { fileUrl } from './files.js';
import { request } from './http.js';
import { databases } from './databases.js';
import { drivesOf } from '../domain/databases.js';
import { owners } from './media.js';

async function overview() {
  const { list } = databases.getSnapshot(), drives = drivesOf(list.filter((l) => l.available).map((l) => l.path));
  const { days, snapshots, space: { total, ...storage }, freeBytes, averageDailyBytes } = await request('/stats/overview');
  return {
    days: days.map(({ postCount, fileCount, ...d }) => ({ ...d, posts: postCount, files: fileCount })),
    snapshots, storage, totalBytes: total, disk: { drives, free: freeBytes, databases: list.length }, growth: averageDailyBytes,
  };
}

const owner = ({ authorId: id, authorName: name, platformId }) => ({ id, name, platformId });
// The day card only has room for eight covers. Its total comes from the calendar.
async function day(date) {
  const { posts } = await request('/stats/days/' + encodeURIComponent(date) + '?pageSize=8');
  return posts.map((p) => ({ id: p.id, title: p.title, cover: fileUrl(p.coverId), author: owner(p) }));
}

function summary({ authorCount, postCount, fileCount, bytes, types, postTypes = {} }) {
  const kinds = {};
  for (const key of new Set([...Object.keys(types), ...Object.keys(postTypes)])) {
    kinds[key] = { files: types[key]?.fileCount ?? 0, bytes: types[key]?.bytes ?? 0, posts: postTypes[key] ?? 0 };
  }
  return { authors: authorCount, posts: postCount, files: fileCount, bytes, kinds };
}

async function space({ authorId, platformId } = {}) {
  const params = new URLSearchParams({ details: true });
  if (authorId) params.set('authorId', authorId);
  else if (platformId) params.set('platformId', platformId);
  const [root, { authors, platforms }] = await Promise.all([optional('/stats/space?' + params), owners()]);
  const author = authors.get(authorId) ?? null;
  const platform = platforms.get(author?.platformId ?? platformId) ?? null;
  if (!root || (authorId && !author) || ((platformId || authorId) && !platform)) return null;

  function part(node, type) {
    const { id, name, children = [] } = node;
    const look = type === 'platform' ? platforms.get(id) : type === 'author' ? authors.get(id) : { cover: fileUrl(node.coverId) };
    const next = type === 'platform' ? 'author' : 'post';
    return { ...look, type, id, name, ...summary(node), parts: children.map((x) => part(x, next)) };
  }
  return { author, platform, sum: summary(root), parts: root.children.map((x) => part(x, root.childType)) };
}

// Keep the server's sort and filters across the 200-row page boundary.
// A single dot selects files with no extension.
async function filePage({ authorId, platformId, postId, kind, ext, size, limit = 8 }) {
  const params = new URLSearchParams({ pageSize: Math.min(200, limit) });
  if (postId) params.set('postId', postId);
  else if (authorId) params.set('authorId', authorId);
  else if (platformId) params.set('platformId', platformId);
  if (kind) params.set('type', kind);
  if (size) params.set('size', size);
  if (ext != null) params.set('extension', ext || '.');
  const read = () => optional('/stats/files?' + params);
  const first = await read();
  if (!first) return null;
  const count = Math.min(limit, first.total);
  for (let page = 2; first.files.length < count; page++) {
    params.set('page', page);
    const more = await read();
    if (!more?.files.length) break;
    first.files.push(...more.files);
  }
  first.files.length = Math.min(first.files.length, count);
  return first;
}

async function files(query = {}) {
  const data = await filePage(query);
  if (!data) return null;
  const { total, bytes, sizes, extensions, files } = data;
  return {
    total, bytes,
    sizes: sizes.reverse().map((x) => ({ id: x.size, from: x.minBytes, files: x.fileCount, bytes: x.bytes })),
    exts: extensions.map((x) => ({ ext: x.extension, files: x.fileCount, bytes: x.bytes })),
    items: files.map((f) => ({
      id: f.id, name: f.name, ext: f.extension, size: f.size, kind: f.type,
      mediaKind: ['image', 'video', 'audio'].includes(f.role) ? f.kind : null,
      url: f.kind === 'image' ? fileUrl(f.id) : null, cover: f.role === 'cover',
      post: { id: f.postId, title: f.postTitle }, author: owner(f),
    })),
  };
}

async function postFiles(postId) {
  const data = await filePage({ postId, limit: Infinity });
  return (data?.files ?? []).map(({ id, name, extension, type, size }) => ({
    type: 'file', kind: type, id, name: extension ? name + '.' + extension : name,
    bytes: size, files: 1, posts: 0, kinds: { [type]: { bytes: size, files: 1, posts: 0 } },
  }));
}

function addUse(seconds) {
  if (!Number.isFinite(seconds) || seconds < 1) return;
  return request('/stats/usage', {
    method: 'POST', body: { seconds: Math.min(120, Math.floor(seconds)) }, quiet: true, keepalive: true,
  }).catch(() => {});
}

export const stats = { overview, day, space, files, postFiles, addUse };
