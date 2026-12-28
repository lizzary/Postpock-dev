// The mock backend: everything the Go service will provide, simulated in memory.
// Methods return plain data (the API layer copies it and adds latency); changes are announced through onChange().
import { kindOfExt } from '../domain/fileKinds.js';
import { seedLibrary, seedPlatforms, additionsTo, buildPost, BUILTIN_PLATFORMS, daysAgo, isoOf } from './seed.js';
import { documentText, entryOf } from './files.js';
import { packZip } from './zip.js';
import { asked, loadConfig, saveConfig, loadDbPrefs, saveDbPrefs, DEFAULT_DB_PATH } from './persist.js';
import { customKeys, AGG_GROUPS, DATA_GROUPS, DATE_FORMAT_LABEL, pickLang } from '../domain/keys.js';
import { archiveName, pathsIn, planTree, selectFiles } from '../domain/exportPlan.js';
import { searchLibrary, norm } from '../domain/search.js';
import { languageOf, plainText } from '../domain/content.js';
import { mediaKindOf, mediaKindOfFile, wordsOf } from '../domain/media.js';
import { sortPosts } from '../domain/order.js';
import { hashString } from '../domain/random.js';
import { changedParts } from '../domain/versions.js';

// ------------------------------------------------------------------ change feed
const listeners = new Set();
export const emit = (topic) => { for (const fn of listeners) fn(topic); };
export const onChange = (fn) => { listeners.add(fn); return () => listeners.delete(fn); };
let libTimer = null;
const emitLibrarySoon = () => { if (!libTimer) libTimer = setTimeout(() => { libTimer = null; emit('library'); }, 700); };

// ------------------------------------------------------------------ libraries (one per database directory)
let config = loadConfig();
const libraries = new Map();
const nowIso = () => isoOf(new Date());

/** config.toml, for the other parts of the mock (access, snapshots). */
export const getConfig = () => config;
export function patchConfig(patch) { config = { ...config, ...patch }; saveConfig(config); }

function emptyLibrary() {
  let p = 5000, f = 50000;
  return { platforms: [], authors: [], posts: [], files: [], checklists: {}, lists: {}, ...seedPlatforms(), nextPostId: () => `p_${++p}`, nextFileId: () => `f_${++f}` };
}
function initialConnections(seededLib) {
  if (!seededLib) return Object.fromEntries(BUILTIN_PLATFORMS.map((p) => [p.id, { status: 'disconnected' }]));
  return {
    fanbox: { status: 'connected', account: 'mio_collects', since: daysAgo(15, 21, 2) },
    fantia: { status: 'expired', account: 'mio_collects', since: daysAgo(64, 20, 31) },
    patreon: { status: 'disconnected' },
    x: { status: 'disconnected' },
  };
}

function indexLibrary(L) {
  L.authorsById = new Map(L.authors.map((a) => [a.id, a]));
  L.postsById = new Map(L.posts.map((p) => [p.id, p]));
  L.filesById = new Map(L.files.map((f) => [f.id, f]));
  L.postsByAuthor = new Map(L.authors.map((a) => [a.id, []]));
  for (const p of L.posts) L.postsByAuthor.get(p.authorId)?.push(p);
  for (const list of L.postsByAuthor.values()) list.sort((a, b) => b.publishedAt.localeCompare(a.publishedAt));
  L.filesByPost = new Map();
  for (const f of L.files) { if (!L.filesByPost.has(f.postId)) L.filesByPost.set(f.postId, []); L.filesByPost.get(f.postId).push(f); }
  L.docs = null;
}

/** The one at the default path is the sample library; with `?empty` in the address that is empty as well, as it is after the installation. */
function openLibrary(path) {
  let L = libraries.get(path);
  if (!L) {
    const seededLib = path === DEFAULT_DB_PATH && !asked('empty'), prefs = loadDbPrefs(path);
    L = { path, seeded: seededLib, ...(seededLib ? seedLibrary(config.language) : emptyLibrary()), prefs, connections: initialConnections(seededLib), edits: newEdits(), trash: new Map(), ignored: asSets(prefs.ignored) };
    indexLibrary(L);
    // the sample library remembers a post you were reading earlier today
    if (seededLib && !L.prefs.lastViewed) L.prefs.lastViewed = { postId: L.postsByAuthor.get('a_kotori')?.[1]?.id, at: daysAgo(0, Math.max(0, new Date().getHours() - 2), 14) };
    libraries.set(path, L);
    for (const [id, c] of Object.entries(L.connections)) if (c.account) c.authors = L.lists[id].ids.length;
    if (seededLib) seedTasks(L);
  }
  return L;
}
const lib = () => openLibrary(config.dbPath);
const savePrefs = (L) => { L.edits.prefs = true; saveDbPrefs(L.path, L.prefs); };
export { lib as currentLibrary, indexLibrary as reindex, authorView, notePostEdit, revise, savePrefs };
function asSets(lists) { return new Map(Object.entries(lists ?? {}).map(([id, list]) => [id, new Set(list)])); }

/**
 * What changed since the library last matched a snapshot: the earlier values of edited posts (with their files) and
 * authors, and whether page settings changed. Added and removed items are found by comparing with the snapshot itself.
 */
function newEdits() { return { posts: new Map(), authors: new Map(), prefs: false }; }
const POST_FIELDS = ['title', 'subtitle', 'publishedAt', 'archivedAt'];
/** What comes from the platform. `revision`: the version it was synced as, `original`: that version, once the post is not the same any more (see domain/versions.js). A post that was added by hand has neither. */
const ORIGINAL_FIELDS = ['title', 'subtitle', 'publishedAt', 'coverFileId', 'blocks'];
const AUTHOR_FIELDS = ['platformId', 'name', 'handle', 'url', 'bio', 'avatar', 'banner', 'cover', 'coverFocus'];
const pick = (o, keys) => Object.fromEntries(keys.map((k) => [k, o[k]]));
function notePostEdit(L, p) {
  if (!L.edits.posts.has(p.id)) L.edits.posts.set(p.id, { ...pick(p, [...POST_FIELDS, 'blocks', 'coverFileId', 'version', 'revision', 'original', 'modifiedAt']), files: L.filesByPost.get(p.id) ?? [] });
}
function noteAuthorEdit(L, a) { if (!L.edits.authors.has(a.id)) L.edits.authors.set(a.id, pick(a, AUTHOR_FIELDS)); }
export { newEdits };

/** New posts, for the parts of the mock that act on them: fn(library, post, 'sync' | 'create'), before they show up. */
const arrivals = new Set();
export const onArrival = (fn) => { arrivals.add(fn); };
const announce = (L, post, how) => { for (const fn of arrivals) fn(L, post, how); };
/** Things that are deleted, for the parts of the mock that keep something about them: fn(library, { posts, files, authors, platforms }), while they are still there → fn(ids), to put it back for those that return */
const departures = new Set();
export const onDeparture = (fn) => { departures.add(fn); };
/** What the text index of a post covers has changed (see mock/indexing.js). */
const revise = (post) => { post.version = (post.version ?? 1) + 1; };

// ------------------------------------------------------------------ views of the data
/** Platforms in the user's order (set by dragging on the home page); ones never placed keep their default order. */
/** Built-in platforms with the user's own name, colour, icon and links on top (their connector stays the same). */
const builtins = (L) => BUILTIN_PLATFORMS.map((p) => ({ ...p, ...L.platformEdits?.[p.id] }));
function platformsOf(L) {
  const all = [...builtins(L), ...L.platforms];
  const order = L.prefs.platformOrder;
  if (!order?.length) return all;
  const at = new Map(order.map((id, i) => [id, i]));
  return all.map((p, i) => [p, at.has(p.id) ? at.get(p.id) : order.length + i]).sort((a, b) => a[1] - b[1]).map(([p]) => p);
}
const platformById = (L, id) => platformsOf(L).find((p) => p.id === id);
const authorUrl = (L, a) => a.url || (platformById(L, a.platformId)?.authorUrl || '').replace('{handle}', a.handle);

