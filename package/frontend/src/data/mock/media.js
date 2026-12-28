// The multimedia page: every picture, video and recording of the library in one long list, and the notes that are made on them.
// Notes belong to their file and are saved with the post it is in; the text index of a post covers them.
import { authorView, currentLibrary, emit, getAuthorView, getHomeView, getPlatforms, notePostEdit, reindex, revise } from './backend.js';
import { contentOf, entryOf } from './files.js';
import { alikeTo, meansTheSame, statusOfMedia, think } from './indexing.js';
import { packZip } from './zip.js';
import { sanitizeValue, uniqueName } from '../domain/filename.js';
import { MEDIA_KINDS, mediaKindOf, mediaKindOfFile, tidyNotes, writtenOn } from '../domain/media.js';
import { sortAuthors, sortPosts } from '../domain/order.js';
import { hashString } from '../domain/random.js';
import { norm } from '../domain/search.js';

const MOST_ALIKE = 240;

/** The media files of a post, as they come in it. */
const mediaOf = (L, post) => (L.filesByPost.get(post.id) ?? []).filter((f) => f.url && mediaKindOfFile(f)).map((file) => ({ file, kind: mediaKindOf(file.ext), post }));
/** All of them, the way the library is arranged: platforms and authors as on the home page, posts as on the page of their author. */
function arranged(L, wanted) {
  const { sort, authorOrder } = getHomeView();
  return getPlatforms().flatMap((p) => {
    const own = L.authors.filter((a) => a.platformId === p.id && wanted(a));
    return sortAuthors(own.map((a) => authorView(L, a)), sort, authorOrder?.[p.id])
      .flatMap((a) => sortPosts(L.postsByAuthor.get(a.id) ?? [], getAuthorView(a.id).sort).flatMap((post) => mediaOf(L, post)));
  });
}

// ------------------------------------------------------------------ finding
/** → (entry) => is it found by its words: 'exact', or 'similar' (close in meaning), or null */
function wordsFinder(L, { text, fields, fuzzy }) {
  const q = norm(text.trim()), look = Object.values(fields ?? {}).some(Boolean) ? fields : { title: true, name: true, notes: true };
  const near = fuzzy ? meansTheSame(text) : null, captions = new Map(), names = new Map(L.authors.map((a) => [a.id, a.name]));
  const about = ({ file, post }) => {
    if (!captions.has(post.id)) captions.set(post.id, new Map(post.blocks.filter((b) => b.caption).map((b) => [b.fileId, b.caption])));
    return `${file.name}.${file.ext} ${file.alt ?? ''} ${captions.get(post.id).get(file.id) ?? ''}`;
  };
  return (x) => {
    const notes = writtenOn(x.file);
    if ((look.title && norm(`${names.get(x.post.authorId)} ${x.post.title} ${x.post.subtitle}`).includes(q)) || (look.name && norm(about(x)).includes(q)) || (look.notes && notes.some((n) => norm(n).includes(q)))) return 'exact';
    return near?.(x.post, { title: look.title, notes: look.notes ? notes : [] }) ? 'similar' : null;
  };
}

const byPost = (dateOf, up) => (a, b) => (up ? 1 : -1) * dateOf(a.post).localeCompare(dateOf(b.post)) || a.post.id.localeCompare(b.post.id, undefined, { numeric: true });
const published = (p) => p.publishedAt, saved = (p) => p.archivedAt;
const SORTS = {
  'published-desc': (list) => list.sort(byPost(published)), 'published-asc': (list) => list.sort(byPost(published, true)), 'archived-desc': (list) => list.sort(byPost(saved)),
  'size-desc': (list) => list.sort((a, b) => b.file.size - a.file.size),
  random: (list, seed) => { const at = new Map(list.map((x) => [x, hashString(`${seed}|${x.file.id}`)])); return list.sort((a, b) => at.get(a) - at.get(b)); },
};

