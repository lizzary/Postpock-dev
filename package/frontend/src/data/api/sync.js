import { toAuthor, toPlatform } from './catalog.js';
import { connections } from './connections.js';
import { within } from './databases.js';
import { emit, events, store } from './events.js';
import { request } from './http.js';
import { readTasks } from './tasks.js';

/** The authors that the account on a platform follows and supports. */
const accountPath = (platformId, action = '') => '/connections/' + encodeURIComponent(platformId) + '/authors' + action;
const itemKey = (authorId, remoteId) => authorId + ':' + remoteId;

// Send overlapping batches in click order. Only the newest intent for each
// item is displayed, until a read started after its PUT reaches the screen.
const pending = store(new Map());
let writes = Promise.resolve(), generation = 0, submitted = 0, settled = 0;

function ignore(selected, ignored, at = generation) {
  if (at !== generation || !selected.length) return Promise.resolve(null);
  const items = selected.map(({ authorId, remoteId }) => ({ authorId, remoteId }));
  const id = ++submitted;
  const next = new Map(pending.getSnapshot());
  for (const { authorId, remoteId } of items) next.set(itemKey(authorId, remoteId), { id, authorId, ignored });
  pending.set(next);

  const send = async () => {
    if (at !== generation) return null;
    try {
      const { changed } = await request('/sync/ignored', { method: 'PUT', body: { items, ignored } });
      if (at !== generation) return null;
      const keys = new Set((changed ?? []).map((i) => itemKey(i.authorId, i.remoteId)));
      const applied = selected.filter((i) => keys.has(itemKey(i.authorId, i.remoteId)));
      return { changed: applied, undo: () => ignore(applied, !ignored, at) };
    } catch (error) {
      // Roll back our own intent only. A later click may already supersede it.
      if (at === generation) pending.set(new Map([...pending.getSnapshot()].filter(([, p]) => p.id !== id)));
      throw error;
    } finally {
      if (at === generation) {
        settled = id;
        // Also revalidate no-ops and lost responses, which may have no SSE.
        emit('postLists', { authorIds: [...new Set(items.map((i) => i.authorId))] });
      }
    }
  };
  const result = writes.then(send);
  writes = result.catch(() => {});
  return result;
}

function acknowledge(lists) {
  const current = pending.getSnapshot();
  if (!current.size || !lists?.length) return;
  const loaded = new Set(lists.map((l) => l.authorId));
  const keep = new Map([...current].filter(([, p]) => p.id > lists[0].ignoreRevision || !loaded.has(p.authorId)));
  if (keep.size !== current.size) pending.set(keep);
}

// The post lists can change after each saved post. Reuse the much larger account
// directories across those updates, but never across a login or database switch.
const directories = new Map();
events.subscribe((topic, change) => {
  if (topic === 'reset') {
    generation++;
    writes = Promise.resolve();
    pending.set(new Map());
  }
  if (topic === 'reset' || topic === 'refresh' || topic === 'connectionChange'
    || (topic === 'library' && !change?.postIds?.length)) directories.clear();
});

async function directory(platformId) {
  const path = accountPath(platformId);
  if (!directories.has(path)) {
    const pending = request(path, { quiet: ['notConnected'] }).catch((error) => {
      if (directories.get(path) === pending) directories.delete(path);
      // Disconnect may have won the race with this page's initial read.
      if (error.code === 'notConnected') return [];
      throw error;
    });
    directories.set(path, pending);
  }
  return directories.get(path);
}

const webLink = (url) => /^https?:\/\//i.test(url) && URL.canParse(url) ? url : null;

/**
 * → { platforms, authors }: every platform that can be synced, and everybody on it: those who are saved in one of the open
 * databases, and after them whoever else is on the list of the account (inLibrary: false).
 */