function platformView(L, p) {
  const c = p.kind === 'builtin' ? L.connections[p.id] : null;
  return { id: p.id, name: p.name, kind: p.kind, color: p.color, site: p.site, authorUrl: p.authorUrl ?? '', icon: p.icon ?? null, connection: c ? c.status : null };
}
function authorView(L, a) {
  const posts = L.postsByAuthor.get(a.id) ?? [];
  return {
    id: a.id, platformId: a.platformId, name: a.name, handle: a.handle, url: authorUrl(L, a), bio: a.bio,
    avatar: a.avatar, banner: a.banner, cover: a.cover, coverFocus: a.coverFocus ?? null,
    postCount: posts.length, lastPostAt: posts[0]?.publishedAt ?? null, unfollowedAt: a.unfollowedAt ?? null,
  };
}
function postView(L, p) {
  const files = L.filesByPost.get(p.id) ?? [];
  const cover = L.filesById.get(p.coverFileId);
  const count = (r) => files.filter((f) => f.resource === r).length;
  return {
    id: p.id, authorId: p.authorId, platformId: p.platformId, remoteId: p.remoteId,
    title: p.title, subtitle: p.subtitle, summary: p.subtitle || plainText(p.blocks).slice(0, 80), publishedAt: p.publishedAt, archivedAt: p.archivedAt,
    cover: cover ? { id: cover.id, url: cover.url, width: cover.width, height: cover.height } : null, removedAt: removedAt(L, p),
    counts: { images: count('image'), videos: count('video'), audio: count('audio'), files: count('attachment') },
  };
}
/** How many of the files are pictures, video or audio: what the multimedia page shows. */
const countMedia = (files) => files.reduce((n, f) => n + (mediaKindOfFile(f) ? 1 : 0), 0);
/** An author of the library, or somebody who is only on the list of an account (see `takeList`). */
const knownAuthor = (L, id) => L.authorsById.get(id) ?? L.people.get(id);
const authorChip = (L, id) => { const a = knownAuthor(L, id); return a ? { id: a.id, name: a.name, avatar: a.avatar, platformId: a.platformId } : null; };

function resolveBlocks(L, post) {
  return post.blocks.map((b) => {
    if (b.fileId) {
      const f = L.filesById.get(b.fileId);
      return { ...b, file: f ? { id: f.id, name: f.name, ext: f.ext, size: f.size, url: f.url, width: f.width, height: f.height, alt: f.alt, poster: f.poster, cover: f.cover, duration: f.duration } : null };
    }
    if (b.type === 'linkCard' && b.postId) {
      const target = L.postsById.get(b.postId);
      if (!target) return { type: 'linkCard', postId: b.postId, missing: true };
      const { id, title, summary, cover } = postView(L, target);
      return { type: 'linkCard', postId: id, title, description: summary, image: cover?.url ?? null };
    }
    return b;
  });
}

// ------------------------------------------------------------------ library endpoints
export function getHome() {
  const L = lib();
  const posts = L.posts;
  const last = L.prefs.lastViewed && L.postsById.get(L.prefs.lastViewed.postId);
  return {
    platforms: platformsOf(L).map((p) => platformView(L, p)),
    authors: L.authors.map((a) => authorView(L, a)),
    view: getHomeView(),
    lastViewed: last ? { post: postView(L, last), author: authorChip(L, last.authorId), viewedAt: L.prefs.lastViewed.at } : null,
    stats: {
      authors: L.authors.length, posts: posts.length, files: L.files.length,
      bytes: L.files.reduce((s, f) => s + f.size, 0),
      thisWeek: posts.filter((p) => p.archivedAt >= daysAgo(7, 0, 0)).length,
    },
  };
}

export function getPlatforms() { const L = lib(); return platformsOf(L).map((p) => platformView(L, p)); }

export function getAuthor(id) {
  const L = lib();
  const a = L.authorsById.get(id);
  if (!a) return null;
  const files = (L.postsByAuthor.get(id) ?? []).flatMap((p) => L.filesByPost.get(p.id) ?? []);
  const checkedAt = L.checklists[id]?.checkedAt ?? null;
  return {
    ...authorView(L, a),
    platform: platformView(L, platformById(L, a.platformId)),
    stats: { files: files.length, media: countMedia(files), bytes: files.reduce((s, f) => s + f.size, 0), checkedAt, unsynced: checkedAt && countUp(L, [id]).unsynced },
  };
}

export function listAuthors() { const L = lib(); return L.authors.map((a) => authorChip(L, a.id)); }

/** Every platform and author, with what a picker needs to search and label them (MCP key scopes). */
export function getAuthorDirectory() {
  const L = lib();
  return {
    platforms: platformsOf(L).map((p) => platformView(L, p)),
    authors: L.authors.map((a) => ({ ...authorChip(L, a.id), handle: a.handle, postCount: L.postsByAuthor.get(a.id)?.length ?? 0 })),
  };
}

export function listPosts(authorId, { page = 1, pageSize = 12, sort = 'published-desc' } = {}) {
  const L = lib();
  const all = sortPosts(L.postsByAuthor.get(authorId) ?? [], sort);
  const pageCount = Math.max(1, Math.ceil(all.length / pageSize));
  const p = Math.min(Math.max(1, page), pageCount);
  return { items: all.slice((p - 1) * pageSize, p * pageSize).map((x) => postView(L, x)), total: all.length, page: p, pageCount, pageSize };
}

export const getPostIds = (authorId) => (lib().postsByAuthor.get(authorId) ?? []).map((p) => p.id);

export function getPost(id) {
  const L = lib();
  const p = L.postsById.get(id);
  if (!p) return null;
  const siblings = L.postsByAuthor.get(p.authorId) ?? [];
  const k = siblings.indexOf(p);
  const files = L.filesByPost.get(p.id) ?? [];
  return {
    ...postView(L, p),
    lang: p.lang,
    blocks: resolveBlocks(L, p),
    author: authorView(L, L.authorsById.get(p.authorId)),
    platform: platformView(L, platformById(L, p.platformId)),
    size: files.reduce((s, f) => s + f.size, 0),
    newer: k > 0 ? postView(L, siblings[k - 1]) : null,
    older: k >= 0 && k < siblings.length - 1 ? postView(L, siblings[k + 1]) : null,
  };
}

/** → what was viewed before it, { postId, at } or null; undefined when there is no such post. */
export function recordView(postId) {
  const L = lib(), before = L.prefs.lastViewed;
  if (!L.postsById.has(postId)) return undefined;
  L.prefs.lastViewed = { postId, at: nowIso() };
  saveDbPrefs(L.path, L.prefs);   // reading history is not an edit
  return before;
}

export function randomPost(excludeId) {
  const L = lib();
  const pool = L.posts.filter((p) => p.id !== excludeId);
  if (!pool.length) return null;
  const pick = pool[Math.floor(Math.random() * pool.length)];
  return postView(L, pick);
}

/** A handful of posts to shuffle through while a random pick is being drawn. */
export function sampleCovers(n = 8) {
  const L = lib();
  return [...L.posts].sort(() => Math.random() - 0.5).slice(0, n).map((p) => postView(L, p).cover?.url).filter(Boolean);
}

export function createAuthor(input) {
  const L = lib();
  const id = `a_u${hashString(`${input.name}|${Date.now()}`).toString(36)}`;
  const a = {
    id, platformId: input.platformId, name: input.name.trim(), handle: (input.handle || '').trim(), url: (input.url || '').trim() || null,
    bio: (input.bio || '').trim(), avatar: input.avatar || null, banner: input.banner, cover: input.cover || null, coverFocus: input.coverFocus ?? null,
    createdAt: nowIso(),
  };
  L.authors.push(a);
  indexLibrary(L);
  emit('library');
  return authorView(L, a);
}

export function updateAuthor(id, patch) {
  const L = lib();
  const a = L.authorsById.get(id);
  if (!a) return null;
  noteAuthorEdit(L, a);
  if ('name' in patch && patch.name !== a.name) L.postsByAuthor.get(id)?.forEach(revise);
  for (const k of AUTHOR_FIELDS) if (k in patch) a[k] = patch[k];
  indexLibrary(L);
  emit('library');
  return getAuthor(id);
}

