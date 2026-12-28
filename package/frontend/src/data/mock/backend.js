// The mock backend: everything the Go service will provide, simulated in memory.
// Methods return plain data (the API layer copies it and adds latency); changes are announced through onChange().
import { kindOfExt } from '../domain/fileKinds.js';
import { seedLibrary, seedPlatforms, BUILTIN_PLATFORMS, daysAgo, isoOf } from './seed.js';
import { documentText } from './files.js';
import { asked, loadConfig, saveConfig, loadDbPrefs, saveDbPrefs, DEFAULT_DB_PATH } from './persist.js';
import { searchLibrary, norm } from '../domain/search.js';
import { languageOf, plainText } from '../domain/content.js';
import { mediaKindOf, mediaKindOfFile, wordsOf } from '../domain/media.js';
import { sortPosts } from '../domain/order.js';
import { hashString } from '../domain/random.js';

// ------------------------------------------------------------------ change feed
const listeners = new Set();
export const emit = (topic) => { for (const fn of listeners) fn(topic); };
export const onChange = (fn) => { listeners.add(fn); return () => listeners.delete(fn); };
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
    L = { path, seeded: seededLib, ...(seededLib ? seedLibrary(config.language) : emptyLibrary()), prefs, edits: newEdits(), trash: new Map() };
    indexLibrary(L);
    // the sample library remembers a post you were reading earlier today
    if (seededLib && !L.prefs.lastViewed) L.prefs.lastViewed = { postId: L.postsByAuthor.get('a_kotori')?.[1]?.id, at: daysAgo(0, Math.max(0, new Date().getHours() - 2), 14) };
    libraries.set(path, L);
  }
  return L;
}
const lib = () => openLibrary(config.dbPath);
const savePrefs = (L) => { L.edits.prefs = true; saveDbPrefs(L.path, L.prefs); };
export { lib as currentLibrary, indexLibrary as reindex, authorView, notePostEdit, revise, savePrefs };

/**
 * What changed since the library last matched a snapshot: the earlier values of edited posts (with their files) and
 * authors, and whether page settings changed. Added and removed items are found by comparing with the snapshot itself.
 */
function newEdits() { return { posts: new Map(), authors: new Map(), prefs: false }; }
const POST_FIELDS = ['title', 'subtitle', 'publishedAt', 'archivedAt'];
/** What comes from the platform. `revision`: the version it was synced as, `original`: that version, once the post is not the same any more. A post that was added by hand has neither. */
const ORIGINAL_FIELDS = ['title', 'subtitle', 'publishedAt', 'coverFileId', 'blocks'];
const AUTHOR_FIELDS = ['platformId', 'name', 'handle', 'url', 'bio', 'avatar', 'banner', 'cover', 'coverFocus'];
const pick = (o, keys) => Object.fromEntries(keys.map((k) => [k, o[k]]));
function notePostEdit(L, p) {
  if (!L.edits.posts.has(p.id)) L.edits.posts.set(p.id, { ...pick(p, [...POST_FIELDS, 'blocks', 'coverFileId', 'version', 'revision', 'original', 'modifiedAt']), files: L.filesByPost.get(p.id) ?? [] });
}
function noteAuthorEdit(L, a) { if (!L.edits.authors.has(a.id)) L.edits.authors.set(a.id, pick(a, AUTHOR_FIELDS)); }
export { newEdits };

/** New posts, for the parts of the mock that act on them: fn(library, post, 'create'), before they show up. */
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
  return { id: p.id, name: p.name, kind: p.kind, color: p.color, site: p.site, authorUrl: p.authorUrl ?? '', icon: p.icon ?? null };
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
/** An author of the library, or somebody who is only on the list of an account. */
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
  return {
    ...authorView(L, a),
    platform: platformView(L, platformById(L, a.platformId)),
    stats: { files: files.length, media: countMedia(files), bytes: files.reduce((s, f) => s + f.size, 0) },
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
  emit('library');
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

const LANES = ['snapshot', 'index', 'download'];
function tick() {
  for (const lane of LANES) {
    const inLane = (x) => RUNNERS[x.type].lane === lane;
    let t = tasks.find((x) => x.state === 'running' && inLane(x));
    if (!t) {
      t = tasks.find((x) => x.state === 'queued' && inLane(x));
      if (!t) continue;
      const first = t.firstStage ?? RUNNERS[t.type].firstStage;
      Object.assign(t, { state: 'running', stage: first, startedAt: nowIso(), nextAt: Date.now() + 500 });
      emit('tasks');
      continue;
    }
    if (Date.now() >= t.nextAt) RUNNERS[t.type].step(t);
  }
  if (!tasks.some((x) => x.state === 'running' || x.state === 'queued')) { clearInterval(ticker); ticker = null; }
}

const remoteOf = (L, { authorId, remoteId }) => L.remote[authorId]?.find((m) => m.remoteId === remoteId);
/** When it was noticed that a synced post is gone from the platform, or null while it is there. Nothing happens to the post for that. */
const removedAt = (L, post) => remoteOf(L, post)?.goneAt ?? null;
const originalOf = (L, post) => ({ ...pick(post, ORIGINAL_FIELDS), files: L.filesByPost.get(post.id) ?? [] });
function taskView(t) {
  const L = t.lib;
  return {
    id: t.id, type: t.type, state: t.state, stage: t.stage, processed: t.processed, total: t.total,
    createdAt: t.createdAt, startedAt: t.startedAt ?? null, finishedAt: t.finishedAt ?? null,
    label: t.label ?? null, unit: t.unit ?? null, platformId: t.platformId ?? null,
    authors: (t.authorIds ?? []).map((id) => authorChip(L, id)).filter(Boolean),
    result: t.result ?? null, error: t.error ?? null,
  };
}
export const getTasks = () => tasks.map(taskView);
export function clearTaskHistory() {
  for (let i = tasks.length - 1; i >= 0; i--) {
    if (!['done', 'failed', 'canceled'].includes(tasks[i].state)) continue;
    tasks.splice(i, 1);
  }
  emit('tasks');
}
export function cancelTask(id) {
  const t = tasks.find((x) => x.id === id);
  if (t && (t.state === 'queued' || t.state === 'running')) finish(t, 'canceled');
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
  // the statistics follow other changes after a while, but what is gone should not be offered there any more
  emit('library'); emit('checklists'); emit('stats');
  return { posts, files, back };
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
  const { views, multimedia, platformOrder } = L.prefs;
  for (const { id } of authors) { delete views[id]; delete multimedia[`author:${id}`]; delete L.checklists[id]; }
  if (platformId) { delete multimedia[`platform:${platformId}`]; L.prefs.platformOrder = platformOrder?.filter((id) => id !== platformId); }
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
/** A built-in platform stays one that can be used: it looks as it did at first. */
export function deletePlatform(id) {
  const L = lib(), custom = L.platforms.filter((p) => p.id === id), builtin = BUILTIN_PLATFORMS.some((p) => p.id === id);
  if (!custom.length && !builtin) return { ok: false };
  const authors = L.authors.filter((a) => a.platformId === id);
  dropPrefs(L, authors, id);
  if (builtin) delete L.platformEdits?.[id];
  takeOut(L, { posts: authors.flatMap((a) => L.postsByAuthor.get(a.id) ?? []), authors, platforms: custom });
  return { ok: true };
}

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

