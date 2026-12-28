// Snapshots of the database directory — the data-security timeline. Topic: 'snapshots'.
// The Go service keeps them as the version history of the whole folder (the storage figure is that history's size).
// Here each snapshot remembers which posts, authors and custom platforms it holds; loading one rebuilds the library
// from them, so whatever was never saved in a snapshot is gone afterwards — exactly what the UI warns about.
//
// A snapshot that is deleted is only hidden: it stays part of the history. What was saved in it and in none before it counts
// as not saved again. With the last one on the timeline the whole history goes.
import {
  emit, currentLibrary, getIgnored, getTasks, reindex, registerTaskType, newTask, finish, fsAddFile, fsFile, getConfig, newEdits, onDeparture, setIgnored,
} from './backend.js';
import { favoritesOf, restoreFavorites } from './favorites.js';
import { daysAgo, isoOf } from './seed.js';
import { hashString } from '../domain/random.js';

const nowIso = () => isoOf(new Date());
const LIST_LIMIT = 48;      // items returned per change group
const FILE_LIMIT = 400;     // file rows returned per change list

// ------------------------------------------------------------------ state
const noHistory = () => ({ snapshots: [], head: null, busy: null, vault: { posts: new Map(), authors: new Map(), platforms: new Map() } });
function state(L) {
  if (!L.backup) {
    L.backup = noHistory();
    if (L.seeded) seedHistory(L);
  }
  return L.backup;
}
const visible = (B) => B.snapshots.filter((s) => !s.hidden);
const headOf = (B) => B.snapshots.find((s) => s.id === B.head) ?? null;
/** What the library is compared with: the snapshot it is based on, or if that was deleted, the one before it on the timeline. */
const baseOf = (B) => B.snapshots.slice(0, B.snapshots.indexOf(headOf(B)) + 1).findLast((s) => !s.hidden) ?? null;
const snapId = (L, salt) => `s_${hashString(`${L.path}|${salt}`).toString(36)}`;
const capture = (L) => ({
  posts: new Set(L.posts.map((p) => p.id)), authors: new Set(L.authors.map((a) => a.id)), platforms: new Set(L.platforms.map((p) => p.id)),
});
/** The library as it was at `iso`, judged by when each post was saved (authors and platforms are older than the history). */
const asOf = (L, iso) => ({ ...capture(L), posts: new Set(L.posts.filter((p) => p.archivedAt <= iso).map((p) => p.id)), favorites: favoritesOf(L, iso) });
const describe = (s) => ({ id: s.id, name: s.name, createdAt: s.createdAt, posts: [...s.posts], authors: [...s.authors], platforms: [...s.platforms], favorites: s.favorites, ignored: s.ignored });

// ------------------------------------------------------------------ the sample library's history
const HISTORY = [
  [141, 21, 12, { 'zh-CN': '第一次备份', en: 'First backup' }],
  [119, 22, 5, null],
  [97, 20, 48, { 'zh-CN': '换新电脑之前', en: 'Before moving to the new PC' }],
  [76, 23, 16, null],
  [58, 21, 37, { 'zh-CN': '大批同步之前', en: 'Before a big sync' }],
  [41, 22, 2, null],
  [27, 20, 30, { 'zh-CN': '月度备份', en: 'Monthly backup' }],
  [14, 21, 51, null],
  [3, 21, 30, null],
];
const ARCHIVED = [
  [236, 20, 40, { 'zh-CN': '整理收藏之前', en: 'Before tidying up' }],
  [205, 22, 18, null],
  HISTORY[0],
];