export function createPlatform(input) {
  const L = lib();
  const id = `custom_${hashString(`${input.name}|${Date.now()}`).toString(36)}`;
  const p = { id, name: input.name.trim(), kind: 'custom', color: input.color, icon: input.icon ?? null, site: (input.site || '').trim(), authorUrl: (input.authorUrl || '').trim(), i18n: {} };
  L.platforms.push(p);
  emit('library');
  return platformView(L, p);
}

const PLATFORM_FIELDS = ['name', 'color', 'icon', 'site', 'authorUrl'];
/** Name, colour, icon and links of any platform. Custom ones change in place; built-in ones keep the change beside them. */
export function updatePlatform(id, patch) {
  const L = lib();
  const clean = Object.fromEntries(PLATFORM_FIELDS.filter((k) => k in patch).map((k) => [k, typeof patch[k] === 'string' && k !== 'icon' ? patch[k].trim() : patch[k] ?? null]));
  if ('name' in clean && !clean.name) return null;
  const custom = L.platforms.find((p) => p.id === id);
  if (custom) Object.assign(custom, clean);
  else if (BUILTIN_PLATFORMS.some((p) => p.id === id)) L.platformEdits = { ...L.platformEdits, [id]: { ...L.platformEdits?.[id], ...clean } };
  else return null;
  emit('library'); emit('connections');
  return platformView(L, platformById(L, id));
}

/**
 * Give a post its body and cover (shapes: see api.library). Files no block uses any more go, and the numbers exports
 * go by follow the new order. Nothing is changed in place: the earlier blocks and files may be kept by L.edits.
 */
function setContent(L, post, { blocks, cover }) {
  const files = [];
  const use = ({ fileId, upload }, resource) => {
    if (fileId && files.some((f) => f.id === fileId)) return fileId;                  // shown twice, kept once
    const saved = L.filesById.get(fileId);
    const file = saved?.postId === post.id
      ? { ...saved }
      : { ...(saved ?? { ...upload, alt: upload.name }), id: L.nextFileId(), postId: post.id, resource };
    files.push(file);
    return file.id;
  };
  const shown = L.filesById.get(post.coverFileId);
  const own = cover ? use({ upload: cover }, 'cover') : cover === undefined && shown?.resource === 'cover' ? use({ fileId: shown.id }) : null;
  post.blocks = blocks.map(({ upload, ...b }) => (b.fileId || upload ? { ...b, fileId: use({ fileId: b.fileId, upload }, b.type === 'file' ? 'attachment' : b.type) } : b));
  let pictures = 0;
  files.forEach((f, i) => { f.indexInPost = i + 1; if (f.resource === 'image') f.imageIndex = ++pictures; });
  // without a cover of its own a post shows one of its pictures: the one it already had, else the first
  const images = files.filter((f) => f.resource === 'image');
  post.coverFileId = own ?? (images.find((f) => cover === undefined && f.id === shown?.id) ?? images[0])?.id ?? null;
  L.files = L.files.filter((f) => f.postId !== post.id).concat(files);
}

export function createPost(authorId, input) {
  const L = lib();
  const a = L.authorsById.get(authorId);
  if (!a) return null;
  const id = L.nextPostId();
  const post = {
    id, authorId, platformId: a.platformId, remoteId: id.slice(2),
    title: input.title.trim(), subtitle: input.subtitle.trim(), publishedAt: input.publishedAt, archivedAt: nowIso(),
    custom: { agg: {}, data: {} }, lang: languageOf(`${input.title}${plainText(input.blocks)}`),
  };
  setContent(L, post, input);
  L.posts.push(post);
  indexLibrary(L);
  announce(L, post, 'create');
  emit('library');
  return postView(L, post);
}

export function updatePost(id, patch) {
  const L = lib();
  const p = L.postsById.get(id);
  if (!p) return null;
  notePostEdit(L, p);
  if (p.revision) { p.original ??= originalOf(L, p); p.modifiedAt = nowIso(); }
  if (['title', 'subtitle', 'blocks'].some((k) => k in patch && patch[k] !== p[k])) revise(p);
  for (const k of POST_FIELDS) if (k in patch) p[k] = patch[k];
  if ('blocks' in patch || 'cover' in patch) setContent(L, p, { blocks: p.blocks, ...patch });
  indexLibrary(L);
  emit('library');
  return getPost(id);
}

// ------------------------------------------------------------------ page settings (optimistic on the client)
export function setPlatformOrder(ids) {
  const L = lib();
  L.prefs.platformOrder = ids.filter((id) => platformById(L, id));
  savePrefs(L);
  emit('library');
  return { ok: true };
}
/** Home page: author sort ('recent' | 'name' | 'posts' | 'custom') and the custom order, per platform. */
const DEFAULT_HOME_VIEW = { sort: 'recent', authorOrder: {} };
export function getHomeView() { return { ...DEFAULT_HOME_VIEW, ...(lib().prefs.home ?? {}) }; }
export function saveHomeView(view) { const L = lib(); L.prefs.home = { ...getHomeView(), ...view }; savePrefs(L); }

const DEFAULT_VIEW = { sort: 'published-desc', columns: 2 };
export function getAuthorView(authorId) { return { ...DEFAULT_VIEW, ...(lib().prefs.views[authorId] ?? {}) }; }
export function saveAuthorView(authorId, view) { const L = lib(); L.prefs.views[authorId] = { ...getAuthorView(authorId), ...view }; savePrefs(L); }

/**
 * The multimedia page: how many files to a row (null: as many as suit the window), cropped or whole, and whether the
 * titles of the posts are shown. scope: 'all' | 'platform:<id>' | 'author:<id>'; one that was never set goes by 'all'.
 */
const DEFAULT_MULTIMEDIA_VIEW = { columns: null, crop: false, titles: true };
export function getMultimediaView(scope) { const own = lib().prefs.multimedia; return { ...DEFAULT_MULTIMEDIA_VIEW, ...own.all, ...own[scope] }; }
export function saveMultimediaView(scope, view) { const L = lib(); L.prefs.multimedia[scope] = view; savePrefs(L); }

// ------------------------------------------------------------------ search
export function searchDocs(L) {
  if (L.docs) return L.docs;
  L.docs = L.posts.map((post) => {
    const body = plainText(post.blocks);
    const own = L.filesByPost.get(post.id) ?? [];
    const imgs = own.filter((f) => f.resource === 'image' || f.resource === 'cover');
    const imageNames = imgs.map((f) => `${f.name}.${f.ext}`).concat(imgs.map((f) => f.alt).filter(Boolean));
    const files = own.filter((f) => !imgs.includes(f)).map((f) => {
      const name = `${f.name}.${f.ext}`, text = documentText(f, post.lang);
      return { id: f.id, name, kind: kindOfExt(f.ext), text, nName: norm(name), nText: norm(text) };
    });
    const notes = own.flatMap((f) => (f.notes ?? []).map((n) => ({ fileId: f.id, name: `${f.name}.${f.ext}`, kind: mediaKindOf(f.ext), text: wordsOf(n) }))).filter((n) => n.text)
      .map((n) => ({ ...n, nText: norm(n.text) }));
    const title = `${post.title} ${post.subtitle}`;
    return { post, title, body, imageNames, files, notes, nTitle: norm(title), nBody: norm(body), nImages: norm(imageNames.join(' ')) };
  });
  return L.docs;
}
/** Posts that have the words, and authors of that name. ids: of all of them, not only of those that are shown */
export function search(text, domains) {
  const L = lib();
  const res = searchLibrary(searchDocs(L), L.authors, text, domains);
  return {
    total: res.total, ids: res.ids,
    authors: res.authors.map((id) => authorView(L, L.authorsById.get(id))),
    posts: res.posts.map((h) => ({ ...h, ...postOf(L, h.postId) })),
  };
}
/** A post and its author, as search results show them. */
export function postOf(L, id) { const p = L.postsById.get(id); return { post: postView(L, p), author: authorChip(L, p.authorId) }; }

