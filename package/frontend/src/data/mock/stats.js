// What the statistics page shows. Nearly all of it follows from what the library knows anyway: posts and the day they
// were saved, files and their sizes, snapshots, index entries. Only one thing is written down for this page alone: for
// each day, how long PostPock was in use and how many posts were opened.
// Topic: 'stats', a few seconds after any of that has changed (a sync changes it several times a second).
import { currentLibrary, emit, getPlatforms, onChange } from './backend.js';
import { indexSize } from './indexing.js';
import { snapshotDates, snapshotSize } from './snapshots.js';
import { saveDbPrefs } from './persist.js';
import { daysAgo, isoOf } from './seed.js';
import { kindOfExt } from '../domain/fileKinds.js';
import { seeded } from '../domain/random.js';
import { SIZE_CLASSES, daySeries, sizeClassOf } from '../domain/stats.js';

const GB = 1024 ** 3;
export const today = () => isoOf(new Date()).slice(0, 10);

let soon = null, path = null;
const announce = () => { soon = null; path = currentLibrary().path; emit('stats'); };
onChange((topic) => {
  if (!['library', 'snapshots', 'index'].includes(topic)) return;
  if (path && currentLibrary().path !== path) { clearTimeout(soon); announce(); return; }      // another database
  soon ??= setTimeout(announce, 2500);
});

// ------------------------------------------------------------------ time in use
/** Add to today's record: { seconds } in use, or { views }: posts opened. */
function note(part) {
  const L = currentLibrary(), day = today(), now = L.prefs.use[day] ?? { seconds: 0, views: 0 };
  L.prefs.use = { ...L.prefs.use, [day]: { seconds: now.seconds + (part.seconds ?? 0), views: now.views + (part.views ?? 0) } };
  saveDbPrefs(L.path, L.prefs);        // like the reading history, no edit that a snapshot would have to save
  soon ??= setTimeout(announce, 2500);
}
export const addUse = (seconds) => note({ seconds });
const HALF_AN_HOUR = 30 * 60_000;
/** A post was opened. Coming back to the one that was open just now does not count again. */
export function countView(postId, before) {
  if (before?.postId !== postId || Date.now() - Date.parse(before.at) > HALF_AN_HOUR) note({ views: 1 });
}

/** What the sample library was used for before today; more on weekends, and whenever something was saved. */
function sampleUse(day, saved) {
  const r = seeded(`use|${day}`);
  if (!saved && r.chance(0.55)) return null;
  const weekend = new Date(`${day}T12:00`).getDay() % 6 === 0;
  const minutes = r.range(4, 34) * (weekend ? 1.8 : 1) + Math.sqrt(saved) * r.range(2, 13);
  return { seconds: Math.round(minutes * 60), views: Math.round(minutes / r.range(2, 5.5)) };
}

// ------------------------------------------------------------------ days
function daysOf(L) {
  const days = new Map();
  const at = (day) => { if (!days.has(day)) days.set(day, { day, posts: 0, files: 0, bytes: 0, seconds: 0, views: 0 }); return days.get(day); };
  for (const p of L.posts) {
    const d = at(p.archivedAt.slice(0, 10));
    d.posts++;
    for (const f of L.filesByPost.get(p.id) ?? []) { d.files++; d.bytes += f.size; }
  }
  if (L.seeded && days.size) for (const { day, posts } of daySeries([...days.values()], today()).slice(0, -1)) {
    const use = sampleUse(day, posts);
    if (use) Object.assign(at(day), use);
  }
  for (const [day, use] of Object.entries(L.prefs.use)) { const d = at(day); d.seconds += use.seconds; d.views += use.views; }
  return [...days.values()];
}

/** What was saved on a day, the latest first. */
export function getDay(day) {
  const L = currentLibrary();
  return L.posts.filter((p) => p.archivedAt.startsWith(day)).sort((a, b) => b.archivedAt.localeCompare(a.archivedAt))
    .map((p) => ({ id: p.id, title: p.title, cover: coverOf(L, p), author: authorLook(L, p.authorId) }));
}

// ------------------------------------------------------------------ the database as a whole
/** What the disks of the sample computer have room for, besides everything else that is on them. */
const DISKS = { 'C:': 85 * GB, 'D:': 723 * GB, 'E:': 1516 * GB };

export function getStats() {
  const L = currentLibrary(), files = L.files.reduce((sum, f) => sum + f.size, 0);
  // the text of the posts and what is known about each file, as rows of a database
  const posts = L.posts.reduce((sum, p) => sum + 900 + 2 * JSON.stringify(p.blocks).length, 0) + L.files.length * 420 + 262_144;
  const storage = { files, snapshots: snapshotSize(), index: indexSize(), posts };
  const used = storage.files + storage.snapshots + storage.index + storage.posts;
  const recent = new Set(L.posts.filter((p) => p.archivedAt >= daysAgo(90, 0, 0)).map((p) => p.id));
  const added = L.files.reduce((sum, f) => sum + (recent.has(f.postId) ? f.size : 0), 0);
  const drive = L.path.slice(0, 2).toUpperCase(), disk = drive in DISKS ? drive : 'D:';
  return {
    days: daysOf(L),
    snapshots: snapshotDates(),
    storage,
    disk: { name: disk, free: Math.max(0, DISKS[disk] - used) },
    growth: Math.round((added * (files ? used / files : 1)) / 90),
  };
}

