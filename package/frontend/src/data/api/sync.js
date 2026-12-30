import { toAuthor, toPlatform } from './catalog.js';
import { connections } from './connections.js';
import { libraries, within } from './libraries.js';
import { emit, events, store } from './events.js';
import { fileUrl } from './files.js';
import { request } from './http.js';
import { readTasks } from './tasks.js';

// Every library has an account of its own on a platform, with its own list of authors. account: { platformId, databaseId }
const accountPath = (account, action = '') => within('/connections/' + encodeURIComponent(account.platformId) + '/authors' + action, account.databaseId);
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
        emit('checklists', { authorIds: [...new Set(items.map((i) => i.authorId))] });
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

// A checklist can change after each saved post. Reuse the much larger account
// directories across those updates, but never across a login or library switch.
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

async function directory(account) {
  const path = accountPath(account);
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
 * → { accounts, authors }: a platform of a library with everybody whose posts can be synced there. With one library that
 * is one account for each platform, and its id is the platform's. account: the one an author is listed with
 */
async function scope() {
  const states = connections.getSnapshot(), { list: open, several } = libraries.getSnapshot();
  const [groups, library, lists] = await Promise.all([
    request('/sync/scope'),
    request('/authors'),
    Promise.all(states.map(async (c) => [c.key, c.state === 'disconnected' ? [] : await directory(c)])),
  ]);
  const local = new Map(library.map((a) => [a.id, a]));
  const byAccount = new Map(lists);
  const accounts = [], authors = [];
  for (const databaseId of several ? open.filter((l) => l.available).map((l) => l.id) : [undefined]) for (const { id: platformId, name, authors: saved } of groups) {
    const c = states.find((row) => row.platformId === platformId && (!several || row.databaseId === databaseId));
    const list = byAccount.get(c?.key) ?? [], id = several ? databaseId + '/' + platformId : platformId;
    const account = {
      ...toPlatform({ ...c, id: platformId, name, builtin: true }), id, platformId, databaseId, connection: c?.state ?? 'disconnected',
      refreshing: c?.progress?.kind === 'refresh', accountIds: list.map((a) => a.id),
    };
    accounts.push(account);
    for (const a of saved) {
      if (several && a.databaseId !== databaseId) continue;
      const details = local.get(a.id);
      authors.push({ ...(details && toAuthor(details)), ...a, platformId, account: id, inLibrary: true });
    }
    // Only the server knows whether a handle belongs to the same account.
    // Remote IDs are scoped by platform and must never be sent as local IDs.
    for (const a of list) if (!a.inLibrary) {
      authors.push({
        id: 'account:' + id + ':' + a.id, platformId, databaseId, account: id, remoteId: a.id,
        name: a.name || a.handle, handle: a.handle, inLibrary: false,
        url: webLink(account.authorUrl.replace('{handle}', encodeURIComponent(a.handle))),
      });
    }
  }
  return { accounts, authors };
}

// One atomic insert per account. Keep the successful mappings even if the
// other one disconnected. The HTTP client already announced any errors.
async function addAuthors(authors) {
  const groups = Map.groupBy(authors, (a) => a.account);
  const added = new Map();
  await Promise.all([...groups.values()].map(async (people) => {
    const ids = people.map((a) => a.remoteId);
    const local = await request(accountPath(people[0], '/add'), { method: 'POST', body: { ids } }).catch(() => null);
    if (!local) return;
    directories.delete(accountPath(people[0]));
    people.forEach((a, i) => added.set(a.id, local[i]));
  }));
  return added;
}

const fieldNames = { publishedAt: 'published', coverId: 'cover' };

function toItem(authorId, i) {
  return {
    key: itemKey(authorId, i.remoteId), authorId, remoteId: i.remoteId, postId: i.postId, ignored: !!i.ignored,
    title: i.title || i.localTitle || i.remoteId, publishedAt: i.publishedAt ?? '',
    url: webLink(i.sourceUrl), plan: i.plan, updatedAt: i.updatedAt,
    status: i.status, hidden: i.hidden, reason: i.reason,
    modified: i.localModified ? {
      at: i.editedAt, title: i.localTitle, cover: fileUrl(i.localCoverId),
      parts: i.modifiedFields.map((name) => fieldNames[name] ?? name),
    } : null,
  };
}

async function checklists(authorIds) {
  if (!authorIds.length) return [];
  const ignoreRevision = settled;
  const query = new URLSearchParams({ authorIds: authorIds.join(',') });
  const groups = await request('/sync/checklists?' + query);
  return groups.map(({ authorId, checkedAt, items }) => ({
    authorId, checkedAt, ignoreRevision, items: items.map((item) => toItem(authorId, item)),
  }));
}

async function enqueue(path, body) {
  const result = await request('/sync/' + path, { method: 'POST', body });
  // Short jobs may already be in history, including disconnected checks.
  readTasks().catch(() => {});
  return result;
}

export const sync = {
  scope, addAuthors, checklists, ignore, pending, acknowledge,
  refreshAuthors: (account) => request(accountPath(account, '/refresh'), { method: 'POST' }).catch(() => null),
  // Without a range the service reads an author's whole history. Both days
  // count, and they are days of publication in the library's time zone.
  checkStatus: (authorIds, { sinceLastSync, from, to } = {}) => enqueue('checks', { authorIds, sinceLastSync, from, to }),
  async submit(type, selected) {
    // A just-unignored row is immediately selectable. Let its write reach
    // the service first, and never submit a queued action to a new library.
    const at = generation;
    await writes;
    if (generation !== at) throw new DOMException('Reset', 'AbortError');
    const update = type === 'update-check';
    const items = selected.map(({ authorId, remoteId, overwrite }) => ({
      authorId, remoteId, ...(!update && overwrite === true && { overwrite: true }),
    }));
    return enqueue(update ? 'updates' : 'runs', { items });
  },
};