function seedHistory(L) {
  const B = L.backup;
  const lang = getConfig().language;
  const named = (n) => (n ? n[lang] ?? n.en : null);
  for (const [d, h, m, name] of HISTORY) {
    const at = daysAgo(d, h, m);
    B.snapshots.push({ id: snapId(L, at), name: named(name), createdAt: at, source: 'created', hidden: false, ...asOf(L, at) });
  }
  B.head = B.snapshots.at(-1).id;
  // edits made since the last snapshot, so the working state shows more than new posts
  const before = (o, keys) => Object.fromEntries(keys.map((k) => [k, o[k]]));
  for (const id of ['a_mizuha', 'a_sora']) { const a = L.authorsById.get(id); if (a) L.edits.authors.set(id, before(a, ['bio', 'avatar'])); }
  const last = B.snapshots.at(-1).createdAt;
  for (const p of L.posts) if (p.modifiedAt > last && !L.edits.posts.has(p.id)) L.edits.posts.set(p.id, { ...p.original, original: null, modifiedAt: null, revision: p.revision, version: p.version });
  L.edits.prefs = true;
  // an archive exported months ago waits in the backup folder
  const old = ARCHIVED.map(([d, h, m, name]) => { const at = daysAgo(d, h, m); return { id: snapId(L, at), name: named(name), createdAt: at }; });
  fsAddFile('D:\\PostPock\\backup', { name: `PostPock-snapshots-${old.at(-1).createdAt.slice(0, 10)}.ppsnap`, size: 96_400_000_000, modifiedAt: daysAgo(140, 9, 26), snapshots: old });
}

// ------------------------------------------------------------------ lookups
const postOf = (L, id) => L.postsById.get(id) ?? L.backup.vault.posts.get(id)?.post ?? null;
const filesOf = (L, id) => L.filesByPost.get(id) ?? L.backup.vault.posts.get(id)?.files ?? [];
const authorOf = (L, id) => L.authorsById.get(id) ?? L.backup.vault.authors.get(id) ?? null;
const platformOf = (L, id) => L.platforms.find((p) => p.id === id) ?? L.backup.vault.platforms.get(id) ?? null;
const coverOf = (L, p) => filesOf(L, p.id).find((f) => f.id === p.coverFileId)?.url ?? filesOf(L, p.id).find((f) => f.resource === 'image')?.url ?? null;
const newest = (L, ids) => ids.map((id) => postOf(L, id)).filter(Boolean).sort((a, b) => b.archivedAt.localeCompare(a.archivedAt));

// ------------------------------------------------------------------ differences
const minus = (a, b) => [...a].filter((x) => !b.has(x));
const EMPTY = { posts: new Set(), authors: new Set(), platforms: new Set() };

/** What was edited on the way from `base` to `to`: in the snapshots after the one up to the other, and for 'working' since the last of them. */
function editsIn(L, base, to) {
  const B = L.backup, at = (s) => B.snapshots.indexOf(s) + 1, saved = B.snapshots.slice(at(base), at(to === 'working' ? headOf(B) : to)).map((s) => s.edited).filter(Boolean);
  if (to === 'working') saved.push({ posts: [...L.edits.posts.keys()], authors: [...L.edits.authors.keys()], prefs: L.edits.prefs });
  const all = (k) => [...new Set(saved.flatMap((e) => e[k]))];
  return { posts: all('posts'), authors: all('authors'), prefs: saved.some((e) => e.prefs) };
}

/** What changed from `base` (a snapshot, or nothing) to `to` (a snapshot, or 'working' = the database folder now). */
function diff(L, base, to) {
  const working = to === 'working';
  const cur = working ? capture(L) : to;
  const from = base ?? EMPTY;
  const edited = editsIn(L, base, to);
  return {
    posts: { added: minus(cur.posts, from.posts), deleted: minus(from.posts, cur.posts), modified: edited.posts.filter((id) => from.posts.has(id) && cur.posts.has(id)) },
    authors: { added: minus(cur.authors, from.authors), deleted: minus(from.authors, cur.authors), modified: edited.authors.filter((id) => from.authors.has(id) && cur.authors.has(id)) },
    platforms: { added: minus(cur.platforms, from.platforms), deleted: minus(from.platforms, cur.platforms), modified: [] },
    prefs: !!base && edited.prefs,
  };
}
function summarize(d) {
  const sum = (k) => d.posts[k].length + d.authors[k].length + d.platforms[k].length;
  const added = sum('added'), deleted = sum('deleted'), modified = sum('modified') + (d.prefs ? 1 : 0);
  return {
    total: added + deleted + modified, added, modified, deleted,
    posts: { added: d.posts.added.length, modified: d.posts.modified.length, deleted: d.posts.deleted.length },
    authors: { added: d.authors.added.length, modified: d.authors.modified.length, deleted: d.authors.deleted.length },
  };
}

