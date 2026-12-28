// Isolated until the search, statistics and snapshot screens are connected.
import * as backend from './backend.js';
import * as snapshotBackend from './snapshots.js';
import * as indexBackend from './indexing.js';
import * as statsBackend from './stats.js';
import * as favoritesBackend from './favorites.js';
import { gather, gatherFavorites } from '../domain/search.js';
import { daySeries } from '../domain/stats.js';
const LATENCY = { read: [80, 200], write: [160, 320], auth: [420, 680], heavy: [1400, 2000] };
const wait = (ms) => new Promise((r) => setTimeout(r, ms));
const jitter = ([a, b]) => a + Math.random() * (b - a);
const copy = (v) => (v == null ? v : structuredClone(v));

async function call(kind, fn) {
  await wait(jitter(LATENCY[kind]));
  return copy(await fn());
}

// ------------------------------------------------------------------ snapshots (data security)
/**
 * overview → { dbPath, storage (bytes, the whole history), head, busy, current: { authors, posts },
 *              pending: { ...changes summary, authors: [{ id, changes }], shared }, snapshots: [{ id, name, createdAt, source, totals, changes, previews }] (oldest first) }
 * changes(id | 'working') → { base, summary, groups: [{ kind, change, count, items }], files: { total, items: [{ path, change }] } }
 */
export const backup = {
  overview: () => call('read', snapshotBackend.getBackup),
  changes: (id) => call('read', () => snapshotBackend.getChanges(id)),
  /** authorIds: whose changes the snapshot saves. Can only be empty when all that has changed belongs to the whole library (`shared`). */
  create: (name, authorIds) => call('write', () => snapshotBackend.createSnapshot(name, authorIds)),
  load: (id, opts) => call('heavy', () => snapshotBackend.loadSnapshot(id, opts)),
  /**
   * Any snapshot can be deleted. It only leaves the timeline and stays in the history, so that `restore` brings it back. When it
   * is the `head`, the one before it on the timeline takes that place, and what only it had saved is pending again.
   * With the last one the history itself is deleted, for good and with everything that was deleted from the timeline before.
   * That is only done with `last`: true. → { ok, erased (was that it) } | { ok: false, error: 'last' (it is the last one, and nobody said so) |
   *   'busy' (snapshots are being created, exported or imported; only matters for the last one) | 'gone' }
   */
  remove: (id, opts) => call('write', () => snapshotBackend.deleteSnapshot(id, opts)),
  /** → { ok }. Not ok once the history is gone */
  restore: (id) => call('write', () => snapshotBackend.restoreSnapshot(id)),
  exportTo: (input) => call('write', () => snapshotBackend.exportSnapshots(input)),
  inspect: (path) => call('read', () => snapshotBackend.inspectArchive(path)),
  importFrom: (path) => call('write', () => snapshotBackend.importArchive(path)),
};

/**
 * A search in several ways at once, each of which takes the time it takes. ways: { [id]: { of(query): what the way needs to know of it, or null when it is
 * not wanted · ask(that, onStage) → its part of the result } } · join(parts): all of them as one result · amountOf(part): how much
 * a way has found · topics: what the answers depend on → { run(query, tell) → stop() }, see `search`
 */
function searching(ways, { join, amountOf, topics }) {
  /** What each way was asked last, for as long as nothing changes: another word is no reason to look at a picture again. */
  const jobs = new Map();        // way → { key, state, part, heard: who wants to know }
  backend.onChange((topic) => { if (topics.includes(topic)) jobs.clear(); });
  function jobOf(id, about) {
    const key = JSON.stringify(about), kept = jobs.get(id);
    if (kept?.key === key && kept.state !== 'failed') return kept;
    const job = { key, state: 'running', part: null, heard: new Set() };
    const set = (state, part = null) => { Object.assign(job, { state, part }); for (const fn of job.heard) fn(); };
    ways[id].ask(about, (stage) => set(stage)).then((part) => set('done', part), () => set('failed'));
    jobs.set(id, job);
    return job;
  }
  return {
    run(query, tell) {
      const mine = Object.keys(ways).filter((id) => ways[id].of(query)).map((id) => ({ id, job: jobOf(id, ways[id].of(query)) }));
      const say = () => tell({
        ways: mine.map(({ id, job: { state, part } }) => ({ id, state, found: part && amountOf(part) })), done: mine.every(({ job }) => job.state === 'done' || job.state === 'failed'),
        ...join(Object.fromEntries(mine.map(({ id, job }) => [id, job.part]))),
      });
      for (const { job } of mine) job.heard.add(say);
      say();
      return () => { for (const { job } of mine) job.heard.delete(say); };
    },
  };
}
/**
 * run(query, tell) → stop(). Searches in several ways at once, and each takes the time it takes:
 *   'words'   the letters themselves, and the names of authors. Quick
 *   'meaning' what is close in meaning (fuzzy); needs a working text index model
 *   'scenes'  pictures that show what the words say, when the domain 'image' is chosen; left out without a working image index model
 *   'picture' pictures that look like another one (picture: its address); needs a working image index model
 * query: { text, domains, fuzzy, picture }. domains: { platforms: [id], authors: [id], title, body, image, files, notes }: the
 *   places to look, taken together; for a picture only platforms and authors count, and none means everywhere
 * tell(found): at once, and again whenever one of the ways is further. The search is only over when `done` says so:
 *   { ways: [{ id, state: 'loading' (its model is not in memory yet) | 'running' | 'done' | 'failed', found (how much, once it is done) }], done,
 *     authors, posts: [{ post, author, matched: ['title' | 'body' | 'image' | 'files' | 'notes'], titleRanges, snippet, image,
 *       files: [{ id, name, kind, ranges, snippet }], notes: [{ fileId, name, kind, snippet }], similar (found by its meaning only) }],
 *     total, similar: how many posts have the words, and how many more are close in meaning; the first ones of each are in `posts`,
 *     scenes, images: what 'scenes' and 'picture' have found, the closest first: [{ id, url, name, cover (it is that of its post, and no file of its own), post: { id, title }, author }],
 *     searched: how many indexed pictures were compared with `picture` }
 *   What came first stays where it is: posts that are only similar follow those that have the words.
 */
