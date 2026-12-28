// The data layer's public API. The UI never talks to the backend directly: it goes through the bridge hooks,
// which call these functions. Today they are served by the in-memory mock backend (backend · access · snapshots · indexing · stats · media · favorites);
// replacing those modules with an HTTP/SSE client against the Go service keeps this surface unchanged.
import * as backend from '../mock/backend.js';
import * as accessBackend from '../mock/access.js';
import * as snapshotBackend from '../mock/snapshots.js';
import * as indexBackend from '../mock/indexing.js';
import * as statsBackend from '../mock/stats.js';
import * as mediaBackend from '../mock/media.js';
import * as favoritesBackend from '../mock/favorites.js';
import { stripIllegal, validateTemplate } from '../domain/filename.js';
import { gather, gatherFavorites } from '../domain/search.js';
import { daySeries } from '../domain/stats.js';
export { FILE_KINDS, kindOfExt } from '../domain/fileKinds.js';
export { reminderStep } from '../domain/indexing.js';
export { IDLE_AFTER } from '../domain/stats.js';
export { NOTE_LIMITS, mediaKindOf } from '../domain/media.js';
export { sortAuthors, sortFavorites } from '../domain/order.js';
export { FAVORITE_KINDS, favoriteKind, nameOf } from '../domain/favorites.js';

const LATENCY = { read: [80, 200], write: [160, 320], auth: [420, 680], heavy: [1400, 2000] };
const wait = (ms) => new Promise((r) => setTimeout(r, ms));
const jitter = ([a, b]) => a + Math.random() * (b - a);
const copy = (v) => (v == null ? v : structuredClone(v));

async function call(kind, fn) {
  await wait(jitter(LATENCY[kind]));
  return copy(await fn());
}

/** A pushed value (tasks, connections, settings): subscribe + current snapshot, for useSyncExternalStore. topics: one, or several */
function live(topics, read) {
  let snapshot = copy(read());
  const subs = new Set();
  backend.onChange((t) => {
    if (![topics].flat().includes(t)) return;
    snapshot = copy(read());
    for (const fn of subs) fn();
  });
  return {
    subscribe: (fn) => { subs.add(fn); return () => subs.delete(fn); },
    getSnapshot: () => snapshot,
  };
}

/**
 * A pushed value whose part `key` answers at once when it is changed: the change shows right away, over the value the
 * backend has, until it is written and that value has caught up (or disagrees, and wins). One write at a time, so that
 * quick changes arrive in order; what changes in the meantime goes out together with the next one.
 */
function optimistic(store, key, save) {
  const over = (a, b) => ({ ...a, ...Object.fromEntries(Object.entries(b).map(([k, v]) => [k, v && typeof v === 'object' && !Array.isArray(v) ? over(a?.[k], v) : v])) });
  const subs = new Set();
  let ahead = null, waiting = null, writing = false, shown = store.getSnapshot();
  const show = () => { const now = store.getSnapshot(); shown = ahead ? { ...now, [key]: over(now[key], ahead) } : now; for (const fn of subs) fn(); };
  store.subscribe(show);
  return {
    subscribe: (fn) => { subs.add(fn); return () => subs.delete(fn); },
    getSnapshot: () => shown,
    async change(patch) {
      ahead = over(ahead, patch);
      waiting = over(waiting, patch);
      show();
      if (writing) return;
      writing = true;
      try { while (waiting) { const next = waiting; waiting = null; await save(next); } } finally { writing = false; waiting = null; ahead = null; show(); }
    },
  };
}

// ------------------------------------------------------------------ change notifications
/** Topics: library · checklists · connections · tasks · settings · access · mcp · snapshots · index · indexing · stats · favorites */
export const events = { subscribe: (fn) => backend.onChange(fn) };

// ------------------------------------------------------------------ access: sign-in, server mode, MCP service, first run
/**
 * Live: { locked, firstRun, local (this is the computer PostPock runs on, not another device), password: { enabled, changedAt, minLength },
 *         server: { enabled, running, port, addresses: [{ id, kind, name, ip, url }] },
 *         mcp: { enabled, endpoint, keys, lastUsedAt } }
 * Server mode is read when the service starts: `enabled` is the saved choice, `running` what is in effect now.
 */
