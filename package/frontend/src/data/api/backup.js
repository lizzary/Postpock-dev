import { folders, settings } from './access.js';
import { optional } from './catalog.js';
import { emit } from './events.js';
import { fileUrl } from './files.js';
import { request } from './http.js';
import { library } from './library.js';
import { waitTask } from './tasks.js';

const path = (id) => '/snapshots/' + encodeURIComponent(id);
const count = ({ added, modified, deleted }) => added + modified + deleted;

function snapshot({ authorCount, postCount, previews, ...row }) {
  return {
    ...row, totals: { authors: authorCount, posts: postCount },
    previews: previews.map((file) => '/api' + path(row.id) + '/previews/' + encodeURIComponent(file)),
  };
}

// Keep the service's totals, but only retain the cards shown by the sheet.
function changes({ added, modified, deleted, content, files, authors }) {
  const names = new Map(authors.map((a) => [a.id, a.name]));
  const grouped = new Map();
  for (const { kind, action, id, name, authorId, inLibrary, coverId } of content) {
    if (kind === 'author') names.set(id, name);
    const key = kind + ':' + action;
    if (!grouped.has(key)) grouped.set(key, { kind, change: action, count: 0, items: [] });
    const group = grouped.get(key);
    group.count++;
    if (kind === 'post') {
      if (group.items.length < 12) group.items.push({ id, name, authorId, inLibrary: !!inLibrary, cover: fileUrl(coverId) });
    } else if (kind === 'platform' || group.items.length < 48) group.items.push({ id, name });
  }
  const groups = [];
  for (const kind of ['post', 'author', 'platform', 'library']) {
    for (const action of ['added', 'modified', 'deleted']) {
      const group = grouped.get(kind + ':' + action);
      if (!group) continue;
      groups.push(group);
      if (kind === 'post') for (const item of group.items) item.authorName = names.get(item.authorId);
    }
  }
  return {
    summary: { added, modified, deleted }, groups,
    files: { total: files.length, items: files.slice(0, 400).map(({ id, name, action }) => ({ id, name, change: action })) },
  };
}

async function overview() {
  const [timeline, { authors, platforms, stats }] = await Promise.all([request('/snapshots'), library.home()]);
  const { snapshots, currentId, bytes, estimatedBytes, working } = timeline;
  return {
    dbPath: settings.getSnapshot().dbPath, storage: bytes, estimatedBytes, head: currentId,
    snapshots: snapshots.reverse().map(snapshot), current: { authors: stats.authors, posts: stats.posts },
    directory: { authors, platforms },
    pending: {
      total: count(working), shared: count(working.library),
      authors: working.authors.map((a) => ({ id: a.id, changes: count(a) })),
    },
    working: changes(working),
  };
}

const failed = (error) => ({ ok: false, error: error.name === 'AbortError' ? error.name : error.code });

// The dialog may close after acceptance. A tracked completion also covers
// jobs that finished before the first tasks event, and reports task errors.
async function submit(url, body, onProgress) {
  try {
    const { taskId } = await request(url, { method: 'POST', body });
    const done = waitTask(taskId, onProgress).then((task) => ({ ok: true, task }), failed);
    return { ok: true, taskId, done };
  } catch (error) { return failed(error); }
}

export const backup = {
  overview,
  async changes(id) {
    const diff = await optional(path(id) + '/changes');
    return diff && changes(diff);
  },
  create: (name, authorIds) => submit('/snapshots', { name: name.trim(), authorIds }),
  async load(id, { saveFirst, onProgress } = {}) {
    const accepted = await submit(path(id) + '/load', { saveBefore: !!saveFirst }, onProgress);
    if (!accepted.ok) return accepted;
    const result = await accepted.done;
    // Normally reset arrives first and cancels the waiter. If polling saw
    // completion while events were disconnected, discard stale pages now.
    if (result.ok) emit('reset');
    return result;
  },
  async remove(id, { last = false } = {}) {
    try {
      const { cleared } = await request(path(id) + (last ? '?confirm=true' : ''), {
        method: 'DELETE', quiet: last ? ['busy'] : ['last'],
      });
      return { ok: true, erased: cleared };
    } catch (error) { return failed(error); }
  },
  async restore(id) {
    try {
      await request(path(id) + '/restore', { method: 'POST', quiet: ['notFound', 'conflict'] });
      return { ok: true };
    } catch (error) { return failed(error); }
  },
  async defaultDirectory() {
    const { places, drives } = await folders.roots();
    return places.find((p) => p.id === 'documents')?.path ?? places[0]?.path ?? drives[0]?.path ?? '';
  },
  exportTo: ({ ids, dir }) => submit('/snapshots/export', { ids, path: dir.trim() }),
  async inspect(file) {
    try {
      const rows = await request('/snapshots/inspect', { method: 'POST', body: { path: file }, quiet: ['invalid', 'notFound'] });
      return {
        ok: true, path: file, name: file.split(/[\\/]/).pop(),
        snapshots: rows.map(({ id, name, createdAt, exists }) => ({ id, name, createdAt, present: exists })),
      };
    } catch (error) { return failed(error); }
  },
  importFrom: (file, ids) => submit('/snapshots/import', { path: file, ids }),
};