// ------------------------------------------------------------------ what takes up the room
const MOST_POSTS = 300, TOP_POSTS = 24;
const byBytes = (a, b) => b.bytes - a.bytes || b.files - a.files;
const coverOf = (L, p) => L.filesById.get(p.coverFileId)?.url ?? null;
const authorLook = (L, id) => { const a = L.authorsById.get(id); return { id, name: a.name, avatar: a.avatar, platformId: a.platformId }; };

const empty = () => ({ authors: 0, posts: 0, files: 0, bytes: 0, kinds: {} });
function add(sum, more) {
  for (const k of ['authors', 'posts', 'files', 'bytes']) sum[k] += more[k];
  for (const [kind, n] of Object.entries(more.kinds)) {
    const own = (sum.kinds[kind] ??= { posts: 0, files: 0, bytes: 0 });
    for (const k of ['posts', 'files', 'bytes']) own[k] += n[k];
  }
  return sum;
}
const filePart = (f) => {
  const kind = kindOfExt(f.ext);
  return { type: 'file', id: f.id, name: `${f.name}.${f.ext}`, kind, authors: 0, posts: 0, files: 1, bytes: f.size, kinds: { [kind]: { posts: 0, files: 1, bytes: f.size } } };
};
function postPart(L, p) {
  const parts = (L.filesByPost.get(p.id) ?? []).map(filePart).sort(byBytes), sum = parts.reduce(add, empty());
  // a post is of the kind that takes up most of it
  const main = Object.entries(sum.kinds).sort((a, b) => b[1].bytes - a[1].bytes)[0]?.[0] ?? 'other';
  (sum.kinds[main] ??= { posts: 0, files: 0, bytes: 0 }).posts = 1;
  return { type: 'post', id: p.id, name: p.title, cover: coverOf(L, p), publishedAt: p.publishedAt, ...sum, posts: 1, parts };
}
function authorPart(L, a) {
  const posts = (L.postsByAuthor.get(a.id) ?? []).map((p) => postPart(L, p)).sort(byBytes);
  return { type: 'author', ...authorLook(L, a.id), cover: a.cover ?? a.banner, ...posts.reduce(add, empty()), authors: 1, parts: posts };
}
const without = ({ parts, ...part }) => part;

export function getSpace({ platformId, authorId } = {}) {
  const L = currentLibrary(), author = authorId ? L.authorsById.get(authorId) : null;
  const platforms = getPlatforms().map(({ id, name, color, icon }) => ({ id, name, color, icon }));
  const platform = platforms.find((p) => p.id === (author?.platformId ?? platformId)) ?? null;
  if ((authorId && !author) || (platformId && !platform)) return null;
  if (author) {
    const { parts, ...sum } = authorPart(L, author);
    return { platform, author: authorLook(L, authorId), sum, parts: parts.slice(0, MOST_POSTS) };
  }
  const authorsOn = (id) => L.authors.filter((a) => a.platformId === id).map((a) => authorPart(L, a)).sort(byBytes);
  if (platform) {
    const parts = authorsOn(platform.id);
    return { platform, author: null, sum: parts.reduce(add, empty()), parts: parts.map((a) => ({ ...a, parts: a.parts.slice(0, TOP_POSTS).map(without) })) };
  }
  const parts = platforms.map((p) => { const authors = authorsOn(p.id); return { type: 'platform', ...p, ...authors.reduce(add, empty()), parts: authors.map(without) }; })
    .filter((p) => p.authors).sort(byBytes);
  return { platform: null, author: null, sum: parts.reduce(add, empty()), parts };
}

/** The largest files, and what there is to narrow them down by (see api.stats.files). */
export function getFiles({ platformId, authorId, kind, ext, size, limit = 8 } = {}) {
  const L = currentLibrary();
  const inScope = L.files.filter((f) => {
    const p = L.postsById.get(f.postId);
    return p && (!platformId || p.platformId === platformId) && (!authorId || p.authorId === authorId) && (!kind || kindOfExt(f.ext) === kind);
  });
  const tally = (list, keyOf) => {
    const out = new Map();
    for (const f of list) { const n = out.get(keyOf(f)) ?? { files: 0, bytes: 0 }; n.files++; n.bytes += f.size; out.set(keyOf(f), n); }
    return out;
  };
  const exts = [...tally(inScope, (f) => f.ext)].map(([id, n]) => ({ ext: id, ...n })).sort(byBytes);
  const typed = ext ? inScope.filter((f) => f.ext === ext) : inScope, sizes = tally(typed, (f) => sizeClassOf(f.size));
  const list = (size ? typed.filter((f) => sizeClassOf(f.size) === size) : typed).sort((a, b) => b.size - a.size);
  return {
    kind: kind ?? null, total: list.length, bytes: list.reduce((sum, f) => sum + f.size, 0), exts,
    sizes: SIZE_CLASSES.map(({ id, from }) => ({ id, from, ...(sizes.get(id) ?? { files: 0, bytes: 0 }) })),
    items: list.slice(0, limit).map((f) => {
      const p = L.postsById.get(f.postId), pic = kindOfExt(f.ext) === 'image';
      return { id: f.id, name: f.name, ext: f.ext, kind: kindOfExt(f.ext), size: f.size, url: pic ? f.url : null, cover: f.resource === 'cover', post: { id: p.id, title: p.title }, author: authorLook(L, p.authorId) };
    }),
  };
}