const postItem = (L, p) => {
  const a = authorOf(L, p.authorId);
  return { id: p.id, title: p.title, cover: coverOf(L, p), at: p.archivedAt, inLibrary: L.postsById.has(p.id), author: a ? { name: a.name, avatar: a.avatar } : null };
};
function groupsOf(L, d) {
  const groups = [];
  for (const change of ['added', 'modified', 'deleted']) {
    const ids = d.posts[change];
    if (ids.length) groups.push({ kind: 'post', change, count: ids.length, items: newest(L, ids).slice(0, LIST_LIMIT).map((p) => postItem(L, p)) });
  }
  for (const change of ['added', 'modified', 'deleted']) {
    const ids = d.authors[change];
    if (ids.length) groups.push({ kind: 'author', change, count: ids.length, items: ids.slice(0, LIST_LIMIT).map((id) => authorOf(L, id)).filter(Boolean).map((a) => ({ id: a.id, name: a.name, avatar: a.avatar })) });
  }
  for (const change of ['added', 'deleted']) {
    const ids = d.platforms[change];
    if (ids.length) groups.push({ kind: 'platform', change, count: ids.length, items: ids.map((id) => platformOf(L, id)).filter(Boolean).map((p) => ({ id: p.id, name: p.name, color: p.color, icon: p.icon ?? null })) });
  }
  if (d.prefs) groups.push({ kind: 'settings', change: 'modified', count: 1, items: [] });
  return groups;
}

/** The same changes as files of the database folder (the Go service reports these; the UI maps them back). */
function fileRows(L, d) {
  const rows = [];
  const media = (p, f) => {
    const a = authorOf(L, p.authorId);
    return `media\\${p.platformId}\\${a?.handle || p.authorId}\\${p.remoteId}\\${f.name}.${f.ext}`;
  };
  if (summarize(d).total) rows.push({ path: 'library.db', change: 'modified' });
  for (const change of ['added', 'deleted']) {
    for (const p of newest(L, d.posts[change])) for (const f of filesOf(L, p.id)) rows.push({ path: media(p, f), change });
  }
  return { total: rows.length, items: rows.slice(0, FILE_LIMIT) };
}

function previews(L, s, prev) {
  const added = newest(L, prev ? minus(s.posts, prev.posts) : [...s.posts]).slice(0, 4);
  if (added.length < 4) added.push(...newest(L, [...s.posts]).filter((p) => !added.includes(p)).slice(0, 4 - added.length));
  return added.map((p) => coverOf(L, p)).filter(Boolean);
}

function storageOf(L) {
  const B = state(L);
  const ids = new Set();
  for (const s of B.snapshots) for (const id of s.posts) ids.add(id);
  let bytes = 0;
  for (const id of ids) for (const f of filesOf(L, id)) bytes += f.size;
  return Math.round(bytes * 0.97) + ids.size * 2_048 + B.snapshots.length * 65_536;
}

/** What all snapshots of the open library take up together, and when each was made: [{ id, name, createdAt }], oldest first. */
export const snapshotSize = () => storageOf(currentLibrary());
export const snapshotDates = () => visible(state(currentLibrary())).map(({ id, name, createdAt }) => ({ id, name, createdAt }));