/** See api.media.find for the query and what comes back. */
export async function findMedia(query) {
  await Promise.all([query.fuzzy && think('text'), query.like && think('image')]);
  const L = currentLibrary(), { platforms = [], authors = [], postId, kind, text = '', like, sort = 'library', seed } = query;
  const post = postId && L.postsById.get(postId), scoped = platforms.length || authors.length;
  let list = postId ? (post ? mediaOf(L, post) : []) : arranged(L, (a) => !scoped || platforms.includes(a.platformId) || authors.includes(a.id));
  if (query.noted) list = list.filter((x) => x.file.notes?.length);
  if (query.unindexed) list = list.filter((x) => Object.values(statusOfMedia(L, x.file, x.post)).some((status) => ['none', 'stale', 'failed'].includes(status)));
  const similar = new Set();
  if (text.trim()) {
    const find = wordsFinder(L, query), exact = [];
    for (const x of list) { const how = find(x); if (how === 'exact') exact.push(x); else if (how) similar.add(x); }
    list = [...exact, ...similar];
  }
  let searched = null;
  if (like) {
    const of = new Map(list.map((x) => [x.file, x])), alike = await alikeTo(like, list.map((x) => x.file));
    list = alike.files.slice(0, MOST_ALIKE).map((f) => of.get(f));
    searched = alike.searched;
  }
  const counts = Object.fromEntries(MEDIA_KINDS.map((k) => [k, list.filter((x) => x.kind === k).length]));
  if (kind) list = list.filter((x) => x.kind === kind);
  // what is most alike comes first, whatever the order is set to
  if (!like) SORTS[sort]?.(list, seed);

  const starts = list.flatMap((x, i) => (x.post === list[i - 1]?.post ? [] : [i]));
  return { ids: list.map((x) => x.file.id), similar: list.filter((x) => similar.has(x)).length, starts, counts, groups: like ? [] : groupsOf(L, list, sort, !!text.trim()), parts: postId ? [] : partsOf(L, list, platforms, authors), searched };
}

/** Runs of files that belong together: those of an author, or of a month. */
function groupsOf(L, list, sort, searching) {
  const keyOf = sort === 'library' ? (searching ? null : (x) => x.post.authorId)
    : sort === 'archived-desc' ? (x) => saved(x.post).slice(0, 7) : sort.startsWith('published') ? (x) => published(x.post).slice(0, 7) : null;
  if (!keyOf) return [];
  const groups = [];
  list.forEach((x, i) => {
    const key = keyOf(x), last = groups.at(-1);
    if (last?.key === key) { last.count++; if (x.post !== list[i - 1].post) last.posts++; return; }
    groups.push({ key, start: i, count: 1, posts: 1, ...(sort === 'library' ? { author: lookOf(L, L.authorsById.get(key)) } : { month: key }) });
  });
  return groups.map(({ key, ...g }) => g);
}
const lookOf = (L, a) => ({ id: a.id, name: a.name, avatar: a.avatar, platformId: a.platformId });

/** One step further in: the platforms, or with one platform chosen its authors. Each with how much there is, and a picture. */
function partsOf(L, list, platforms, authors) {
  const type = authors.length || platforms.length > 1 ? null : platforms.length ? 'author' : 'platform';
  if (!type) return [];
  const parts = new Map(), named = new Map(getPlatforms().map((p) => [p.id, p]));
  for (const x of list) {
    const id = type === 'author' ? x.post.authorId : x.post.platformId, part = parts.get(id) ?? { id, count: 0, preview: null };
    part.count++;
    part.preview ??= previewOf(x.file, x.kind);
    parts.set(id, part);
  }
  return [...parts.values()].map((part) => {
    if (type === 'author') { const { name, avatar } = L.authorsById.get(part.id); return { type, ...part, name, avatar }; }
    const { name, color, icon } = named.get(part.id);
    return { type, ...part, name, color, icon };
  });
}