// ------------------------------------------------------------------ connections
// Signing in as the Go service does it. Somebody signs in in a window of their own browser; it has to be closed before a
// hidden browser can take over the session from it, find out whose account it is, and read the list of its authors. Only
// what was read to the end is saved. One attempt at a time for a platform: `run` changes with every one, and what is still
// under way for an earlier one comes to nothing.
const SIGNING_IN = ['awaiting', 'verifying', 'blocked'];
const PATIENCE = 10 * 60_000;                 // for how long a window waits for somebody to sign in
const PAGE = 4;                               // authors on a page of the list
const PUBLIC = ['status', 'account', 'authors', 'since', 'step', 'found', 'again', 'opened', 'error'];
/** What the sample platforms do: a window that does not let itself be closed, a site that wants to see somebody first. */
const STUBBORN = new Set(['patreon']), WARY = new Set(['x']);

export function getConnections() {
  const L = lib();
  return builtins(L).map((p) => ({ platformId: p.id, name: p.name, color: p.color, icon: p.icon ?? null, ...pick(L.connections[p.id], PUBLIC) }));
}
const connectionOf = (platformId) => lib().connections[platformId];
export const getAccount = (platformId) => connectionOf(platformId)?.account ?? null;
/** Leave everything about the attempt behind; what the platform was before it stays. */
const settle = (c, rest) => { Object.assign(c, { run: null, step: null, found: null, again: false }, rest); emit('connections'); };
const giveUp = (c, error) => settle(c, { status: c.before, error });
const later = (c, ms, fn) => { const { run } = c; setTimeout(() => { if (c.run === run) fn(); }, ms); };
/** Another status concerns every page that shows the platform; how far a sign-in is, only who watches it. */
const show = (c, rest) => { const same = (rest.status ?? c.status) === c.status; Object.assign(c, rest); emit(same ? 'sign-in' : 'connections'); };

/** Opens a window to sign in; while one is open, another in its place. */
export function startLogin(platformId) {
  const c = connectionOf(platformId);
  if (c.status === 'verifying' || c.status === 'blocked') return;
  if (c.status !== 'awaiting') c.before = c.status;
  c.run = {};
  show(c, { status: 'awaiting', error: null, opened: (c.opened ?? 0) + 1 });
  later(c, PATIENCE, () => giveUp(c, 'timeout'));
}
export function cancelLogin(platformId) {
  const c = connectionOf(platformId);
  if (SIGNING_IN.includes(c.status)) settle(c, { status: c.before });
}
/** What the window was waiting for is done: somebody has signed in, or has closed it. */
export function confirmLogin(platformId) {
  const c = connectionOf(platformId);
  if (c.status !== 'awaiting' && c.status !== 'blocked') return;
  const asked = c.status === 'blocked', closed = asked ? Date.now() - c.askedAt > 1500 : !STUBBORN.has(platformId);
  c.run = {};
  show(c, { status: 'verifying', step: 'closing', again: false });
  later(c, 900, () => {
    if (closed) { check(c, platformId); return; }
    c.askedAt = Date.now();
    show(c, { status: 'blocked', step: null, again: asked });
    later(c, PATIENCE, () => giveUp(c, 'timeout'));
  });
}
function check(c, platformId) {
  const L = lib();
  show(c, { step: 'account' });
  later(c, 1300, () => {
    if (typeof navigator !== 'undefined' && navigator.onLine === false) { giveUp(c, 'network'); return; }
    if (WARY.has(platformId) && !c.seen) { c.seen = true; giveUp(c, 'challenge'); return; }
    const authors = L.followed[platformId].length;
    const read = (found) => {
      show(c, { step: 'authors', found });
      later(c, 420, () => {
        if (found < authors) { read(Math.min(authors, found + PAGE)); return; }
        takeList(L, platformId);
        settle(c, { status: 'connected', account: c.account || 'mio_collects', since: nowIso() });
        emit('library');
      });
    };
    read(Math.min(authors, PAGE));
  });
}
export function disconnect(platformId) {
  delete lib().lists[platformId];                      // whoever is not in the library was only known by it
  settle(connectionOf(platformId), { status: 'disconnected', account: null, authors: null, since: null, error: null });
  emit('library');
}

/**
 * The list of the authors an account follows and supports was read to its end, and takes the place of the one before. Authors of the
 * library who were on it and are not any more stay, with everything that was saved of them; it is only noted that they are missing.
 * → { authors (how many are on it), added (that were not on the one before), unfollowed (of the library, and missing for the first time) }
 */
function takeList(L, platformId) {
  const before = L.lists[platformId], ids = L.followed[platformId], on = new Set(ids), readAt = nowIso();
  let unfollowed = 0;
  for (const a of L.authors) {
    if (a.platformId !== platformId || !L.people.has(a.id)) continue;           // added by hand, they never were on a list
    if (on.has(a.id)) a.unfollowedAt = null;
    else if (!a.unfollowedAt) { a.unfollowedAt = readAt; unfollowed++; }
  }
  L.lists[platformId] = { readAt, ids: [...ids], added: before ? ids.filter((id) => !before.ids.includes(id)) : [] };
  L.connections[platformId].authors = ids.length;
  return { authors: ids.length, added: L.lists[platformId].added.length, unfollowed };
}
/** Reads the list again, with the session there is: nobody has to sign in for it. One reading at a time for a platform. */
export function refreshAuthors(platformId) {
  const L = lib(), under = tasks.find((t) => t.type === 'author-list' && t.platformId === platformId && t.lib === L && ['queued', 'running'].includes(t.state));
  return { taskId: (under ?? newTask(L, { type: 'author-list', platformId, label: platformById(L, platformId).name, unit: 'authors' })).id };
}

// ------------------------------------------------------------------ tasks
const tasks = [];
let taskSeq = 100;
let ticker = null;

export function newTask(L, t) {
  const task = { id: `t_${++taskSeq}`, lib: L, state: 'queued', stage: 'queued', processed: 0, total: 0, createdAt: nowIso(), ...t };
  tasks.push(task);
  emit('tasks');
  if (!ticker) ticker = setInterval(tick, 120);
  return task;
}
const threads = () => config.syncThreads;
export function finish(t, state, extra = {}) {
  Object.assign(t, { state, stage: state, finishedAt: nowIso() }, extra);
  RUNNERS[t.type]?.ended?.(t);
  emit('tasks'); emit('checklists'); emit('library');
}

/**
 * Other parts of the mock add task types: { lane, firstStage, step(task), ended?(task) } — step is called whenever
 * task.nextAt passes, ended once the task is over, however it ended.
 */
const RUNNERS = {};
export function registerTaskType(type, runner) { RUNNERS[type] = runner; }

// One task at a time in each lane, so that quick work never waits behind a long sync: library work (sync, checks), lists of
// authors and exports, which somebody is waiting for, snapshots, indexing, downloads.
const LANES = ['library', 'authors', 'export', 'snapshot', 'index', 'download'];
function tick() {
  for (const lane of LANES) {
    const inLane = (x) => (RUNNERS[x.type]?.lane ?? 'library') === lane;
    let t = tasks.find((x) => x.state === 'running' && inLane(x));
    if (!t) {
      t = tasks.find((x) => x.state === 'queued' && inLane(x));
      if (!t) continue;
      const first = t.firstStage ?? RUNNERS[t.type]?.firstStage ?? 'connecting';
      Object.assign(t, { state: 'running', stage: first, startedAt: nowIso(), nextAt: Date.now() + (RUNNERS[t.type] ? 500 : 1100) });
      emit('tasks');
      continue;
    }
    if (Date.now() >= t.nextAt) advance(t);
  }
  if (!tasks.some((x) => x.state === 'running' || x.state === 'queued')) { clearInterval(ticker); ticker = null; }
}

/** Why a platform can't be asked for anything right now. */
const noWayTo = (L, platformId) => ({ code: L.connections[platformId]?.status === 'expired' ? 'expired' : 'notConnected', platformId });

