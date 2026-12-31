import { folders } from './access.js';
import { optional } from './catalog.js';
import { emit } from './events.js';
import { fileUrl } from './files.js';
import { request } from './http.js';
import { databases, within } from './databases.js';
import { waitTask, watch } from './tasks.js';
import { toAuthor, toPlatform } from './catalog.js';
import { SNAPSHOT_TROUBLES } from '../domain/snapshots.js';

// Every database has a history of its own, and a snapshot only ever holds that one database. databaseId says whose it is.
const path = (id) => '/snapshots/' + encodeURIComponent(id);
const count = ({ added, modified, deleted }) => added + modified + deleted;

const snapshot = (databaseId) => ({ authorCount, postCount, previews, ...row }) => ({
  ...row, totals: { authors: authorCount, posts: postCount },
  previews: previews.map((file) => '/api' + within(path(row.id) + '/previews/' + encodeURIComponent(file), databaseId)),
});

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

// Why it cannot be read is said where the timeline would be.
async function overview(databaseId) {
  const { list, primary } = databases.getSnapshot();
  const [timeline, { authors, platforms, overview }] = await Promise.all([request(within('/snapshots', databaseId), { quiet: true }), request(within('/home', databaseId), { quiet: true })]);
  const { snapshots, currentId, bytes, estimatedBytes, working } = timeline;
  return {
    databaseId, dbPath: (list.find((l) => l.id === databaseId) ?? primary)?.path, storage: bytes, estimatedBytes, head: currentId,
    snapshots: snapshots.reverse().map(snapshot(databaseId)), current: { authors: overview.authorCount, posts: overview.postCount },
    directory: { authors: authors.map(toAuthor), platforms: platforms.map(toPlatform) },
    pending: {
      total: count(working), shared: count(working.library),
      authors: working.authors.map((a) => ({ id: a.id, changes: count(a) })),
    },
    working: changes(working),
  };
}

const failed = (error) => ({ ok: false, error: error.name === 'AbortError' ? error.name : error.code });
/** The same for a dialog that says itself what went wrong. */
const explained = (error) => (error.name === 'AbortError' ? failed(error) : { ...failed(error), problem: error });

// The dialog may close after acceptance. A tracked completion also covers
// jobs that finished before the first tasks event, and reports task errors.
// quiet: the dialog stays open, and reports them itself.
async function submit(url, databaseId, body, { onProgress, quiet = false } = {}) {
  const no = quiet ? explained : failed;
  try {
    const { taskId } = await request(within(url, databaseId), { method: 'POST', body, quiet });
    const done = (quiet ? watch : waitTask)(taskId, onProgress).then((task) => ({ ok: true, task }), no);
    return { ok: true, taskId, done };
  } catch (error) { return no(error); }
}

export const backup = {
  overview,
  async changes(id, databaseId) {
    const diff = await optional(within(path(id) + '/changes', databaseId), SNAPSHOT_TROUBLES);
    return diff && changes(diff);
  },
  create: (name, authorIds, databaseId) => submit('/snapshots', databaseId, { name: name.trim(), authorIds }),
  async load(id, { databaseId, saveFirst, onProgress } = {}) {
    const accepted = await submit(path(id) + '/load', databaseId, { saveBefore: !!saveFirst }, { onProgress, quiet: true });
    if (!accepted.ok) return accepted;
    const result = await accepted.done;
    // Normally reset arrives first and cancels the waiter. If polling saw
    // completion while events were disconnected, discard stale pages now.
    if (result.ok) emit('reset');
    return result;
  },
  async remove(id, { databaseId, last = false } = {}) {
    try {
      const { cleared } = await request(within(path(id) + (last ? '?confirm=true' : ''), databaseId), {
        method: 'DELETE', quiet: last ? ['busy'] : ['last'],
      });
      return { ok: true, erased: cleared };
    } catch (error) { return failed(error); }
  },
  async restore(id, databaseId) {
    try {
      await request(within(path(id) + '/restore', databaseId), { method: 'POST', quiet: ['notFound', 'conflict'] });
      return { ok: true };
    } catch (error) { return failed(error); }
  },
  async defaultDirectory() {
    const { places, drives } = await folders.roots();
    return places.find((p) => p.id === 'documents')?.path ?? places[0]?.path ?? drives[0]?.path ?? '';
  },
  exportTo: ({ ids, dir, databaseId }) => submit('/snapshots/export', databaseId, { ids, path: dir.trim() }),
  async inspect(file, databaseId) {
    try {
      const rows = await request(within('/snapshots/inspect', databaseId), { method: 'POST', reads: true, body: { path: file }, quiet: true });
      return {
        ok: true, path: file, name: file.split(/[\\/]/).pop(),
        snapshots: rows.map(({ id, name, createdAt, exists }) => ({ id, name, createdAt, present: exists })),
      };
    } catch (error) { return explained(error); }
  },
  importFrom: (file, ids, databaseId) => submit('/snapshots/import', databaseId, { path: file, ids }),
};