/** Whose changes go into a snapshot: those of the chosen authors, and those of authors who were deleted: nobody can choose them any more. */
const goesIn = (L, sel) => (authorId) => sel.has(authorId) || !L.authorsById.has(authorId);
/** Only the part of a difference that belongs to them; platforms and page settings are library-wide. */
function scoped(L, d, sel) {
  const chosen = goesIn(L, sel);
  const mine = (ids) => ids.filter((id) => chosen(postOf(L, id)?.authorId));
  const theirs = (ids) => ids.filter(chosen);
  return {
    posts: { added: mine(d.posts.added), deleted: mine(d.posts.deleted), modified: mine(d.posts.modified) },
    authors: { added: theirs(d.authors.added), deleted: theirs(d.authors.deleted), modified: theirs(d.authors.modified) },
    platforms: d.platforms, prefs: d.prefs,
  };
}
/** Unsaved changes per author, and the ones that belong to the whole library; that somebody was deleted is one of those. */
function pendingByAuthor(L, d) {
  const count = new Map();
  let gone = 0;
  const add = (id) => { if (L.authorsById.has(id)) count.set(id, (count.get(id) ?? 0) + 1); else gone++; };
  for (const k of ['added', 'deleted', 'modified']) {
    for (const id of d.posts[k]) add(postOf(L, id)?.authorId);
    for (const id of d.authors[k]) add(id);
  }
  return {
    authors: [...count].map(([id, changes]) => ({ id, changes })),
    shared: gone + d.platforms.added.length + d.platforms.deleted.length + (d.prefs ? 1 : 0),
  };
}

// ------------------------------------------------------------------ reading
export function getBackup() {
  const L = currentLibrary(), B = state(L);
  const shown = visible(B);
  const base = baseOf(B);
  const working = diff(L, base, 'working');
  return {
    dbPath: L.path,
    storage: storageOf(L),
    head: base?.id ?? null,
    busy: B.busy,
    current: { authors: L.authors.length, posts: L.posts.length },
    pending: { ...summarize(working), ...pendingByAuthor(L, working) },
    snapshots: shown.map((s, i) => ({
      id: s.id, name: s.name, createdAt: s.createdAt, source: s.source,
      totals: { authors: s.authors.size, posts: s.posts.size },
      changes: summarize(diff(L, shown[i - 1] ?? null, s)),
      previews: previews(L, s, shown[i - 1] ?? null),
    })),
  };
}

/** id: a snapshot (what it saved compared with the one before it) or 'working' (the folder now, against the current snapshot). */
export function getChanges(id) {
  const L = currentLibrary(), B = state(L);
  const shown = visible(B);
  let base, to;
  if (id === 'working') { base = baseOf(B); to = 'working'; }
  else {
    const i = shown.findIndex((s) => s.id === id);
    if (i < 0) return null;
    base = shown[i - 1] ?? null; to = shown[i];
  }
  const d = diff(L, base, to);
  return { base: base ? { id: base.id, name: base.name, createdAt: base.createdAt } : null, summary: summarize(d), groups: groupsOf(L, d), files: fileRows(L, d) };
}

// ------------------------------------------------------------------ creating
/**
 * Save the chosen authors' changes on top of the current snapshot. Other authors keep what that snapshot held, and
 * their changes stay unsaved; platforms and page settings belong to the whole library and always go in.
 */