export const access = {
  ...live('access', accessBackend.getAccess),
  /** → { ok } | { ok: false, retryIn? } */
  login: (password) => call('auth', () => accessBackend.login(password)),
  lock: () => call('write', accessBackend.lock),
  /** Turn password login on (current omitted) or change it. → { ok } | { ok: false, error: 'wrong' | 'tooShort' } */
  setPassword: (input) => call('auth', () => accessBackend.setPassword(input)),
  disablePassword: (current) => call('auth', () => accessBackend.disablePassword(current)),
  setServer: (enabled) => call('write', () => accessBackend.setServer(enabled)),
  setMcp: (enabled) => call('write', () => accessBackend.setMcp(enabled)),
  /** First launch: { password?: string, server: bool, mcp: bool } */
  completeSetup: (choices) => call('write', () => accessBackend.completeSetup(choices)),
};

// ------------------------------------------------------------------ MCP keys
/**
 * key: { id, name, last4, createdAt, lastUsedAt, scope: { authorIds, future },
 *        permissions: { platform: { query, create, edit, delete }, author: { query, create, edit, delete },
 *                       post: { view, create, editMeta, editContent, delete }, export: bool } }
 * The full secret is only returned by create and regenerate.
 */
export const mcp = {
  PERMISSIONS: accessBackend.PERMISSIONS,
  keys: () => call('read', accessBackend.listKeys),
  /** Every platform and author, for choosing a key's scope. */
  directory: () => call('read', backend.getAuthorDirectory),
  create: (input) => call('write', () => accessBackend.createKey(input)),
  update: (id, input) => call('write', () => accessBackend.updateKey(id, input)),
  remove: (id) => call('write', () => accessBackend.deleteKey(id)),
  regenerate: (id) => call('write', () => accessBackend.regenerateKey(id)),
  /** The settings an MCP client needs to connect with a key (MCP over HTTP, bearer token), ready to paste. */
  clientConfig: (endpoint, secret) => JSON.stringify({
    mcpServers: { postpock: { type: 'http', url: endpoint, headers: { Authorization: `Bearer ${secret}` } } },
  }, null, 2),
};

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