async function scope() {
  const states = connections.getSnapshot();
  const [groups, saved, lists] = await Promise.all([
    request('/sync/scope'),
    request('/authors'),
    Promise.all(states.map(async (c) => [c.platformId, c.state === 'disconnected' ? [] : await directory(c.platformId)])),
  ]);
  const local = new Map(saved.map((a) => [a.id, a]));
  const byPlatform = new Map(lists);
  const platforms = [], authors = [];
  for (const { id, name, authors: known } of groups) {
    const c = states.find((row) => row.platformId === id);
    const list = byPlatform.get(id) ?? [];
    const platform = {
      ...toPlatform({ ...c, id, name, builtin: true }), connection: c?.state ?? 'disconnected',
      refreshing: c?.progress?.kind === 'refresh', accountIds: list.map((a) => a.id),
    };
    platforms.push(platform);
    for (const a of known) {
      const details = local.get(a.id);
      authors.push({ ...(details && toAuthor(details)), ...a, platformId: id, inLibrary: true });
    }
    // Only the server knows whether a handle belongs to the same account. inLibrary is about the primary database alone,
    // databaseIds about all that are open. Remote IDs are scoped by platform and must never be sent as local IDs.
    for (const a of list) if (!a.inLibrary && !a.databaseIds?.length) {
      authors.push({
        id: 'account:' + id + ':' + a.id, platformId: id, remoteId: a.id,
        name: a.name || a.handle, handle: a.handle, inLibrary: false,
        url: webLink(platform.authorUrl.replace('{handle}', encodeURIComponent(a.handle))),
      });
    }
  }
  return { platforms, authors };
}

// One atomic insert per platform. Keep the successful mappings even if the
// other account disconnected. The HTTP client already announced any errors.
// databaseId: where they are saved; without it that is the primary database.
async function addAuthors(authors, databaseId) {
  const groups = Map.groupBy(authors, (a) => a.platformId);
  const added = new Map();
  await Promise.all([...groups].map(async ([id, people]) => {
    const ids = people.map((a) => a.remoteId);
    const local = await request(within(accountPath(id, '/add'), databaseId), { method: 'POST', body: { ids } }).catch(() => null);
    if (!local) return;
    directories.delete(accountPath(id));
    people.forEach((a, i) => added.set(a.id, local[i]));
  }));
  return added;
}

function toItem(authorId, i) {
  return {
    key: itemKey(authorId, i.remoteId), authorId, remoteId: i.remoteId, postId: i.postId, ignored: !!i.ignored,
    title: i.title || i.localTitle || i.remoteId, publishedAt: i.publishedAt ?? '',
    url: webLink(i.sourceUrl), plan: i.plan, updatedAt: i.updatedAt,
    status: i.status, hidden: i.hidden, reason: i.reason,
    modified: i.localModified ? { at: i.editedAt, parts: i.modifiedFields } : null,
  };
}

/** What the authors have posted, as their platform listed it last, and how each of these posts stands. */
async function lists(authorIds) {
  if (!authorIds.length) return [];
  const ignoreRevision = settled;
  const query = new URLSearchParams({ authorIds: authorIds.join(',') });
  const groups = await request('/sync/lists?' + query);
  return groups.map(({ authorId, fetchedAt, items }) => ({
    authorId, fetchedAt, ignoreRevision, items: items.map((item) => toItem(authorId, item)),
  }));
}

async function enqueue(path, body) {
  const result = await request('/sync/' + path, { method: 'POST', body });
  // Short jobs may already be in history, including those of a platform that is not connected.
  readTasks().catch(() => {});
  return result;
}

// A just-unignored row is immediately selectable. Let its write reach the
// service first, and never submit a queued action to a new database.
async function submit(path, items) {
  const at = generation;
  await writes;
  if (generation !== at) throw new DOMException('Reset', 'AbortError');
  return enqueue(path, { items });
}

export const sync = {
  scope, addAuthors, lists, ignore, pending, acknowledge,
  refreshAuthors: (platformId) => request(accountPath(platformId, '/refresh'), { method: 'POST' }).catch(() => null),
  // Without a range the service reads an author's whole history. Both days
  // count, and they are days of publication in the database's time zone.
  fetchLists: (authorIds, { sinceLastSync, from, to } = {}) => enqueue('lists', { authorIds, sinceLastSync, from, to }),
  /** Save posts that are not in the database yet. */
  save: (posts) => submit('runs', posts.map(({ authorId, remoteId }) => ({ authorId, remoteId }))),
  /** Fetch the latest version of saved posts, which changes nothing about them (see updates.js). restore: also of those
   * that are the same as before on the platform but were modified here, to take that back */
  fetchUpdates: (posts, { restore } = {}) => submit('updates', posts.map(({ authorId, remoteId }) => ({ authorId, remoteId, ...(restore && { restore }) }))),
};