function commit(L, name, sel) {
  const B = state(L);
  const base = baseOf(B) ?? EMPTY, chosen = goesIn(L, sel);
  const cur = capture(L);
  const authorOf = (id) => postOf(L, id)?.authorId;
  const posts = new Set([...base.posts].filter((id) => !chosen(authorOf(id))));
  for (const id of cur.posts) if (sel.has(authorOf(id))) posts.add(id);
  const authors = new Set([...base.authors].filter((id) => !chosen(id)));
  for (const id of cur.authors) if (sel.has(id)) authors.add(id);
  const editedPosts = [...L.edits.posts.keys()].filter((id) => sel.has(authorOf(id)));
  const editedAuthors = [...L.edits.authors.keys()].filter((id) => sel.has(id));
  const at = nowIso();
  const s = {
    id: snapId(L, `${at}|${B.snapshots.length}|${Math.random()}`), name: name || null, createdAt: at, source: 'created', hidden: false,
    posts, authors, platforms: cur.platforms, favorites: favoritesOf(L), ignored: getIgnored(L), authorScope: [...sel],
    edited: { posts: editedPosts, authors: editedAuthors, prefs: L.edits.prefs },
  };
  B.snapshots.push(s);
  B.head = s.id;
  for (const id of editedPosts) L.edits.posts.delete(id);
  for (const id of editedAuthors) L.edits.authors.delete(id);
  L.edits.prefs = false;
  return s;
}
const everyone = (L) => new Set(L.authors.map((a) => a.id));
/** A snapshot of what these authors have, on the spot, for what is about to be deleted. → is all of it saved now */
export function saveNow(name, authorIds) {
  const L = currentLibrary(), B = state(L), sel = new Set(authorIds);
  if (B.busy) return false;
  if (summarize(scoped(L, diff(L, baseOf(B), 'working'), sel)).total) { commit(L, name, sel); emit('snapshots'); }
  return true;
}
/** How much of these authors is in no snapshot, and the one that has the rest. → { unsaved (changes), snapshot: { id, name, createdAt } | null } */
export function savedOf(authorIds) {
  const L = currentLibrary(), base = baseOf(state(L)), of = new Set(authorIds), { authors } = pendingByAuthor(L, diff(L, base, 'working'));
  return { unsaved: authors.reduce((sum, a) => sum + (of.has(a.id) ? a.changes : 0), 0), snapshot: base && { id: base.id, name: base.name, createdAt: base.createdAt } };
}

/** authorIds: whose changes go into the snapshot. Nobody has to be chosen when there are only changes of the whole library. */
export function createSnapshot(name, authorIds) {
  const L = currentLibrary(), B = state(L);
  if (B.busy) return { ok: false, error: 'busy' };
  const sel = new Set(authorIds ?? []);
  const d = scoped(L, diff(L, baseOf(B), 'working'), sel);
  if (!summarize(d).total) return { ok: false, error: sel.size ? 'nothing' : 'authors' };
  const label = String(name ?? '').trim() || null;
  const t = newTask(L, { type: 'snapshot', label, name: label, authorIds: [...sel], total: Math.max(1, fileRows(L, d).total) });
  B.busy = t.id;
  emit('snapshots');
  return { ok: true, taskId: t.id };
}

registerTaskType('snapshot', {
  lane: 'snapshot', firstStage: 'scanning',
  step(t) {
    if (t.stage === 'scanning') { t.stage = 'saving'; t.nextAt = Date.now() + 500; emit('tasks'); return; }
    t.processed = Math.min(t.total, t.processed + Math.max(1, Math.ceil(t.total / 26)));
    if (t.processed < t.total) { t.nextAt = Date.now() + 110; emit('tasks'); return; }
    const s = commit(t.lib, t.name, new Set(t.authorIds));
    t.lib.backup.busy = null;
    finish(t, 'done', { result: { changes: t.total, id: s.id } });
    emit('snapshots');
  },
});