// ------------------------------------------------------------------ files
const previewOf = (f, kind) => (kind === 'image' ? f.url : f.poster ?? f.cover ?? null);
/** A file as it is shown; kind is null for one that is neither picture, video nor audio. */
export function fileView(L, f, platforms) {
  const kind = mediaKindOf(f.ext), post = L.postsById.get(f.postId), author = L.authorsById.get(post.authorId), p = platforms.get(post.platformId);
  const { picture, notes } = statusOfMedia(L, f, post);
  return {
    id: f.id, kind, name: f.name, ext: f.ext, size: f.size, url: f.url, preview: previewOf(f, kind), alt: f.alt ?? null,
    width: f.width ?? null, height: f.height ?? null, duration: f.duration ?? null,
    savedAt: post.archivedAt, index: picture, notes: f.notes ?? [], notesIndex: notes,
    post: { id: post.id, title: post.title }, author: lookOf(L, author), platform: { id: p.id, name: p.name, color: p.color, icon: p.icon },
  };
}
export const platformMap = () => new Map(getPlatforms().map((p) => [p.id, p]));

export function getMedia(ids) {
  const L = currentLibrary(), platforms = platformMap();
  return ids.map((id) => L.filesById.get(id)).filter((f) => f && mediaKindOfFile(f) && L.postsById.has(f.postId)).map((f) => fileView(L, f, platforms));
}

/** A few pictures from different posts, and from different authors as long as there are any: others for every seed. */
export function pickMedia({ platforms = [], authors = [] }, { count, seed }) {
  const L = currentLibrary(), scoped = platforms.length || authors.length;
  const pool = L.files.filter((f) => {
    const p = f.resource === 'image' && f.url && L.postsById.get(f.postId);
    return p && (!scoped || platforms.includes(p.platformId) || authors.includes(p.authorId));
  }).map((f) => ({ f, at: hashString(`${seed}|${f.id}`) })).sort((a, b) => a.at - b.at).map((x) => x.f);
  const chosen = [];
  for (const keyOf of [(f) => L.postsById.get(f.postId).authorId, (f) => f.postId, (f) => f.id]) {
    const seen = new Set(chosen.map(keyOf));
    for (const f of pool) {
      if (chosen.length >= count) break;
      if (seen.has(keyOf(f)) || chosen.includes(f)) continue;
      seen.add(keyOf(f));
      chosen.push(f);
    }
  }
  const all = platformMap();
  return chosen.map((f) => fileView(L, f, all));
}

export function saveNotes(id, notes) {
  const L = currentLibrary(), file = L.filesById.get(id), post = file && L.postsById.get(file.postId);
  if (!post || !mediaKindOfFile(file)) return null;
  notePostEdit(L, post);
  // not changed in place: L.edits keeps the file as it was
  const next = { ...file, notes: tidyNotes(mediaKindOf(file.ext), notes) };
  L.files = L.files.map((f) => (f === file ? next : f));
  revise(post);
  reindex(L);
  emit('library');
  return fileView(L, next, platformMap());
}

// ------------------------------------------------------------------ downloads
/** One file as it is; several in one archive, in folders by author and post. ids: of files, or of posts for all there is in them. → { url, name, temporary } */
export async function getDownload(ids) {
  const L = currentLibrary(), files = [...new Set(ids.flatMap((id) => L.filesById.get(id) ?? L.filesByPost.get(id) ?? []))];
  if (!files.length) return null;
  const handOut = (blob, name) => ({ url: URL.createObjectURL(blob), name, temporary: true });
  if (files.length === 1) return handOut(await contentOf(L, files[0]), [files[0].name, files[0].ext].filter(Boolean).join('.'));
  const folder = (text) => sanitizeValue(text).replace(/[. ]+$/, '') || '_', taken = new Map();
  const entries = files.map((f) => {
    const post = L.postsById.get(f.postId), dir = `${folder(L.authorsById.get(post.authorId).name)}/${folder(post.title)} ${post.remoteId}`;
    if (!taken.has(dir)) taken.set(dir, new Set());
    return entryOf(L, f, `${dir}/${uniqueName(f.name, f.ext, taken.get(dir))}`);
  });
  return handOut(await packZip(entries), 'PostPock.zip');
}