function advance(t) {
  if (RUNNERS[t.type]) { RUNNERS[t.type].step(t); return; }
  const L = t.lib;
  if (t.stage === 'connecting') {
    const bad = [...new Set(t.authorIds.map((id) => knownAuthor(L, id)?.platformId))].find((pid) => L.connections[pid]?.status !== 'connected');
    if (bad) return finish(t, 'failed', { error: noWayTo(L, bad) });
    t.stage = t.type === 'status-check' ? 'listing' : 'downloading';
    t.nextAt = Date.now() + 300; emit('tasks'); return;
  }

  if (t.type === 'status-check') {
    if (t.stage === 'comparing') {
      const removed = t.authorIds.reduce((n, id) => n + refreshChecklist(L, id), 0), { synced, unsynced, expired, only } = countUp(L, t.authorIds);
      return finish(t, 'done', { result: { synced, unsynced, expired, only, removed } });
    }
    t.processed = Math.min(t.total, t.processed + 1);
    if (t.processed >= t.total) t.stage = 'comparing';
    t.nextAt = Date.now() + 650; emit('tasks'); return;
  }

  if (t.type === 'sync') {
    t.count ??= { saved: 0, failed: 0, kept: 0 };
    const r = t.count, it = t.items[t.processed];
    if (it) {                                                                   // the last ones can have been deleted meanwhile
      const meta = remoteOf(L, it), post = meta && L.postsById.get(meta.postId);
      if (!meta || meta.gone) { r.failed++; if (meta) meta.goneAt ??= nowIso(); }
      else if (post && !it.overwrite && modificationOf(L, post)) r.kept++;     // somebody has changed it while it was waiting here
      else { savePost(L, it.authorId, meta); r.saved++; }
      t.processed++;
      emitLibrarySoon(); emit('checklists');
    }
    if (t.processed >= t.total) return finish(t, r.saved ? 'done' : 'failed', { result: r, ...(r.saved ? {} : { error: { code: 'nothingSaved' } }) });
    t.nextAt = Date.now() + 1500 / threads(); emit('tasks'); return;
  }

  if (t.type === 'update-check') {
    if (t.stage === 'hashing') {
      const r = { updated: 0, unchanged: 0, only: 0, missing: 0 };
      for (const it of t.items) {
        const meta = remoteOf(L, it);
        if (!L.postsById.has(meta?.postId)) { r.missing++; continue; }
        if (meta.gone) { meta.goneAt ??= nowIso(); r.only++; continue; }
        // some authors have changed something on the platform in the meantime
        if (standing(L, meta) === 'synced' && hashString(`${it.remoteId}|${t.id}`) % 100 < 9) meta.revision++;
        meta.seen = meta.revision;
        r[standing(L, meta) === 'updated' ? 'updated' : 'unchanged']++;
      }
      return finish(t, 'done', { result: r });
    }
    t.processed = Math.min(t.total, t.processed + 1);
    if (t.processed >= t.total) t.stage = 'hashing';
    t.nextAt = Date.now() + 900 / threads(); emit('tasks');
  }
}

// ------------------------------------------------------------------ versions of a post (see domain/versions.js)
const remoteOf = (L, { authorId, remoteId }) => L.remote[authorId]?.find((m) => m.remoteId === remoteId);
/** How a post of the platform stands. For one that is here the version it was synced as counts, not what it looks like now; the Go service compares the hashes of the two originals. */
function standing(L, meta) {
  const post = L.postsById.get(meta.postId);
  if (!post) return meta.goneAt ? 'expired' : 'unsynced';
  return meta.goneAt ? 'only' : meta.seen === post.revision ? 'synced' : 'updated';
}
/** Somebody does not want this one. That says nothing any more once it is here. */
const isIgnored = (L, authorId, meta) => !!L.ignored.get(authorId)?.has(meta.remoteId) && !L.postsById.has(meta.postId);
/** How many posts of these authors stand how, by the last status check. Those that are ignored count as that and as nothing else. */
function countUp(L, authorIds) {
  const c = { synced: 0, unsynced: 0, updated: 0, only: 0, expired: 0, ignored: 0 };
  for (const id of authorIds) for (const m of L.checklists[id]?.items ?? []) c[isIgnored(L, id, m) ? 'ignored' : standing(L, m)]++;
  return c;
}
/** When it was noticed that a synced post is gone from the platform, or null while it is there. Nothing happens to the post for that. */
const removedAt = (L, post) => remoteOf(L, post)?.goneAt ?? null;
/** How many posts of these authors are nowhere else any more. */
export const countOnly = (authorIds) => { const L = lib(); return authorIds.flatMap((id) => L.postsByAuthor.get(id) ?? []).filter((p) => removedAt(L, p)).length; };
const originalOf = (L, post) => ({ ...pick(post, ORIGINAL_FIELDS), files: L.filesByPost.get(post.id) ?? [] });
/** What somebody has changed in a post since it was synced, or null. */
function modificationOf(L, post) {
  const parts = post.original ? changedParts(post, post.original) : [];
  return parts.length ? { at: post.modifiedAt, parts, title: post.title, cover: L.filesById.get(post.coverFileId)?.url ?? null } : null;
}

/** Save a post as the platform has it now: as a new one, or over the one that is here, whatever was changed in that. The first one brings its author into the library. */
function savePost(L, authorId, meta) {
  let post = L.postsById.get(meta.postId);
  if (post) replacePost(L, post, meta);
  else {
    if (!L.authorsById.has(authorId)) L.authors.push({ ...L.people.get(authorId), createdAt: nowIso() });
    meta.postId = L.nextPostId();
    const built = buildPost(L.specs[authorId], knownAuthor(L, authorId), meta, meta.postId, L.nextFileId);
    post = built.post;
    post.archivedAt = nowIso();
    L.posts.push(post); L.files.push(...built.files);
  }
  meta.seen = meta.revision;
  indexLibrary(L);
  announce(L, post, 'sync');
}
function replacePost(L, post, meta) {
  notePostEdit(L, post);
  const { files, ...original } = post.original ?? originalOf(L, post), now = new Map((L.filesByPost.get(post.id) ?? []).map((f) => [f.id, f]));
  Object.assign(post, original, { blocks: [...original.blocks, ...additionsTo(post.lang, post.revision, meta.revision)], revision: meta.revision, original: null, modifiedAt: null });
  // notes are no part of the original: they stay with their file as long as the post has it
  L.files = L.files.filter((f) => f.postId !== post.id).concat(files.map((f) => (now.has(f.id) ? { ...f, notes: now.get(f.id).notes } : f)));
  revise(post);
}
/**
 * What there is of an author on the platform now. A post that is gone from there stays on the list if it was on it before, and always if it is
 * here: it is not touched. → how many posts that are here turned out to be gone
 */
function refreshChecklist(L, authorId) {
  const before = new Set(L.checklists[authorId]?.items), now = nowIso();
  let removed = 0;
  const items = (L.remote[authorId] ?? []).filter((m) => {
    const here = L.postsById.has(m.postId), known = here || before.has(m);
    if (m.gone && here && !m.goneAt) removed++;
    m.goneAt = m.gone && known ? m.goneAt ?? now : null;
    return !m.gone || known;
  });
  L.checklists[authorId] = { checkedAt: now, items };
  return removed;
}

function taskView(t) {
  const L = t.lib;
  return {
    id: t.id, type: t.type, state: t.state, stage: t.stage, processed: t.processed, total: t.total,
    createdAt: t.createdAt, startedAt: t.startedAt ?? null, finishedAt: t.finishedAt ?? null,
    label: t.label ?? null, unit: t.unit ?? null, platformId: t.platformId ?? null,
    authors: (t.authorIds ?? []).map((id) => authorChip(L, id)).filter(Boolean),
    result: t.result ?? null, error: t.error ?? null, archive: t.archive?.name ?? null,
  };
}
export const getTasks = () => tasks.map(taskView);
export function clearTaskHistory() {
  for (let i = tasks.length - 1; i >= 0; i--) {
    if (!['done', 'failed', 'canceled'].includes(tasks[i].state)) continue;
    const [t] = tasks.splice(i, 1);
    if (t.archive) URL.revokeObjectURL(t.archive.url);
  }
  emit('tasks');
}
export function cancelTask(id) {
  const t = tasks.find((x) => x.id === id);
  if (t && (t.state === 'queued' || t.state === 'running')) finish(t, 'canceled');
}