// ------------------------------------------------------------------ loading
/** Everything that some snapshot holds, those that were deleted included: they can come back. → { posts, authors, platforms }, each a Set of ids */
function heldIn(B) {
  const kept = { posts: new Set(), authors: new Set(), platforms: new Set() };
  for (const x of B.snapshots) for (const k of Object.keys(kept)) for (const id of x[k]) kept[k].add(id);
  return kept;
}
/** What is deleted from the library while a snapshot holds it goes to the vault, the way it was when it was saved. */
onDeparture((L, { posts, authors, platforms }) => {
  const { vault } = state(L), kept = heldIn(L.backup), edits = { posts: [], authors: [] };
  const takeEdit = (k, id) => { const before = L.edits[k].get(id); if (before) { edits[k].push([id, before]); L.edits[k].delete(id); } return before; };
  for (const p of posts) {
    const { files = L.filesByPost.get(p.id) ?? [], ...before } = takeEdit('posts', p.id) ?? {};
    if (kept.posts.has(p.id)) vault.posts.set(p.id, { post: { ...p, ...before }, files });
  }
  for (const a of authors) { const before = takeEdit('authors', a.id); if (kept.authors.has(a.id)) vault.authors.set(a.id, { ...a, ...before }); }
  for (const p of platforms) if (kept.platforms.has(p.id)) vault.platforms.set(p.id, p);
  return (ids) => { for (const [id, before] of edits.posts) if (ids.has(id)) L.edits.posts.set(id, before); for (const p of posts) if (ids.has(p.id)) vault.posts.delete(p.id); };
});

/** Rebuild the library from a snapshot. Anything held by no snapshot is dropped; uncommitted edits are undone. */
function restore(L, s) {
  const B = state(L), kept = heldIn(B);

  for (const [id, { files: hadFiles, ...before }] of L.edits.posts) {
    const p = L.postsById.get(id);
    if (!p) continue;
    Object.assign(p, before);
    if (hadFiles) L.filesByPost.set(id, hadFiles);
  }
  for (const [id, before] of L.edits.authors) { const a = L.authorsById.get(id); if (a) Object.assign(a, before); }

  const posts = [], files = [];
  for (const p of L.posts) {
    const own = L.filesByPost.get(p.id) ?? [];
    if (s.posts.has(p.id)) { posts.push(p); files.push(...own); } else if (kept.posts.has(p.id)) B.vault.posts.set(p.id, { post: p, files: own });
  }
  for (const id of s.posts) {
    const v = !L.postsById.has(id) && B.vault.posts.get(id);
    if (v) { posts.push(v.post); files.push(...v.files); B.vault.posts.delete(id); }
  }
  const swap = (list, ids, vault, keep) => {
    const next = [];
    for (const x of list) { if (ids.has(x.id)) next.push(x); else if (keep.has(x.id)) vault.set(x.id, x); }
    for (const id of ids) if (!next.some((x) => x.id === id) && vault.has(id)) { next.push(vault.get(id)); vault.delete(id); }
    return next;
  };
  L.authors = swap(L.authors, s.authors, B.vault.authors, kept.authors);
  L.platforms = swap(L.platforms, s.platforms, B.vault.platforms, kept.platforms);
  L.posts = posts;
  L.files = files;
  L.trash.clear();        // posts deleted before belong to what there was before
  reindex(L);
  restoreFavorites(L, s.favorites);
  setIgnored(L, s.ignored);
  L.edits = newEdits();
}

export function loadSnapshot(id, { saveFirst = false } = {}) {
  const L = currentLibrary(), B = state(L);
  const s = B.snapshots.find((x) => x.id === id);
  if (!s || B.busy) return { ok: false };
  if (saveFirst) saveNow(null, everyone(L));
  restore(L, s);
  B.head = s.id;
  emit('snapshots'); emit('library'); emit('checklists');
  return { ok: true };
}

// ------------------------------------------------------------------ deleting
/** last: the whole history may go with it. Without that the last snapshot stays, whatever somebody took it for. */
export function deleteSnapshot(id, { last = false } = {}) {
  const L = currentLibrary(), B = state(L), shown = visible(B), s = shown.find((x) => x.id === id);
  if (!s) return { ok: false, error: 'gone' };
  const erased = shown.length === 1;
  if (!erased) s.hidden = true;
  else if (!last) return { ok: false, error: 'last' };
  else if (B.busy || getTasks().some((t) => t.type.startsWith('snapshot') && ['queued', 'running'].includes(t.state))) return { ok: false, error: 'busy' };
  else { L.backup = noHistory(); L.edits = newEdits(); }
  emit('snapshots');
  return { ok: true, erased };
}
/** Put a deleted snapshot back on the timeline, as long as there is the history it belongs to. */
export function restoreSnapshot(id) {
  const s = state(currentLibrary()).snapshots.find((x) => x.id === id);
  if (s) { s.hidden = false; emit('snapshots'); }
  return { ok: !!s };
}