export const search = searching({
  words: { of: (q) => q.text && [q.text, q.domains], ask: ([text, domains]) => call('read', () => { const { ids, ...found } = backend.search(text, domains); return found; }) },
  meaning: { of: (q) => q.text && q.fuzzy && [q.text, q.domains], ask: ([text, domains], onStage) => call('read', () => indexBackend.searchByMeaning(text, domains, onStage)) },
  scenes: { of: (q) => q.text && q.domains.image && indexBackend.works('image') && [q.text], ask: ([text], onStage) => call('read', () => indexBackend.searchForImages(text, onStage)) },
  picture: { of: (q) => q.picture && [q.picture, { platforms: q.domains.platforms, authors: q.domains.authors }], ask: ([url, scope], onStage) => call('read', () => indexBackend.searchByImage(url, scope, onStage)) },
}, { join: gather, amountOf: ({ total, authors, images }) => images?.length ?? total + (authors?.length ?? 0), topics: ['library', 'index', 'settings'] });

export const favoriteSearch = searching({
    words: { of: (q) => q.text && [q.text, q.fields], ask: ([text, fields]) => call('read', () => favoritesBackend.searchWords(text, fields)) },
    meaning: { of: (q) => q.text && q.fuzzy && [q.text, q.fields], ask: ([text, fields], onStage) => call('read', () => favoritesBackend.searchMeaning(text, fields, onStage)) },
    scenes: { of: (q) => q.text && q.fields.image && indexBackend.works('image') && [q.text], ask: ([text], onStage) => call('read', () => favoritesBackend.searchScenes(text, onStage)) },
    picture: { of: (q) => q.picture && [q.picture], ask: ([url], onStage) => call('read', () => favoritesBackend.searchPicture(url, onStage)) },
}, { join: gatherFavorites, amountOf: ({ hits }) => hits.length, topics: ['library', 'index', 'settings', 'favorites'] });
export const stats = {
  overview: () => call('read', () => { const { days, ...rest } = statsBackend.getStats(); return { days: daySeries(days, statsBackend.today()), ...rest }; }),
  /** → [{ id, title, cover, author }]: the posts saved on a day ('YYYY-MM-DD'), the latest first */
  day: (day) => call('read', () => statsBackend.getDay(day)),
  space: (scope) => call('read', () => statsBackend.getSpace(scope)),
  files: (query) => call('read', () => statsBackend.getFiles(query)),
};
export const indexing = {
  /** Every post by author, newest first: [{ id, name, avatar, platformId, platform, posts: [{ id, title, publishedAt, status, notes (how many are written on its media), files: [{ id, kind, status }], others (files that cannot be indexed), state }] }] */
  map: () => call('read', indexBackend.getIndexMap),
  /** → { [post id]: cover address } */
  covers: (authorId) => call('read', () => indexBackend.getIndexCovers(authorId)),
  /** → [{ id, name, ext, type (see FILE_KINDS), size, kind (null: cannot be indexed), url, status, error }] */
  files: (postId) => call('read', () => indexBackend.getIndexFiles(postId)),
  /** ids: posts and files. What is up to date is skipped unless `again`. → { accepted, skipped, blocked (no model for them) } */
  submit: (ids, opts) => call('write', () => indexBackend.submitIndex(ids, opts)),
};