function seedTasks(L) {
  const fanbox = L.authors.filter((a) => a.platformId === 'fanbox').map((a) => a.id);
  const fantia = L.authors.filter((a) => a.platformId === 'fantia').map((a) => a.id);
  const past = (type, authorIds, d, h, extra) => tasks.push({
    id: `t_${++taskSeq}`, lib: L, type, authorIds, createdAt: daysAgo(d, h, 2), startedAt: daysAgo(d, h, 3), finishedAt: daysAgo(d, h, 9),
    processed: extra.total, ...extra,
  });
  past('export', ['a_kotori', 'a_hiyori'], 3, 20, { state: 'done', stage: 'done', total: 230, result: { files: 230, bytes: 1_284_000_000 } });
  past('status-check', fanbox, 2, 21, { state: 'done', stage: 'done', total: fanbox.length, result: { synced: 314, unsynced: 36, expired: 7 } });
  past('sync', ['a_akari'], 1, 22, { state: 'done', stage: 'done', total: 12, result: { saved: 12, failed: 0 } });
  past('status-check', fantia, 1, 23, { state: 'failed', stage: 'failed', total: fantia.length, processed: 0, error: { code: 'expired', platformId: 'fantia' } });
  // in flight: Noa's new posts are downloading; Kotori's update check waits behind it
  const those = (authorId, status) => (L.checklists[authorId]?.items ?? []).filter((m) => standing(L, m) === status && !isIgnored(L, authorId, m)).map(({ remoteId }) => ({ authorId, remoteId }));
  const noa = those('a_noa', 'unsynced'), kotori = those('a_kotori', 'synced');
  const run = newTask(L, { type: 'sync', authorIds: ['a_noa'], items: noa, total: noa.length });
  Object.assign(run, { state: 'running', stage: 'downloading', startedAt: nowIso(), nextAt: Date.now() + 900 });
  for (let k = 0; k < 4 && k < noa.length; k++) { advance(run); run.nextAt = Date.now() + 900; }
  newTask(L, { type: 'update-check', authorIds: ['a_kotori'], items: kotori, total: kotori.length });
}

// ------------------------------------------------------------------ sync
/** What there is to know about somebody who can be synced. */
function syncedAuthor(L, a) {
  const { id, handle, platformId } = a, inLibrary = L.authorsById.has(id), checkedAt = L.checklists[id]?.checkedAt ?? null;
  return { ...authorChip(L, id), handle, url: authorUrl(L, a), inLibrary, unfollowedAt: a.unfollowedAt ?? null, isNew: !inLibrary && !checkedAt && !!L.lists[platformId]?.added.includes(id), checkedAt };
}
export function getSyncScope() {
  const L = lib();
  // the library as it is, then whoever else is on the lists, those that came last first
  const others = Object.values(L.lists).flatMap(({ ids, added }) => [...added, ...ids.filter((id) => !added.includes(id))]).filter((id) => !L.authorsById.has(id)).map((id) => L.people.get(id));
  return {
    platforms: platformsOf(L).map((p) => ({ ...platformView(L, p), syncable: p.kind === 'builtin', list: L.lists[p.id] ? { readAt: L.lists[p.id].readAt, authors: L.lists[p.id].ids.length } : null })),
    authors: [...L.authors, ...others].map((a) => ({ ...syncedAuthor(L, a), postCount: L.postsByAuthor.get(a.id)?.length ?? 0, counts: L.checklists[a.id] ? countUp(L, [a.id]) : null })),
  };
}
registerTaskType('author-list', {
  lane: 'authors', firstStage: 'connecting',
  step(t) {
    const L = t.lib, all = L.followed[t.platformId].length;
    if (L.connections[t.platformId].status !== 'connected') { finish(t, 'failed', { error: noWayTo(L, t.platformId) }); return; }
    if (typeof navigator !== 'undefined' && navigator.onLine === false) { finish(t, 'failed', { error: { code: 'offline' } }); return; }
    if (t.processed >= all) { finish(t, 'done', { result: takeList(L, t.platformId) }); emit('connections'); return; }
    // how long the list is shows only at its end
    if (t.stage === 'connecting') t.stage = 'reading-authors'; else t.processed = Math.min(all, t.processed + PAGE);
    t.nextAt = Date.now() + 260;
    emit('tasks');
  },
});
export function getChecklists(authorIds) {
  const L = lib(), lang = config.language;
  return authorIds.map((id) => knownAuthor(L, id)).filter(Boolean).map((a) => {
    const { id, handle, platformId } = a, { postUrl, i18n = {} } = platformById(L, platformId), planKey = Object.keys(i18n).find((k) => !k.includes('='));
    return {
      author: syncedAuthor(L, a),
      checkedAt: L.checklists[id]?.checkedAt ?? null,
      items: (L.checklists[id]?.items ?? []).map((m) => {
        const post = L.postsById.get(m.postId);
        return {
          key: `${id}:${m.remoteId}`, authorId: id, remoteId: m.remoteId, title: m.title, publishedAt: m.publishedAt, url: m.goneAt || !postUrl ? null : postUrl.replace('{handle}', handle).replace('{id}', m.remoteId),
          status: standing(L, m), ignored: isIgnored(L, id, m), modified: post ? modificationOf(L, post) : null,
          plan: m.plan ? pickLang(i18n[`${planKey}=${m.plan}`], lang, m.plan) : null, postId: post?.id ?? null,
        };
      }),
    };
  });
}
export function checkStatus(authorIds) {
  const L = lib();
  const t = newTask(L, { type: 'status-check', authorIds, total: authorIds.length });
  return { taskId: t.id };
}
/** on: these are left alone from now on, whatever is checked and synced; otherwise that is over. What is here already can't be ignored. → how many it made a difference for */
export function ignorePosts(items, on) {
  const L = lib(), changed = items.filter((it) => { const meta = remoteOf(L, it); return meta && !L.postsById.has(meta.postId) && isIgnored(L, it.authorId, meta) !== on; });
  if (!changed.length) return { changed: 0 };
  for (const { authorId, remoteId } of changed) {
    if (!L.ignored.has(authorId)) L.ignored.set(authorId, new Set());
    if (on) L.ignored.get(authorId).add(remoteId); else L.ignored.get(authorId).delete(remoteId);
  }
  keepIgnored(L);
  if (on) dropFromTasks(L, { posts: changed, authors: [] });
  emit('checklists');
  return { changed: changed.length };
}
/** They are the user's own decision and outlive every checklist, so they are kept with the page settings. */
function keepIgnored(L) { L.prefs.ignored = getIgnored(L); savePrefs(L); }
export const getIgnored = (L) => Object.fromEntries([...L.ignored].filter(([, own]) => own.size).map(([id, own]) => [id, [...own]]));
export function setIgnored(L, lists) { L.ignored = asSets(lists); keepIgnored(L); }

/**
 * type: 'sync' takes what is not here, unless it is ignored, or not as the platform has it: modified posts only where `overwrite` says
 * that this may be lost. 'update-check' takes what is here and on the platform.
 */
export function submitSync(type, items) {
  const L = lib();
  const wanted = ({ overwrite, ...it }) => {
    const meta = remoteOf(L, it), status = meta && standing(L, meta), here = status === 'synced' || status === 'updated';
    if (type === 'update-check') return here;
    return here && modificationOf(L, L.postsById.get(meta.postId)) ? !!overwrite : status === 'updated' || (status === 'unsynced' && !isIgnored(L, it.authorId, meta));
  };
  const keep = items.filter(wanted);
  if (!keep.length) return { taskId: null, accepted: 0, skipped: items.length };
  const t = newTask(L, { type, authorIds: [...new Set(keep.map((i) => i.authorId))], items: keep, total: keep.length });
  return { taskId: t.id, accepted: keep.length, skipped: items.length - keep.length };
}

// ------------------------------------------------------------------ deleting
/** For how long posts that were deleted can be brought back. */
const RETURNABLE = 10 * 60_000;
let trashSeq = 0;

