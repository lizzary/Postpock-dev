// The data layer's public API. The UI never talks to the backend directly: it goes through the bridge hooks,
// which call these functions. Today they are served by the in-memory mock backend (backend · access · snapshots · indexing · stats · media);
// replacing those modules with an HTTP/SSE client against the Go service keeps this surface unchanged.
import * as backend from '../mock/backend.js';
import * as accessBackend from '../mock/access.js';
import * as snapshotBackend from '../mock/snapshots.js';
import * as indexBackend from '../mock/indexing.js';
import * as statsBackend from '../mock/stats.js';
import * as mediaBackend from '../mock/media.js';
import { stripIllegal, validateTemplate } from '../domain/filename.js';
import { daySeries } from '../domain/stats.js';
export { FILE_KINDS, kindOfExt } from '../domain/fileKinds.js';
export { reminderStep } from '../domain/indexing.js';
export { IDLE_AFTER } from '../domain/stats.js';
export { NOTE_LIMITS, mediaKindOf } from '../domain/media.js';
export { sortAuthors } from '../domain/order.js';

const LATENCY = { read: [80, 200], write: [160, 320], auth: [420, 680], heavy: [1400, 2000] };
const wait = (ms) => new Promise((r) => setTimeout(r, ms));
const jitter = ([a, b]) => a + Math.random() * (b - a);
const copy = (v) => (v == null ? v : structuredClone(v));

async function call(kind, fn) {
  await wait(jitter(LATENCY[kind]));
  return copy(await fn());
}

/** A pushed value (tasks, connections, settings): subscribe + current snapshot, for useSyncExternalStore. */
function live(topic, read) {
  let snapshot = copy(read());
  const subs = new Set();
  backend.onChange((t) => {
    if (t !== topic) return;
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
/** Topics: library · checklists · connections · tasks · settings · access · mcp · snapshots · index · indexing · stats */
export const events = { subscribe: (fn) => backend.onChange(fn) };

// ------------------------------------------------------------------ access: sign-in, server mode, MCP service, first run
/**
 * Live: { locked, firstRun, password: { enabled, changedAt, minLength },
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
  /** authorIds: whose changes the snapshot saves (required). */
  create: (name, authorIds) => call('write', () => snapshotBackend.createSnapshot(name, authorIds)),
  load: (id, opts) => call('heavy', () => snapshotBackend.loadSnapshot(id, opts)),
  remove: (id) => call('write', () => snapshotBackend.hideSnapshot(id)),
  restore: (id) => call('write', () => snapshotBackend.unhideSnapshot(id)),
  exportTo: (input) => call('write', () => snapshotBackend.exportSnapshots(input)),
  inspect: (path) => call('read', () => snapshotBackend.inspectArchive(path)),
  importFrom: (path) => call('write', () => snapshotBackend.importArchive(path)),
};

// ------------------------------------------------------------------ library
export const library = {
  home: () => call('read', backend.getHome),
  platforms: () => call('read', backend.getPlatforms),
  authors: () => call('read', backend.listAuthors),
  /** stats.unindexed: posts that are not in the text index (0 while there is no model to index them) */
  author: (id) => call('read', () => {
    const a = backend.getAuthor(id);
    return a && { ...a, stats: { ...a.stats, unindexed: indexBackend.countUnindexed(id) } };
  }),
  posts: (authorId, query) => call('read', () => backend.listPosts(authorId, query)),
  /** index: how the post stands (see indexing.map), or null while nothing has ever been set up for indexing */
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
};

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
 * domains: { platforms: [id], authors: [id], title, body, image, files, notes } — the places to look, taken together
 * query → { authors, posts: [{ post, author, matched: ['title' | 'body' | 'image' | 'files' | 'notes'], titleRanges, snippet, image,
 *           files: [{ id, name, kind, ranges, snippet }], notes: [{ fileId, name, kind, snippet }], similar }], total }
 *   fuzzy: also the posts close in meaning, after the others and marked `similar`; needs a working text index model
 * byImage → { searched (indexed pictures looked at), images: [{ id, url, name, post: { id, title }, author }] }, the most
 *   alike first; needs a working image index model. platforms and authors, when given, are the only places it looks.
 */
export const search = {
  query: (text, domains, { fuzzy } = {}) => call('read', () => (fuzzy ? indexBackend.fuzzySearch(text, domains) : backend.search(text, domains))),
  byImage: (url, domains) => call('read', () => indexBackend.searchByImage(url, domains)),
};

// ------------------------------------------------------------------ media: the multimedia page and the lightbox
/**
 * find(query) → every picture, video and recording that is asked about (covers are none of them), by id: lists of many thousands stay light, and
 *   what is looked at keeps its order while new posts arrive. The files themselves are read with `items`.
 *   query: { platforms: [id], authors: [id] (where to look, taken together; neither: everywhere) or postId,
 *            kind: 'image' | 'video' | 'audio', noted (only with notes), unindexed (the picture, or the notes on it),
 *            text, fields: { title (of the post, with its author), name (of the file), notes } (where the words are looked for), fuzzy (also what is close in meaning),
 *            like: address of a picture (only what looks like it, the most alike first; needs a working image index model),
 *            sort: 'library' (platforms and authors in the order of the home page, posts in that of each author's page, files
 *                  as in the post) | 'published-desc' | 'published-asc' | 'archived-desc' | 'size-desc' | 'random' (by `seed`) }
 *   → { ids, starts (where in ids another post begins), counts: { image, video, audio } (whatever `kind` is set to),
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
  /** Any files of the library: one as it is, several as an archive. → { url, name, temporary (to be released once it has been fetched) } | null */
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
 *                        'checking' | 'available' | 'downloading' | 'failed' | 'ok', need (version), size, progress, error }],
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
 *   { kind (as asked for, or null), total, bytes: of all that match; items: [{ id, name, ext, kind, size, url (pictures), post: { id, title }, author }],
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
export const connections = {
  ...live('connections', backend.getConnections),
  startLogin: (platformId) => call('write', () => backend.startLogin(platformId)),
  confirmLogin: (platformId) => call('write', () => backend.confirmLogin(platformId)),
  cancelLogin: (platformId) => call('write', () => backend.cancelLogin(platformId)),
  disconnect: (platformId) => call('write', () => backend.disconnect(platformId)),
};

// ------------------------------------------------------------------ tasks
export const tasks = {
  ...live('tasks', backend.getTasks),
  clearHistory: () => call('write', backend.clearTaskHistory),
  cancel: (id) => call('write', () => backend.cancelTask(id)),
};

// ------------------------------------------------------------------ sync
export const sync = {
  scope: () => call('read', backend.getSyncScope),
  checklists: (authorIds) => call('read', () => backend.getChecklists(authorIds)),
  checkStatus: (authorIds) => call('write', () => backend.checkStatus(authorIds)),
  /** type: 'sync' | 'update-check'; items: [{ authorId, remoteId }] */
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