// ------------------------------------------------------------------ export & import
export function exportSnapshots({ ids, dir }) {
  const L = currentLibrary(), B = state(L);
  const list = visible(B).filter((s) => ids.includes(s.id));
  if (!list.length || !String(dir ?? '').trim()) return { ok: false };
  const t = newTask(L, { type: 'snapshot-export', label: null, total: list.length * 6, ids: list.map((s) => s.id), dir: dir.trim() });
  return { ok: true, taskId: t.id };
}
registerTaskType('snapshot-export', {
  lane: 'snapshot', firstStage: 'packing',
  step(t) {
    t.processed++;
    if (t.processed < t.total) { t.nextAt = Date.now() + 150; emit('tasks'); return; }
    const B = state(t.lib);
    const list = B.snapshots.filter((s) => t.ids.includes(s.id));
    const file = fsAddFile(t.dir, { name: `PostPock-snapshots-${nowIso().slice(0, 10)}.ppsnap`, size: storageOf(t.lib), modifiedAt: nowIso(), snapshots: list.map(describe) });
    finish(t, 'done', { result: { count: list.length, file } });
  },
});

/** What an archive holds, and which of it is already on the timeline. */
export function inspectArchive(path) {
  const f = fsFile(path);
  if (!f?.snapshots) return { ok: false };
  const B = state(currentLibrary());
  return {
    ok: true, path, name: f.name, size: f.size, modifiedAt: f.modifiedAt,
    snapshots: f.snapshots.map((d) => {
      const has = B.snapshots.find((s) => s.id === d.id);
      return { id: d.id, name: d.name, createdAt: d.createdAt, present: !!has && !has.hidden };
    }).sort((a, b) => a.createdAt.localeCompare(b.createdAt)),
  };
}

export function importArchive(path) {
  const L = currentLibrary();
  const f = fsFile(path);
  if (!f?.snapshots) return { ok: false };
  const t = newTask(L, { type: 'snapshot-import', label: f.name, total: f.snapshots.length * 5, path });
  return { ok: true, taskId: t.id };
}
registerTaskType('snapshot-import', {
  lane: 'snapshot', firstStage: 'reading',
  step(t) {
    if (t.stage === 'reading') { t.stage = 'importing'; t.nextAt = Date.now() + 400; emit('tasks'); return; }
    t.processed++;
    if (t.processed < t.total) { t.nextAt = Date.now() + 140; emit('tasks'); return; }
    const L = t.lib, B = state(L);
    const known = (ids, has) => new Set(ids.filter(has));
    let added = 0, skipped = 0;
    for (const d of fsFile(t.path)?.snapshots ?? []) {
      const has = B.snapshots.find((s) => s.id === d.id);
      if (has && !has.hidden) { skipped++; continue; }
      added++;
      if (has) { has.hidden = false; continue; }
      const sets = d.posts
        ? { posts: known(d.posts, (id) => !!postOf(L, id)), authors: known(d.authors, (id) => !!authorOf(L, id)), platforms: known(d.platforms, (id) => !!platformOf(L, id)), favorites: d.favorites, ignored: d.ignored }
        : asOf(L, d.createdAt);
      B.snapshots.push({ id: d.id, name: d.name, createdAt: d.createdAt, source: 'imported', hidden: false, ...sets });
    }
    B.snapshots.sort((a, b) => a.createdAt.localeCompare(b.createdAt));
    finish(t, 'done', { result: { added, skipped } });
    emit('snapshots');
  },
});