/** Take things out of the library, and everything the other parts of the mock know about them. → { posts, files, back } */
function takeOut(L, { posts, authors = [], platforms = [] }) {
  const files = posts.flatMap((p) => L.filesByPost.get(p.id) ?? []), gone = { posts, files, authors, platforms };
  const back = [...departures].map((fn) => fn(L, gone)).filter(Boolean);
  for (const [k, list] of Object.entries(gone)) { const out = new Set(list); L[k] = L[k].filter((x) => !out.has(x)); }
  indexLibrary(L);
  dropFromTasks(L, gone);
  // the statistics follow other changes after a while, but what is gone should not be offered there any more
  emit('library'); emit('checklists'); emit('stats');
  return { posts, files, back };
}
/** What has just been deleted, or ignored, is not checked or synced any more. A task that has nothing else to do is off. */
function dropFromTasks(L, { posts, authors }) {
  const keyOf = (x) => `${x.authorId}:${x.remoteId}`, out = new Set([...authors.map((a) => a.id), ...posts.map(keyOf)]);
  for (const t of tasks) {
    if (t.lib !== L || !['queued', 'running'].includes(t.state) || !['status-check', 'sync', 'update-check'].includes(t.type)) continue;
    const before = t.total;
    t.authorIds = t.authorIds.filter((id) => !out.has(id));
    if (t.items) t.items = t.items.filter((it, i) => i < t.processed || !(out.has(it.authorId) || out.has(keyOf(it))));
    t.total = (t.items ?? t.authorIds).length;
    if (!t.total) finish(t, 'canceled'); else if (t.total !== before) emit('tasks');
  }
}

export function deletePosts(ids) {
  const L = lib(), posts = ids.map((id) => L.postsById.get(id)).filter(Boolean);
  if (!posts.length) return { deleted: 0, only: 0, undo: null };
  const undo = `d_${++trashSeq}`, only = posts.filter((p) => removedAt(L, p)).length;
  L.trash.set(undo, takeOut(L, { posts }));
  setTimeout(() => L.trash.delete(undo), RETURNABLE);
  return { deleted: posts.length, only, undo };
}
export function restorePosts(undo) {
  const L = lib(), kept = L.trash.get(undo);
  // without its author a post has no place any more, and one that has been synced again is there already
  const posts = (kept?.posts ?? []).filter((p) => L.authorsById.has(p.authorId) && !L.postsById.has(p.id) && [undefined, p.id].includes(remoteOf(L, p)?.postId));
  L.trash.delete(undo);
  if (!posts.length) return { ok: false };
  const ids = new Set(posts.map((p) => p.id)), files = kept.files.filter((f) => ids.has(f.postId));
  L.posts.push(...posts); L.files.push(...files);
  for (const f of files) ids.add(f.id);
  for (const fn of kept.back) fn(ids);
  indexLibrary(L);
  emit('library'); emit('checklists'); emit('stats');
  return { ok: true };
}

/** Page settings and checklists of authors and platforms that are gone. Who is still followed can be synced again, as somebody new. */
function dropPrefs(L, authors, platformId) {
  const { views, multimedia, exports: setups, platformOrder } = L.prefs;
  for (const { id } of authors) { delete views[id]; delete multimedia[`author:${id}`]; delete setups[`author:${id}`]; delete L.checklists[id]; L.ignored.delete(id); }
  L.prefs.ignored = getIgnored(L);
  if (platformId) { delete multimedia[`platform:${platformId}`]; L.prefs.platformOrder = platformOrder?.filter((id) => id !== platformId); }
  const gone = new Set(authors.map((a) => a.id));
  for (const setup of Object.values(setups)) setup.authorIds = setup.authorIds.filter((id) => !gone.has(id));
  saveDbPrefs(L.path, L.prefs);        // they go with the authors, which is no edit of its own
}
export const authorsOn = (platformId) => lib().authors.filter((a) => a.platformId === platformId).map((a) => a.id);

export function deleteAuthor(id) {
  const L = lib(), author = L.authorsById.get(id);
  if (!author) return { ok: false };
  dropPrefs(L, [author]);
  takeOut(L, { posts: L.postsByAuthor.get(id) ?? [], authors: [author] });
  return { ok: true };
}
/** A built-in platform stays one that can be used: it is signed out, and looks as it did at first. */
export function deletePlatform(id) {
  const L = lib(), custom = L.platforms.filter((p) => p.id === id), builtin = BUILTIN_PLATFORMS.some((p) => p.id === id);
  if (!custom.length && !builtin) return { ok: false };
  const authors = L.authors.filter((a) => a.platformId === id);
  dropPrefs(L, authors, id);
  if (builtin) { delete L.platformEdits?.[id]; disconnect(id); }
  takeOut(L, { posts: authors.flatMap((a) => L.postsByAuthor.get(a.id) ?? []), authors, platforms: custom });
  return { ok: true };
}

// ------------------------------------------------------------------ export
function exportEntries(L) {
  const out = [];
  for (const f of L.files) {
    const post = L.postsById.get(f.postId);
    if (!post) continue;
    out.push({ file: f, post, author: L.authorsById.get(post.authorId) });
  }
  return out;
}
const scopeAuthors = (L, ids) => (ids?.length ? ids : L.authors.map((a) => a.id));

export function getExportOptions({ authorIds, scope }) {
  const L = lib();
  const lang = config.language;
  const chosen = new Set(authorIds ?? []);
  const typeScope = scope === 'home' ? L.authors.map((a) => a.id) : [...chosen];
  const counts = new Map();
  for (const id of typeScope) for (const p of L.postsByAuthor.get(id) ?? []) for (const f of L.filesByPost.get(p.id) ?? []) counts.set(f.ext, (counts.get(f.ext) ?? 0) + 1);
  const platforms = new Set([...chosen].map((id) => L.authorsById.get(id)?.platformId).filter(Boolean));
  const single = platforms.size === 1 ? platformById(L, [...platforms][0]) : null;
  const custom = single ? customKeys(L.posts.filter((p) => p.platformId === single.id), single.i18n) : { agg: [], data: [] };
  const label = (k) => ({ ...k, label: pickLang(k.label, lang, k.id), ...(k.formats ? { formats: k.formats.map((f) => ({ id: f, label: pickLang(DATE_FORMAT_LABEL[f], lang) })) } : {}) });
  const groups = (G) => G.map((g) => ({ id: g.id, label: pickLang(g.label, lang), keys: g.keys.map(label) }));
  const customLabel = (k) => ({ id: k.id, label: pickLang(k.label, lang, k.id), values: k.values.map((v) => pickLang(v.label, lang, v.id)) });
  const calendar = {};
  for (const id of scopeAuthors(L, [...chosen])) for (const p of L.postsByAuthor.get(id) ?? []) { const d = p.publishedAt.slice(0, 10); calendar[d] = (calendar[d] ?? 0) + 1; }
  return {
    authors: L.authors.map((a) => ({ ...authorChip(L, a.id), postCount: L.postsByAuthor.get(a.id)?.length ?? 0 })),
    fileTypes: [...counts].sort((a, b) => b[1] - a[1]).map(([ext, count]) => ({ ext, count, kind: kindOfExt(ext) })),
    keys: {
      agg: groups(AGG_GROUPS), data: groups(DATA_GROUPS),
      custom: { platform: single ? single.name : null, enabled: platforms.size <= 1, agg: custom.agg.map(customLabel), data: custom.data.map(customLabel) },
    },
    calendar,
  };
}
export function getDayPosts({ authorIds, day }) {
  const L = lib();
  return scopeAuthors(L, authorIds).flatMap((id) => (L.postsByAuthor.get(id) ?? []).filter((p) => p.publishedAt.startsWith(day)))
    .sort((a, b) => a.publishedAt.localeCompare(b.publishedAt))
    .map((p) => ({ ...postView(L, p), author: authorChip(L, p.authorId) }));
}
function planFor(L, cfg, maxPerDir) {
  const authors = cfg.authorIds.map((id) => L.authorsById.get(id)).filter(Boolean), now = new Date();
  const plats = new Set(authors.map((a) => a.platformId));
  const i18n = plats.size === 1 ? platformById(L, [...plats][0])?.i18n : {};
  return planTree(selectFiles(exportEntries(L), cfg), { template: cfg.template, lang: config.language, now, maxPerDir, rootName: archiveName(authors, now), i18n });
}
export function previewExport(cfg, { maxPerDir = 5 } = {}) {
  return planFor(lib(), cfg, maxPerDir);
}
export function startExport(cfg) {
  const L = lib(), { root, files, bytes } = planFor(L, cfg, Infinity);
  const t = newTask(L, { type: 'export', authorIds: cfg.authorIds, total: files, bytes, name: root.name, entries: pathsIn(root).map(({ id, path }) => entryOf(L, L.filesById.get(id), path)) });
  return { taskId: t.id, files };
}
registerTaskType('export', {
  lane: 'export', firstStage: 'preparing',
  step(t) {
    // from here on it goes at the pace of the files, not of the clock
    Object.assign(t, { stage: 'archiving', nextAt: Infinity });
    emit('tasks');
    pack(t).catch(() => { if (t.state === 'running') finish(t, 'failed'); });
  },
});
async function pack(t) {
  let told = 0;
  const archive = await packZip(t.entries, (n) => {
    t.processed = n;
    if (Date.now() - told > 120) { told = Date.now(); emit('tasks'); }
    return t.state === 'running';                           // not canceled in the meantime
  });
  if (!archive) return;
  t.archive = { url: URL.createObjectURL(archive), name: t.name };
  finish(t, 'done', { result: { files: t.total, bytes: t.bytes } });
}
/** Waits for an export to be over. → { url, name }, or null when there is no archive: it was canceled, or cleared from the history */
export const getArchive = (taskId) => new Promise((resolve, reject) => {
  const look = (topic) => {
    const t = tasks.find((x) => x.id === taskId);
    if (topic !== 'tasks' || t?.state === 'queued' || t?.state === 'running') return;
    stop();
    if (t?.state === 'failed') reject(new Error('The export failed')); else resolve(t?.archive ?? null);
  };
  const stop = onChange(look);
  look('tasks');
});
export function getLastExportConfig(scope) { return lib().prefs.exports[scope] ?? null; }
export function saveLastExportConfig(scope, cfg) { const L = lib(); L.prefs.exports[scope] = cfg; savePrefs(L); }