// ------------------------------------------------------------------ library
export const library = {
  /** Of an author, unfollowedAt: when it was noticed that the account does not follow or support them any more (see sync.scope). They stay all the same. null: it does, or never has */
  home: () => call('read', backend.getHome),
  platforms: () => call('read', backend.getPlatforms),
  authors: () => call('read', backend.listAuthors),
  /** stats.unindexed: posts that are not in the text index (0 while there is no model to index them) */
  author: (id) => call('read', () => {
    const a = backend.getAuthor(id);
    return a && { ...a, stats: { ...a.stats, unindexed: indexBackend.countUnindexed(id) } };
  }),
  posts: (authorId, query) => call('read', () => backend.listPosts(authorId, query)),
  /**
   * index: how the post stands (see indexing.map), or null while nothing has ever been set up for indexing
   * removedAt (in lists of posts too): when it was noticed that a synced post is gone from its platform, so that there is no other copy of it left; it stays
   *   here all the same. null as long as it is there, and for a post that was added by hand
   */
  post: (id) => call('read', () => { const p = backend.getPost(id); return p && { ...p, index: indexBackend.getPostIndex(id) }; }),
  recordView: (postId) => call('write', () => { const before = backend.recordView(postId); if (before !== undefined) statsBackend.countView(postId, before); }),
  randomPost: (excludeId) => call('read', () => backend.randomPost(excludeId)),
  sampleCovers: (n) => call('read', () => backend.sampleCovers(n)),
  createAuthor: (input) => call('write', () => backend.createAuthor(input)),
  updateAuthor: (id, patch) => call('write', () => backend.updateAuthor(id, patch)),
  createPlatform: (input) => call('write', () => backend.createPlatform(input)),
  /** patch: any of { name, color, icon, site, authorUrl }; icon is null (the name's initial), 'letter:X' or an icon name */
  updatePlatform: (id, patch) => call('write', () => backend.updatePlatform(id, patch)),
  /**
   * input: { title, subtitle, publishedAt, cover, blocks }. Blocks are described in domain/content.js; one that shows a
   * file names it ({ fileId }) or brings a new one ({ upload }, from importImage / importFile). cover: an upload, or
   * null for the first picture.
   */
  createPost: (authorId, input) => call('write', () => backend.createPost(authorId, input)),
  /** patch: any of the above plus archivedAt; blocks replace the whole body. → the post as it is now */
  updatePost: (id, patch) => call('write', () => { const p = backend.updatePost(id, patch); return p && { ...p, index: indexBackend.getPostIndex(id) }; }),
  setPlatformOrder: (ids) => call('write', () => backend.setPlatformOrder(ids)),

  /** The ids of all posts of an author, for choosing every one of them. */
  postIds: (authorId) => call('read', () => backend.getPostIds(authorId)),
  /**
   * → { deleted (how many), only (how many of them are gone from their platform), undo }. Posts go at once, with their files, notes and index
   * entries. For ten minutes `undo` brings them back as they were. One that came from a platform is 'unsynced' in the checklists again, and
   * can be synced anew, unless the platform does not have it any more either.
   */
  deletePosts: (ids) => call('write', () => backend.deletePosts(ids)),
  /** → { ok }. Not ok: it is too late, or their author is gone by now */
  restorePosts: (undo) => call('write', () => backend.restorePosts(undo)),
  /**
   * What is deleted together with an author ({ authorId }) or a platform ({ platformId }), to be shown before it is:
   *   { authors, posts, files, bytes, only: how many of the posts are gone from their platform, looks: [{ id, cover, avatar }] (a few of the posts, or of the authors on a platform; those have an avatar),
   *     account: the one that is signed in to the platform, or null,
   *     snapshot: { id, name, createdAt } that it can be brought back from, or null, unsaved: how many changes of these authors are not in it }
   */
  wouldDelete: (part) => call('read', () => {
    const space = statsBackend.getSpace(part);
    if (!space) return null;
    const { authors, posts, files, bytes } = space.sum;
    return { authors, posts, files, bytes, only: backend.countOnly(authorIdsOf(part)), looks: space.parts.slice(0, 5).map(({ id, cover, avatar = null }) => ({ id, cover, avatar })), account: part.platformId ? backend.getAccount(part.platformId) : null, ...snapshotBackend.savedOf(authorIdsOf(part)) };
  }),
  /**
   * An author goes with all posts, files, notes, index entries and page settings, and a platform with all its authors. This
   * can't be undone. Tasks that have nothing else to do are canceled. A platform with a connector can be used again afterwards: only
   * its sign-in and the changes to its looks are deleted with it.
   * snapshot: the name of a snapshot to create first, with everything that is deleted. → { ok } | { ok: false, error: 'busy' }
   *   (another snapshot is being created; nothing was deleted)
   */
  deleteAuthor: (id, opts) => deleteWith({ authorId: id }, opts, () => backend.deleteAuthor(id)),
  deletePlatform: (id, opts) => deleteWith({ platformId: id }, opts, () => backend.deletePlatform(id)),
};
const authorIdsOf = ({ authorId, platformId }) => (authorId ? [authorId] : backend.authorsOn(platformId));
const deleteWith = (part, { snapshot } = {}, run) => call(snapshot ? 'heavy' : 'write', () => (snapshot && !snapshotBackend.saveNow(snapshot, authorIdsOf(part)) ? { ok: false, error: 'busy' } : run()));

/** Per-author page settings (sort, columns). Saved optimistically: callers never wait for the write. */
export const views = {
  get: (authorId) => call('read', () => backend.getAuthorView(authorId)),
  save: (authorId, view) => { call('write', () => backend.saveAuthorView(authorId, view)).catch(() => {}); },
};