// ------------------------------------------------------------------ file system (folder browsing for pickers)
// The Go service lists real directories; the mock keeps a small believable tree in memory.
const FS = {
  'C:\\': ['Program Files', 'Users'],
  'C:\\Program Files': ['PostPock'],
  'C:\\Program Files\\PostPock': ['data'],
  'C:\\Program Files\\PostPock\\data': [],
  'C:\\Users': ['Mio'],
  'C:\\Users\\Mio': ['Desktop', 'Documents', 'Downloads', 'Pictures'],
  'C:\\Users\\Mio\\Desktop': [], 'C:\\Users\\Mio\\Documents': ['PostPock'], 'C:\\Users\\Mio\\Documents\\PostPock': [],
  'C:\\Users\\Mio\\Downloads': [], 'C:\\Users\\Mio\\Pictures': ['Screenshots', 'Wallpapers'],
  'C:\\Users\\Mio\\Pictures\\Screenshots': [], 'C:\\Users\\Mio\\Pictures\\Wallpapers': [],
  'D:\\': ['Exports', 'Games', 'PostPock'],
  'D:\\Exports': ['PostPock', 'Old'], 'D:\\Exports\\PostPock': [], 'D:\\Exports\\Old': [], 'D:\\Games': [],
  'D:\\PostPock': ['data', 'backup'], 'D:\\PostPock\\data': [], 'D:\\PostPock\\backup': [],
  'E:\\': ['Archive', 'Illustrations'],
  'E:\\Archive': ['PostPock', '2025'], 'E:\\Archive\\PostPock': [], 'E:\\Archive\\2025': [],
  'E:\\Illustrations': ['References'], 'E:\\Illustrations\\References': [],
};
/** Files the pickers can choose (snapshot archives); folder → [{ name, size, modifiedAt, ...payload }]. */
const FILES = {};
const parentOf = (path) => { const i = path.replace(/\\$/, '').lastIndexOf('\\'); return i < 0 ? null : i === 2 ? path.slice(0, 3) : path.slice(0, i); };
const joinPath = (dir, name) => (dir.endsWith('\\') ? dir + name : `${dir}\\${name}`);

/** Place a file in the mock disk; a taken name gets " (2)", " (3)"… like Explorer does. Returns its full path. */
export function fsAddFile(dir, file) {
  const list = FILES[dir] ?? (FILES[dir] = []);
  const dot = file.name.lastIndexOf('.');
  let name = file.name;
  for (let n = 2; list.some((f) => f.name === name); n++) name = `${file.name.slice(0, dot)} (${n})${file.name.slice(dot)}`;
  list.push({ ...file, name });
  return joinPath(dir, name);
}
export function fsFile(path) {
  const dir = parentOf(path);
  const name = path.slice(path.lastIndexOf('\\') + 1);
  return FILES[dir]?.find((f) => f.name === name) ?? null;
}

/** Drives and the current user's common folders. */
export function fsRoots() {
  return {
    drives: Object.keys(FS).filter((p) => p.length === 3).map((p) => ({ name: p.slice(0, 2), path: p })),
    places: [
      { id: 'desktop', path: 'C:\\Users\\Mio\\Desktop' }, { id: 'documents', path: 'C:\\Users\\Mio\\Documents' },
      { id: 'downloads', path: 'C:\\Users\\Mio\\Downloads' }, { id: 'pictures', path: 'C:\\Users\\Mio\\Pictures' },
    ],
  };
}
/**
 * Sub-folders of a folder; `library` marks folders that already hold a PostPock database.
 * With `accept` (extensions), the files of those types are listed too.
 */
export function fsList(path, { accept } = {}) {
  let dir = String(path ?? '').trim().replace(/\//g, '\\');
  if (/^[a-z]:\\?$/i.test(dir)) dir = `${dir.slice(0, 2).toUpperCase()}\\`;
  else dir = dir.replace(/\\+$/, '');
  if (dir) dir = dir[0].toUpperCase() + dir.slice(1);
  const children = FS[dir];
  if (!children) return { ok: false, path: dir };
  const ext = (n) => n.slice(n.lastIndexOf('.') + 1).toLowerCase();
  return {
    ok: true, path: dir, parent: parentOf(dir),
    entries: [...children].sort((a, b) => a.localeCompare(b)).map((name) => {
      const full = joinPath(dir, name);
      return { name, path: full, library: libraries.has(full) || full === DEFAULT_DB_PATH, empty: !FS[full]?.length && !FILES[full]?.length };
    }),
    files: accept ? (FILES[dir] ?? []).filter((f) => accept.includes(ext(f.name)))
      .sort((a, b) => b.modifiedAt.localeCompare(a.modifiedAt))
      .map((f) => ({ name: f.name, path: joinPath(dir, f.name), size: f.size, modifiedAt: f.modifiedAt })) : [],
  };
}
export function fsCreateFolder(dir, name) {
  const clean = name.replace(/[<>:"/\\|?*]/g, '').trim();
  if (!clean || !FS[dir] || FS[dir].includes(clean)) return { ok: false };
  FS[dir].push(clean);
  FS[joinPath(dir, clean)] = [];
  return { ok: true, path: joinPath(dir, clean) };
}

// ------------------------------------------------------------------ settings
// Only the general settings travel through here; password, server and MCP have their own endpoints (access.js).
const GENERAL = ['language', 'theme', 'dbPath', 'syncThreads'];
export const getSettings = () => ({ ...pick(config, GENERAL), defaultDbPath: DEFAULT_DB_PATH });
export function updateSettings(patch) {
  const prevPath = config.dbPath;
  config = { ...config, ...pick({ ...config, ...patch }, GENERAL), syncThreads: Math.min(8, Math.max(1, Math.round(patch.syncThreads ?? config.syncThreads))) };
  saveConfig(config);
  emit('settings');
  if (config.dbPath !== prevPath) { openLibrary(config.dbPath); emit('library'); emit('connections'); emit('tasks'); emit('checklists'); emit('snapshots'); }
  return getSettings();
}