/** Home page settings (author sort and custom order). Saved optimistically, like the author views. */
export const homeView = {
  save: (view) => { call('write', () => backend.saveHomeView(view)).catch(() => {}); },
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

// ------------------------------------------------------------------ favorites
/**
 * Whole posts, and single files of any type, that are kept at hand. Each is known by the id of the post or the file, and is
 * a favorite for as long as that is in the library: with a deleted post they are gone, and with a restored one they are back. They are part
 * of the database, and of its snapshots.
 * Live: { on: { [id of a post or file]: true } }
 * set(change): { [id]: true | false }. Shows at once; saved in the background. Something that is taken out and added again within ten
 *   minutes finds its date and its place in the custom order again.
 * all() → { items: [favorite] in no order (see domain/favorites.js and `sortFavorites`), view }
 *   view: the page settings { sort: 'added-desc' | 'added-asc' | 'published-desc' | 'author' | 'name' | 'custom', order: [id]: the custom order,
 *     size: how high the rows are, 1–6 (null: as it suits the window), titles: are they shown }
 * search: the same as `search` of the library, among the favorites alone. query: { text, fields: { title (with the name of the author), body, image, files,
 *   notes } (none: all of them), fuzzy, picture }. Of a file only what belongs to it is looked through: its name, its text, its caption, its
 *   notes, and the title of its post. → { ways, done, searched, hits: [{ way (that found it first), id, and for 'words' and 'meaning' what a post has in
 *   the results of the library, authorRanges }] }: those with the words first, then what is close in meaning, what shows it, and what looks like the picture
 */
const { change: changeFavorites, ...favoritesState } = optimistic(live(['favorites', 'library'], favoritesBackend.getFavorites), 'on', (change) => call('write', () => favoritesBackend.setFavorites(change)));
export const favorites = {
  ...favoritesState,
  set: (change) => { changeFavorites(change).catch(() => {}); },
  all: () => call('read', favoritesBackend.listFavorites),
  /** Saved optimistically, like the author views. */
  saveView: (view) => { call('write', () => favoritesBackend.saveFavoritesView(view)).catch(() => {}); },
  search: searching({
    words: { of: (q) => q.text && [q.text, q.fields], ask: ([text, fields]) => call('read', () => favoritesBackend.searchWords(text, fields)) },
    meaning: { of: (q) => q.text && q.fuzzy && [q.text, q.fields], ask: ([text, fields], onStage) => call('read', () => favoritesBackend.searchMeaning(text, fields, onStage)) },
    scenes: { of: (q) => q.text && q.fields.image && indexBackend.works('image') && [q.text], ask: ([text], onStage) => call('read', () => favoritesBackend.searchScenes(text, onStage)) },
    picture: { of: (q) => q.picture && [q.picture], ask: ([url], onStage) => call('read', () => favoritesBackend.searchPicture(url, onStage)) },
  }, { join: gatherFavorites, amountOf: ({ hits }) => hits.length, topics: ['library', 'index', 'settings', 'favorites'] }),
};

// ------------------------------------------------------------------ media: the multimedia page and the lightbox
/**
 * find(query) → every picture, video and recording that is asked about (covers are none of them), by id: lists of many thousands stay light, and
 *   what is looked at keeps its order while new posts arrive. The files themselves are read with `items`. With `fuzzy` or
 *   `like` a model has to do its part first: whoever is in a hurry asks for the words alone as well.
 *   query: { platforms: [id], authors: [id] (where to look, taken together; neither: everywhere) or postId,
 *            kind: 'image' | 'video' | 'audio', noted (only with notes), unindexed (the picture, or the notes on it),
 *            text, fields: { title (of the post, with its author), name (of the file), notes } (where the words are looked for), fuzzy (also what is close in meaning),
 *            like: address of a picture (only what looks like it, the most alike first; needs a working image index model),
 *            sort: 'library' (platforms and authors in the order of the home page, posts in that of each author's page, files
 *                  as in the post) | 'published-desc' | 'published-asc' | 'archived-desc' | 'size-desc' | 'random' (by `seed`) }
 *   → { ids, similar (how many of them are only close in meaning), starts (where in ids another post begins), counts: { image, video, audio } (whatever `kind` is set to),
 *       groups: [{ start, count, posts, author | month ('YYYY-MM') }] for the orders that have some,
 *       parts: the platforms, or with one platform chosen its authors: [{ type, id, name, count, preview, color, icon | avatar }],
 *       searched: with `like`, how many indexed pictures were looked at }
 * items(ids) → [{ id, kind, name, ext, size, url, preview (a small picture to show for it, or null), alt, width,
 *                 height, duration (seconds), savedAt, index (of a picture in the image index, see indexing; null for video and
 *                 audio), notes (see domain/media.js), notesIndex (they are part of the text index of the post: how that
 *                 stands, null while nothing is written), post: { id, title }, author, platform }]
 * pick(scope, { count, seed }) → a few pictures from different posts, as items: others for every seed
 */
export const media = {
  find: (query) => call('read', () => mediaBackend.findMedia(query)),
  items: (ids) => call('read', () => mediaBackend.getMedia(ids)),
  pick: (scope, opts) => call('read', () => mediaBackend.pickMedia(scope, opts)),
  /** All notes of a file, in place of the ones it had. → the file as it is now, or null if it is gone */
  saveNotes: (id, notes) => call('write', () => mediaBackend.saveNotes(id, notes)),
  /** Any files of the library: one as it is, several as an archive. ids: of files, or of posts for all the files in them. → { url, name, temporary (to be released once it has been fetched) } | null */
  download: (ids) => call('write', () => mediaBackend.getDownload(ids)),
};
/** Page settings of the multimedia page (scope: see backend.getMultimediaView). Saved optimistically, like the author views. */
export const multimediaView = {
  get: (scope) => call('read', () => backend.getMultimediaView(scope)),
  save: (scope, view) => { call('write', () => backend.saveMultimediaView(scope, view)).catch(() => {}); },
};

// ------------------------------------------------------------------ indexing
/**
 * Live: { lastIndexedAt, unindexed (posts that are not in the text index),
 *         coverage: { posts, images, documents }, each { total, none, queued, stale, failed, indexed },
 *         ready: { text, image } — the name of the working model of each kind, or null; fuzzy search needs the first,
 *                                  search by image the second,
 *         models: [{ id, kind: 'text' | 'image', name, size, pace: 'light' | 'balanced' | 'precise', gpu (recommended),
 *                    state: 'none' | 'downloading' | 'failed' | 'ready', inUse, progress: { stage, done, total }, error,
 *                    indexed (entries made with it) }],
 *         gpu: { checkedAt, checking, steps: [{ id: 'card' | 'cuda' | 'cudnn' | 'components', state: 'todo' | 'waiting' |
 *                        'checking' | 'available' | 'downloading' | 'failed' | 'ok', need (version), size, installed (its files are
 *                        on this computer, whether or not they can be used), progress, error }],
 *                cards: [{ id, name, memory, driver, cuda, cudnn, usable }], ready, enabled, devices: [card id] },
 *         settings: { onSync, onCreate: { enabled, text, image, files },
 *                     auto: { enabled, rules: { count, age: { on, x, remind, background } } }, remindersOff },
 *         reminder: { rules: ['count' | 'age'], started (indexing began by itself), covers } | null }
 * The text index of a post covers its title, the name of its author, its text, and the notes on its pictures, video and
 * audio; so a post whose notes have changed is 'stale'. The image index covers its cover and its pictures.
 * Statuses of a post or file: 'none' | 'queued' | 'stale' | 'failed' | 'indexed'. Whether an entry is still good is for
 * the backend to say. A post as a whole can also be 'partial': indexed itself, but not all of its files.
 */
const { change: changeIndexSettings, ...indexingState } = optimistic(live('indexing', indexBackend.getIndexing), 'settings', (patch) => call('write', () => indexBackend.updateIndexSettings(patch)));
export const indexing = {
  ...indexingState,
  /** Every post by author, newest first: [{ id, name, avatar, platformId, platform, posts: [{ id, title, publishedAt, status, notes (how many are written on its media), files: [{ id, kind, status }], others (files that cannot be indexed), state }] }] */
  map: () => call('read', indexBackend.getIndexMap),
  /** → { [post id]: cover address } */
  covers: (authorId) => call('read', () => indexBackend.getIndexCovers(authorId)),
  /** → [{ id, name, ext, type (see FILE_KINDS), size, kind (null: cannot be indexed), url, status, error }] */
  files: (postId) => call('read', () => indexBackend.getIndexFiles(postId)),
  /** ids: posts and files. What is up to date is skipped unless `again`. → { accepted, skipped, blocked (no model for them) } */
  submit: (ids, opts) => call('write', () => indexBackend.submitIndex(ids, opts)),
  /** patch: any part of `settings`. Shows at once; saved in the background. */
  updateSettings: (patch) => { changeIndexSettings(patch).catch(() => {}); },
  dismissReminder: () => call('write', indexBackend.dismissReminder),
  muteReminders: () => call('write', indexBackend.muteReminders),
  downloadModel: (id) => call('write', () => indexBackend.downloadModel(id)),
  /** Clears the model's files, then downloads them again. */
  redownloadModel: (id) => call('write', () => indexBackend.downloadModel(id, { again: true })),
  cancelDownload: (id) => call('write', () => indexBackend.cancelDownload(id)),
  /** → { ok, outdated: entries that will have to be made again with this model } */
  chooseModel: (id) => call('write', () => indexBackend.chooseModel(id)),
  deleteModel: (id) => call('write', () => indexBackend.deleteModel(id)),
  checkGpu: () => call('write', indexBackend.checkGpu),
  installGpuComponents: () => call('write', indexBackend.installGpuComponents),
  /** Clears all that was downloaded for the graphics card, then downloads it again. Whether the card is used, and which one, is afterwards as it was before. */
  reinstallGpuComponents: () => call('write', () => indexBackend.installGpuComponents({ again: true })),
  /** Clears it, and switches the graphics card off. The driver, CUDA and cuDNN are none of it. Indexing that is under way goes on with the processor. */
  deleteGpuComponents: () => call('write', indexBackend.deleteGpuComponents),
  cancelGpuComponents: () => call('write', indexBackend.cancelGpuComponents),
  /** change: any of { enabled, devices } */
  setGpu: (change) => call('write', () => indexBackend.setGpu(change)),
};

// ------------------------------------------------------------------ statistics
/**
 * overview → { days: every day from the first one on record to today, see domain/stats.js,
 *              snapshots: [{ id, name, createdAt }], oldest first,
 *              storage: { files, snapshots, index, posts } (bytes of each part of the database folder),
 *              disk: { name, free } (the disk it is on), growth (bytes a day the folder has grown by, last 90 days) }
 * space(scope) → what takes up the room, in the whole library ({}), on a platform ({ platformId }) or of an author
 *   ({ authorId }); null when there is no such platform or author:
 *   { platform, author: where the scope lies, or null; sum; parts: [part], the largest first }
 *   sum:  { authors, posts, files, bytes, kinds: { [kind of file]: { posts (that are mostly this), files, bytes } } }
 *   part: { type: 'platform' | 'author' | 'post' | 'file', id, name, what it looks like (color, icon | avatar, cover | cover),
 *           …sum, parts: what it consists of }. The whole library: platforms and all their authors. A platform: authors
 *           and only the largest of their posts. An author: posts and all their files.
 * files(query) → the largest files. query: { platformId | authorId, kind, ext, size (a class), limit }
 *   { kind (as asked for, or null), total, bytes: of all that match; items: [{ id, name, ext, kind, size, url (pictures), cover (it is that of its post), post: { id, title }, author }],
 *     exts: [{ ext, files, bytes }]: the types there are of that kind; sizes: [{ id, from, files, bytes }]: by class }
 */
export const stats = {
  overview: () => call('read', () => { const { days, ...rest } = statsBackend.getStats(); return { days: daySeries(days, statsBackend.today()), ...rest }; }),
  /** → [{ id, title, cover, author }]: the posts saved on a day ('YYYY-MM-DD'), the latest first */
  day: (day) => call('read', () => statsBackend.getDay(day)),
  space: (scope) => call('read', () => statsBackend.getSpace(scope)),
  files: (query) => call('read', () => statsBackend.getFiles(query)),
  /** Time PostPock was in use, reported about once a minute. The only thing collected for the statistics alone. */
  addUse: (seconds) => { call('write', () => statsBackend.addUse(seconds)).catch(() => {}); },
};

// ------------------------------------------------------------------ connections
/**
 * Live: [{ platformId, name, color, icon, status, account, authors (how many are on the list of the account), since, … }]
 * status: 'connected' | 'expired' | 'disconnected', and from startLogin on, until it is one of these again:
 *   'awaiting'  a window to sign in has opened on the computer PostPock runs on (the `opened`-th one). It waits for
 *               confirmLogin, ten minutes at most
 *   'verifying' step: 'closing' the window · the 'account' is confirmed · its 'authors' are read, page by page, which can
 *               take minutes; found: so many by now
 *   'blocked'   the window could not be closed and somebody has to do it, then confirmLogin goes on. again: they said so,
 *               but it was still open. Ten minutes at most, too
 * The account, the list of its authors (which may be empty) and the session are saved together, once all of it was read. The
 * list can be read again later without signing in, see sync.refreshAuthors.
 * error: why the last attempt came to nothing; what there was before it is kept. Until the next one:
 *   'timeout' (nobody went on with it) | 'signedOut' | 'challenge' (the platform wants an extra check) | 'rateLimit' | 'network' |
 *   'incomplete' (the list could not be read to its end) | 'noBrowser' (neither Chrome nor Edge was found)
 */
export const connections = {
  ...live(['connections', 'sign-in'], backend.getConnections),
  /** Opens the window; while one is open, another in its place. */
  startLogin: (platformId) => call('write', () => backend.startLogin(platformId)),
  /** What was waited for is done: signed in ('awaiting'), or the window closed ('blocked'). */
  confirmLogin: (platformId) => call('write', () => backend.confirmLogin(platformId)),
  /** Ends the attempt, at any time before it is through. */
  cancelLogin: (platformId) => call('write', () => backend.cancelLogin(platformId)),
  disconnect: (platformId) => call('write', () => backend.disconnect(platformId)),
};

// ------------------------------------------------------------------ tasks
/**
 * Live: [{ id, type, state: 'queued' | 'running' | 'done' | 'failed' | 'canceled', stage, processed, total (0: nobody knows before the end), unit (null: posts,
 *          or what the type is about | 'bytes' | 'authors'), label, authors, platformId, createdAt, startedAt, finishedAt, result, error, archive }]
 */
export const tasks = {
  ...live('tasks', backend.getTasks),
  clearHistory: () => call('write', backend.clearTaskHistory),
  cancel: (id) => call('write', () => backend.cancelTask(id)),
};

// ------------------------------------------------------------------ sync
/**
 * There can be three versions of a post (see domain/versions.js): the remote original, which the platform has now; the local
 * original, which it had when the post was last synced; and the post in the library, which somebody may have changed since.
 *
 * scope → { platforms: [{ …, syncable, list: { readAt, authors (how many) } | null (nobody is signed in) }], authors: [author] }
 *   authors: those of the library, then everybody else on the lists of authors that the signed-in accounts follow and support.
 *   author: { id, name, handle, avatar, platformId, url (their page there), postCount, checkedAt, counts: { [status]: n, ignored } | null,
 *     inLibrary: false for somebody of whom nothing is saved yet. They can be checked and synced like all others, and come into the library
 *       with the first post that is saved,
 *     isNew: they were not on the list before the last reading, and nothing has been checked of them yet,
 *     unfollowedAt: when a reading missed somebody of the library who had been on the list of this account before; null for all others. Nobody
 *       leaves the library for that, and what was saved of them stays: only a user deletes. It is over once they are on the list again }
 * refreshAuthors(platformId) → { taskId }. Reads the list of a platform again, with the session there is. A task ('author-list') that waits for no other;
 *   result: { authors (on the list), added, unfollowed (of the library, missed for the first time) }. A reading that is not finished changes nothing.
 *
 * checklists → [{ author (as above), checkedAt, items: [{ key, authorId, remoteId, title (on the platform), publishedAt, url (there, or null), plan, postId, status, ignored, modified }] }]
 *   items: every post the platform has, and those it does not have any more, if they are here or were on the list before.
 *   status: 'unsynced' | 'synced' (both originals are the same) | 'updated' (they are not: there is an update) | 'only' (it is here, and gone from
 *     the platform: there is no other copy left. The post is not touched for that) | 'expired' (it is not here, and can't be opened there any more).
 *     An update check compares the two originals, and nothing else. A status check notices what is gone (`removed` in its result: saved posts
 *     that are missed for the first time), and so do the other tasks when they come across it.
 *   ignored: somebody does not want it. Only what is not here can be ignored. It has its status all the same, but counts nowhere as 'unsynced' and is never synced.
 *   modified: divides 'synced', 'updated' and 'only' further. null, or what somebody has changed since the post was synced:
 *     { at, parts: any of 'title' | 'subtitle' | 'published' | 'cover' | 'body', title, cover (as they are in the library) }
 */
export const sync = {
  scope: () => call('read', backend.getSyncScope),
  refreshAuthors: (platformId) => call('write', () => backend.refreshAuthors(platformId)),
  checklists: (authorIds) => call('read', () => backend.getChecklists(authorIds)),
  checkStatus: (authorIds) => call('write', () => backend.checkStatus(authorIds)),
  /** items: [{ authorId, remoteId }]. on: ignore them, until they are not any more; it outlasts every check. Those that are waiting to be synced are not. → { changed (how many) } */
  ignore: (items, on) => call('write', () => backend.ignorePosts(items, on)),
  /**
   * type: 'sync' | 'update-check'; items: [{ authorId, remoteId, overwrite }] → { taskId, accepted, skipped }
   * Posts that are ignored are skipped. Syncing puts the remote original in the place of the post. What was changed in a modified post is lost with that,
   * so it is only synced with `overwrite`: true, and skipped without. One that is modified while the task is already under way is kept
   * too (`kept` in the result of the task). Notes on files stay as long as the file is still in the post.
   */
  submit: (type, items) => call('write', () => backend.submitSync(type, items)),
};

// ------------------------------------------------------------------ export
/**
 * Files are exported as one ZIP archive, which the browser downloads: on whatever device somebody uses PostPock, that is
 * where it arrives. The file-name template describes the paths inside the archive.
 * preview → { root (the archive as a directory, see domain/exportPlan.js), files, bytes, dirs }
 * start → { taskId, files }. The archive is packed by a task, and stays until that is cleared from the history; until then
 *   the task has its name as `archive`, and it can be downloaded on every device.
 * archive(taskId) → { url, name } as soon as it can be fetched; null when there is none, as the export was canceled or
 *   cleared. Rejects when the export failed.
 */
export const exporter = {
  options: (query) => call('read', () => backend.getExportOptions(query)),
  dayPosts: (query) => call('read', () => backend.getDayPosts(query)),
  preview: (config, opts) => call('read', () => backend.previewExport(config, opts)),
  start: (config) => call('write', () => backend.startExport(config)),
  archive: (taskId) => call('write', () => backend.getArchive(taskId)),
  lastConfig: (scope) => call('read', () => backend.getLastExportConfig(scope)),
  saveConfig: (scope, config) => { call('write', () => backend.saveLastExportConfig(scope, config)).catch(() => {}); },
  /** Free text typed into a file-name template, without the characters a file name cannot hold. */
  filterText: (text) => stripIllegal(text),
  validate: (template) => validateTemplate(template),
};

// ------------------------------------------------------------------ settings
export const settings = {
  ...live('settings', backend.getSettings),
  update: (patch) => call('write', () => backend.updateSettings(patch)),
};

// ------------------------------------------------------------------ folders (for the folder picker)
export const folders = {
  roots: () => call('read', backend.fsRoots),
  /** opts.accept: file extensions to list alongside the folders */
  list: (path, opts) => call('read', () => backend.fsList(path, opts)),
  create: (dir, name) => call('write', () => backend.fsCreateFolder(dir, name)),
};

// ------------------------------------------------------------------ bringing in files
const splitName = (n) => { const i = n.lastIndexOf('.'); return i > 0 ? [n.slice(0, i), n.slice(i + 1).toLowerCase()] : [n, '']; };

/** Bring a local image into the library (the backend stores it); resolves with its served URL and size. */
export async function importImage(file) {
  const url = URL.createObjectURL(file);
  const [width, height] = await new Promise((res) => {
    const img = new Image();
    img.onload = () => res([img.naturalWidth, img.naturalHeight]);
    img.onerror = () => res([0, 0]);
    img.src = url;
  });
  const [name, ext] = splitName(file.name);
  return { url, width, height, name, ext, size: file.size };
}

/** Forget an image that was brought in but is not going to be kept. */
export const releaseImage = (url) => URL.revokeObjectURL(url);

/** Bring any local file (audio, video, attachment) into the library. */
export async function importFile(file) {
  const [name, ext] = splitName(file.name);
  // the backend reads the text of documents; from a plain one the browser can hand it over
  const text = ['txt', 'htm', 'html'].includes(ext) && file.size < 2e6 ? { text: await file.text() } : {};
  return { url: URL.createObjectURL(file), name, ext, size: file.size, ...text };
}
