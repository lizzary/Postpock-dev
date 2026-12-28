// The text and image indexes: what is indexed, the models that do it, the rules that start it, and the graphics card it
// may run on. Topics: 'index' (statuses of posts and files) and 'indexing' (everything else, see getIndexing).
//
// What the Go service decides, this decides too: whether an index entry is still good. An entry is out of date when its
// post has changed since, or when it was made with another model than the one in use.
import {
  currentLibrary, emit, finish, cancelTask, getConfig, getPlatforms, newTask, onArrival, onChange, onDeparture, patchConfig, postOf, registerTaskType, search, searchDocs,
} from './backend.js';
import { asked, saveDbPrefs } from './persist.js';
import { daysAgo, isoOf } from './seed.js';
import { closenessTo, describedBy, likenessTo, meaningOf } from './similarity.js';
import { dueRules, indexKindOf, postState, reminderStep, ruleHolds } from '../domain/indexing.js';
import { writtenOn } from '../domain/media.js';
import { fieldsIn } from '../domain/search.js';
import { kindOfExt } from '../domain/fileKinds.js';
import { hashString } from '../domain/random.js';

const GB = 1024 ** 3, MB = 1024 ** 2;
const online = () => typeof navigator === 'undefined' || navigator.onLine !== false;
const settings = () => getConfig().index;
const patch = (part) => patchConfig({ index: { ...settings(), ...part } });

// ------------------------------------------------------------------ models
const MODELS = [
  { id: 'qwen3-embedding-0.6b', kind: 'text', name: 'Qwen3-Embedding-0.6B', size: 1.2 * GB, pace: 'light' },
  { id: 'bge-m3', kind: 'text', name: 'BGE-M3', size: 2.3 * GB, pace: 'light' },
  { id: 'qwen3-embedding-4b', kind: 'text', name: 'Qwen3-Embedding-4B', size: 8.1 * GB, pace: 'balanced', gpu: true },
  { id: 'qwen3-embedding-8b', kind: 'text', name: 'Qwen3-Embedding-8B', size: 15.2 * GB, pace: 'precise', gpu: true },
  { id: 'chinese-clip-l14', kind: 'image', name: 'Chinese-CLIP ViT-L/14', size: 1.6 * GB, pace: 'light' },
  { id: 'siglip2-so400m', kind: 'image', name: 'SigLIP 2 So400m', size: 4.5 * GB, pace: 'balanced' },
  { id: 'qwen3-vl-embedding-2b', kind: 'image', name: 'Qwen3-VL-Embedding-2B', size: 4.3 * GB, pace: 'precise', gpu: true },
];
const modelOf = (id) => MODELS.find((m) => m.id === id);
const isHere = (id) => settings().models.ready.includes(id);
/** The model in use for a kind of index, if it works: its files are on this computer. */
const working = (kind) => { const id = settings().models[kind]; return id && isHere(id) ? modelOf(id) : null; };
const downloads = new Map();     // model id → its task, or { failed: code } after one that did not work out

const progressOf = (t) => ({ stage: t.stage, done: t.processed, total: t.total });
function modelView(m, entries) {
  const d = downloads.get(m.id);
  return {
    id: m.id, kind: m.kind, name: m.name, size: m.size, pace: m.pace, gpu: !!m.gpu,
    state: d?.failed ? 'failed' : d ? 'downloading' : isHere(m.id) ? 'ready' : 'none',
    inUse: working(m.kind)?.id === m.id,
    progress: d && !d.failed ? progressOf(d) : null, error: d?.failed ?? null,
    indexed: entries.get(m.id) ?? 0,
  };
}

/** Get a model's files. `again` clears the ones that are here first; until it is done the model cannot be used. */
export function downloadModel(id, { again = false } = {}) {
  const m = modelOf(id), here = isHere(id);
  if (!m || (downloads.has(id) && !downloads.get(id).failed) || (here && !again)) return { ok: false };
  if (here) patch({ models: { ...settings().models, ready: settings().models.ready.filter((x) => x !== id) } });
  downloads.set(id, newTask(currentLibrary(), { type: 'model-download', label: m.name, unit: 'bytes', total: m.size, model: id, firstStage: here ? 'clearing' : undefined }));
  modelsChanged();
  return { ok: true };
}
export function cancelDownload(id) { const t = downloads.get(id); if (t?.id) cancelTask(t.id); return { ok: !!t }; }

registerTaskType('model-download', {
  lane: 'download', firstStage: 'downloading',
  step: download,
  ended(t) {
    downloads.delete(t.model);
    if (t.state === 'failed') downloads.set(t.model, { failed: t.error.code });
    if (t.state === 'done') {
      const { models } = settings(), { kind } = modelOf(t.model);
      const next = { ...models, ready: [...models.ready, t.model] };
      if (!working(kind)) next[kind] = t.model;            // the only working one is the one to use
      patch({ models: next });
    }
    modelsChanged();
  },
});
/** One moment of a download (a model, or the GPU components). It fails while the browser is offline. */
function download(t) {
  if (!online()) { finish(t, 'failed', { error: { code: 'offline' } }); return; }
  if (t.stage === 'verifying') { finish(t, 'done', { result: { bytes: t.total } }); return; }
  if (t.stage === 'clearing') { t.stage = 'downloading'; t.nextAt = Date.now() + 250; }
  else {
    t.processed = Math.min(t.total, t.processed + (t.total / 46) * (0.6 + Math.random() * 0.8));
    t.nextAt = Date.now() + 120;
    if (t.processed >= t.total) { t.stage = 'verifying'; t.nextAt = Date.now() + 900; }
  }
  emit('tasks'); emit('indexing');
}

export function chooseModel(id) {
  if (!isHere(id)) return { ok: false };
  patch({ models: { ...settings().models, [modelOf(id).kind]: id } });
  modelsChanged();
  const { kind } = modelOf(id), t = tally(currentLibrary());
  return { ok: true, outdated: kind === 'image' ? t.images.stale : t.posts.stale + t.documents.stale };
}
export function deleteModel(id) {
  if (!isHere(id)) return { ok: false };
  const { models } = settings(), { kind } = modelOf(id);
  patch({ models: { ...models, ready: models.ready.filter((x) => x !== id), [kind]: models[kind] === id ? null : models[kind] } });
  modelsChanged();
  return { ok: true };
}
function modelsChanged() { statusesChanged(currentLibrary()); reviewSoon(); }

// ------------------------------------------------------------------ index entries (they live in the database)
/**
 * L.index: { entries: Map(post or file id → { model, version?, error? }), queued: Set(ids), lastAt, reminder, seen, floor }
 * seen, floor: what the rules have announced so far (see review).
 */
function state(L) {
  if (!L.index) {
    L.index = { entries: new Map(), queued: new Set(), lastAt: null, reminder: null, tally: null, seen: null, floor: 0 };
    if (L.seeded) seedIndex(L);
    L.index.seen = L.prefs.indexSeen ?? { level: Math.floor(tally(L).unindexed / reminderStep(settings().auto.rules.count.x)), agedAt: null };
    L.index.floor = L.index.seen.level;
  }
  return L.index;
}
function statusOf(L, id, kind, version) {
  const X = state(L), e = X.entries.get(id);
  if (X.queued.has(id)) return 'queued';
  if (!e) return 'none';
  if (e.error) return 'failed';
  const model = working(kind);
  return (model && e.model !== model.id) || e.version !== version ? 'stale' : 'indexed';
}
const ownStatus = (L, post) => statusOf(L, post.id, 'text', post.version ?? 1);
const fileStatus = (L, f) => statusOf(L, f.id, indexKindOf(f.ext));
const filesOf = (L, post) => L.filesByPost.get(post.id) ?? [];
/** The parts of a post that can be indexed: the post itself, then its pictures and documents. */
const partsOf = (L, post) => [
  { id: post.id, kind: 'text', post },
  ...filesOf(L, post).filter((f) => indexKindOf(f.ext)).map((f) => ({ id: f.id, kind: indexKindOf(f.ext), post, file: f })),
];
const partStatus = (L, part) => (part.file ? fileStatus(L, part.file) : ownStatus(L, part.post));
/** Everything a model could index now that is not in its index, or no longer up to date. What failed is left alone. */
const pendingParts = (L) => L.posts.flatMap((p) => partsOf(L, p)).filter((x) => working(x.kind) && ['none', 'stale'].includes(partStatus(L, x)));

/** Files no model can read. Trying again does not help them, which is what the failed status is for. */
function troubleWith(f) {
  const h = hashString(`trouble|${f.id}`);
  if (f.ext === 'pdf') return h % 11 === 0 ? 'encrypted' : null;
  return h % 900 === 0 ? 'damaged' : null;
}
function put(L, part, model = working(part.kind)) {
  const error = part.file ? troubleWith(part.file) : null;
  state(L).entries.set(part.id, { model: model.id, ...(part.file ? {} : { version: part.post.version ?? 1 }), ...(error ? { error } : {}) });
  return !error;
}

/** How many of each there are in every status. Counted once per change: it goes through the whole library. */
function tally(L) {
  const X = state(L);
  if (X.tally) return X.tally;
  const blank = () => ({ total: 0, none: 0, queued: 0, stale: 0, failed: 0, indexed: 0 });
  const t = { posts: blank(), images: blank(), documents: blank(), unindexed: 0, models: new Map() };
  const add = (to, status) => { to.total++; to[status]++; };
  for (const p of L.posts) {
    add(t.posts, ownStatus(L, p));
    if (!X.entries.has(p.id)) t.unindexed++;
    for (const f of filesOf(L, p)) { const kind = indexKindOf(f.ext); if (kind) add(kind === 'image' ? t.images : t.documents, fileStatus(L, f)); }
  }
  for (const e of X.entries.values()) if (!e.error) t.models.set(e.model, (t.models.get(e.model) ?? 0) + 1);
  return (X.tally = t);
}

let soon = null;
/** Statuses changed. The pages that list them hear of it at most every 0.6 s: a task changes them many times a second. */
function statusesChanged(L) {
  state(L).tally = null;
  emit('indexing');
  if (!soon) soon = setTimeout(() => { soon = null; emit('index'); }, 600);
}

/**
 * The sample library's story: indexed until 31 hours ago with the text model in use. Its pictures were indexed on the
 * computer before this one, with a model that has not been downloaded here yet, so new pictures have been left out since.
 */
const LAST_INDEX_HOURS = 31, NEW_COMPUTER = 41;
function seedIndex(L) {
  const X = L.index, text = modelOf('qwen3-embedding-0.6b'), image = modelOf('siglip2-so400m');
  X.lastAt = isoOf(new Date(Date.now() - LAST_INDEX_HOURS * 3_600_000));
  const moved = daysAgo(NEW_COMPUTER, 0, 0);
  for (const post of L.posts) {
    const h = hashString(`index|${post.id}`);
    if (post.archivedAt > X.lastAt || h % 160 === 0) continue;
    for (const part of partsOf(L, post)) {
      if (part.kind === 'image' && post.archivedAt > moved) continue;
      if (part.file && hashString(`skipped|${part.id}`) % 140 === 0) continue;
      put(L, part, part.kind === 'image' ? image : text);
    }
    if (h % 90 === 1 || post.modifiedAt > X.lastAt) X.entries.get(post.id).version = 0;      // edited since
  }
}

// ------------------------------------------------------------------ reading
/** Everything about indexing except the statuses of single posts and files. */
export function getIndexing() {
  const L = currentLibrary(), X = state(L), t = tally(L), { onSync, onCreate, auto, remindersOff } = settings();
  return {
    lastIndexedAt: X.lastAt, unindexed: t.unindexed,
    coverage: { posts: t.posts, images: t.images, documents: t.documents },
    ready: { text: working('text')?.name ?? null, image: working('image')?.name ?? null },
    models: MODELS.map((m) => modelView(m, t.models)),
    gpu: gpuView(),
    settings: { onSync, onCreate, auto, remindersOff },
    reminder: X.reminder,
  };
}

/** Every post with the status of the post and of each file that can be indexed, by author, newest first. */
export function getIndexMap() {
  const L = currentLibrary(), platforms = new Map(getPlatforms().map((p) => [p.id, p]));
  return L.authors.map((a) => ({
    id: a.id, name: a.name, avatar: a.avatar, platformId: a.platformId, platform: platforms.get(a.platformId)?.name ?? '',
    posts: (L.postsByAuthor.get(a.id) ?? []).map((p) => {
      const [own, ...files] = partsOf(L, p).map((x) => ({ id: x.id, kind: x.kind, status: partStatus(L, x) }));
      return { id: p.id, title: p.title, publishedAt: p.publishedAt, status: own.status, notes: filesOf(L, p).reduce((n, f) => n + writtenOn(f).length, 0), files, others: filesOf(L, p).length - files.length, state: postState(own.status, files.map((f) => f.status)) };
    }),
  })).filter((a) => a.posts.length);
}
/** → { [post id]: cover address } for the posts of an author. */
export function getIndexCovers(authorId) {
  const L = currentLibrary();
  return Object.fromEntries((L.postsByAuthor.get(authorId) ?? []).map((p) => [p.id, L.filesById.get(p.coverFileId)?.url ?? null]));
}
/** All files of a post, with what is known about them; kind is null for those that cannot be indexed. */
export function getIndexFiles(postId) {
  const L = currentLibrary(), post = L.postsById.get(postId);
  return post ? filesOf(L, post).map((f) => {
    const kind = indexKindOf(f.ext);
    return { id: f.id, name: `${f.name}.${f.ext}`, ext: f.ext, type: kindOfExt(f.ext), size: f.size, kind, url: kind === 'image' ? f.url : null, status: kind ? fileStatus(L, f) : null, error: state(L).entries.get(f.id)?.error ?? null };
  }) : [];
}
/** How a post stands, for its page. null while there is neither an index nor a model to make one. */
export function getPostIndex(postId) {
  const L = currentLibrary(), post = L.postsById.get(postId);
  if (!post || (!working('text') && !state(L).entries.size)) return null;
  const [own, ...files] = partsOf(L, post).map((x) => partStatus(L, x));
  return postState(own, files);
}
/** How a media file stands: { picture: in the image index (null for video and audio), notes: what is written on it, in the text index of its post (null when there is nothing) } */
export const statusOfMedia = (L, f, post) => ({ picture: indexKindOf(f.ext) ? fileStatus(L, f) : null, notes: writtenOn(f).length ? ownStatus(L, post) : null });
/** What the indexes take up: a vector of about 4.6 KB for each entry, and the words of every post for keyword search. */
export function indexSize() {
  const L = currentLibrary();
  return state(L).entries.size * 4_710 + L.posts.length * 3_300;
}
/** How many posts of an author are not indexed; none are counted while there is no model to index them. */
export function countUnindexed(authorId) {
  const L = currentLibrary();
  return working('text') ? (L.postsByAuthor.get(authorId) ?? []).filter((p) => !state(L).entries.has(p.id)).length : 0;
}

// ------------------------------------------------------------------ indexing
/**
 * Index posts and files, given by their ids. Those that are up to date are skipped unless `again`; those without a
 * working model for their kind cannot be done. A file with notes brings its post along, whose text index covers them.
 * → { taskId, accepted, skipped, blocked }
 */
export function submitIndex(ids, { again = false } = {}) {
  const L = currentLibrary(), wanted = new Set(ids);
  for (const id of ids) { const f = L.filesById.get(id); if (f && writtenOn(f).length) wanted.add(f.postId); }
  const parts = L.posts.flatMap((p) => partsOf(L, p)).filter((x) => wanted.has(x.id));
  return start(L, parts, again);
}
function start(L, parts, again) {
  const X = state(L);
  const able = parts.filter((x) => working(x.kind));
  const items = able.filter((x) => { const st = partStatus(L, x); return st !== 'queued' && (again || st !== 'indexed'); })
    .sort((a, b) => (a.kind === 'image') - (b.kind === 'image'));      // text first, so that each model is loaded once
  if (items.length) {
    for (const x of items) X.queued.add(x.id);
    newTask(L, { type: 'index', authorIds: [...new Set(items.map((x) => x.post.authorId))], items, total: items.length, tried: { posts: 0, files: 0, failed: 0 } });
    statusesChanged(L);
  }
  return { accepted: items.length, skipped: able.length - items.length, blocked: parts.length - able.length };
}

registerTaskType('index', {
  lane: 'index', firstStage: 'loading-model',
  step(t) {
    const n = t.stage === 'loading-model' ? 0 : Math.max(1, Math.ceil(t.total / (gpuView().enabled ? 22 : 64)));
    for (let k = 0; k < n && t.processed < t.total; k++) {
      const part = t.items[t.processed];
      if (!t.lib.postsById.has(part.post.id)) { t.processed++; continue; }        // deleted meanwhile
      if (!working(part.kind)) { finish(t, 'failed', { error: { code: 'modelGone' } }); return; }
      const done = put(t.lib, part);
      if (!done) t.tried.failed++; else if (part.file) t.tried.files++; else t.tried.posts++;
      state(t.lib).queued.delete(part.id);
      t.processed++;
    }
    if (n) state(t.lib).lastAt = isoOf(new Date());
    if (t.processed >= t.total) { finish(t, 'done', { result: t.tried }); return; }
    t.stage = t.items[t.processed].kind === 'text' ? 'indexing-text' : 'indexing-images';
    t.nextAt = Date.now() + (t.total < 24 ? 260 : 130);
    emit('tasks'); statusesChanged(t.lib);
  },
  ended(t) {
    const X = state(t.lib);
    for (const x of t.items) X.queued.delete(x.id);
    X.floor = 0;
    statusesChanged(t.lib);
  },
});

/** Posts that were just synced or added are indexed on the spot, as far as the settings ask for it and models allow. */
onArrival((L, post, how) => {
  const want = settings()[how === 'sync' ? 'onSync' : 'onCreate'], X = state(L);
  const asks = (x) => want[x.kind] && (x.file?.resource === 'attachment' ? want.files : true);
  const parts = want.enabled ? partsOf(L, post).filter((x) => asks(x) && working(x.kind)) : [];
  for (const x of parts) put(L, x);
  if (parts.length) X.lastAt = isoOf(new Date());
  X.tally = null;
});

/** What is deleted goes from the indexes as well, and comes back with it. */
onDeparture((L, { posts, files }) => {
  const X = state(L), had = [...posts, ...files].map(({ id }) => [id, X.entries.get(id)]);
  for (const [id] of had) { X.entries.delete(id); X.queued.delete(id); }
  return (ids) => { for (const [id, entry] of had) if (entry && ids.has(id)) X.entries.set(id, entry); };
});

// ------------------------------------------------------------------ rules and reminders
/** patch: any of { onSync, onCreate, auto: { enabled, rules: { count, age } }, remindersOff }, each as deep as it changes. */
export function updateIndexSettings(change) {
  const merge = (a, b) => Object.fromEntries(Object.entries(a).map(([k, v]) => [k, !(k in b) ? v : v && typeof v === 'object' ? merge(v, b[k]) : b[k]]));
  const before = settings().auto;
  const next = merge(settings(), change);
  for (const rule of Object.values(next.auto.rules)) rule.x = Math.min(9999, Math.max(1, Math.round(rule.x) || 1));
  patch(next);
  // a rule that was changed starts over: what it announced before does not count any more
  const X = state(currentLibrary()), restarted = next.auto.enabled && !before.enabled;
  const changed = (rule) => restarted || JSON.stringify(before.rules[rule]) !== JSON.stringify(next.auto.rules[rule]);
  if (changed('count')) { X.seen = { ...X.seen, level: 0 }; X.floor = 0; }
  if (changed('age')) X.seen = { ...X.seen, agedAt: null };
  emit('indexing');
  if (changed('count') || changed('age')) reviewSoon();
  return { ok: true };
}

/** Let the rules look at the library: index in the background, remind, or both, as each one says. */
function review(L) {
  const X = state(L), { auto, remindersOff } = settings();
  const now = { unindexed: tally(L).unindexed, lastIndexedAt: X.lastAt, now: Date.now() };
  // a reminder goes once there is nothing left to remind of
  if (X.reminder && !X.reminder.rules.some((k) => ruleHolds[k](auto.rules[k], now))) { X.reminder = null; emit('indexing'); }
  if (!auto.enabled || !working('text')) return;
  const pending = pendingParts(L);
  if (!pending.length) return;
  // The sample library starts over with every page load, and so do the posts it syncs: what it announced for them
  // before (floor) is not announced again until something has been indexed.
  const { due, seen } = dueRules(auto.rules, now, { ...X.seen, level: Math.max(X.seen.level, X.floor) });
  if (seen.level !== X.seen.level || seen.agedAt !== X.seen.agedAt) {
    X.seen = seen;
    L.prefs.indexSeen = { ...seen, level: Math.max(seen.level, X.floor) };
    saveDbPrefs(L.path, L.prefs);
  }
  const started = due.some((k) => auto.rules[k].background) && start(L, pending, false).accepted > 0;
  const rules = remindersOff ? [] : due.filter((k) => auto.rules[k].remind);
  if (!rules.length) return;
  const newest = [...L.posts].filter((p) => ownStatus(L, p) !== 'indexed').sort((a, b) => b.archivedAt.localeCompare(a.archivedAt)).slice(0, 3);
  X.reminder = { rules: [...new Set([...(X.reminder?.rules ?? []), ...rules])], started, covers: newest.map((p) => L.filesById.get(p.coverFileId)?.url).filter(Boolean) };
  emit('indexing');
}
let reviewing = null;
/** After a change to the settings, once the hand has left them for a moment. */
function reviewSoon() { clearTimeout(reviewing); reviewing = setTimeout(() => review(currentLibrary()), 1500); }

export function dismissReminder() { state(currentLibrary()).reminder = null; emit('indexing'); }
export function muteReminders() { patch({ remindersOff: true }); dismissReminder(); }

onChange((topic) => {
  if (topic !== 'library') return;
  const L = currentLibrary();
  state(L).tally = null;
  emit('indexing');
  review(L);
});
if (typeof window !== 'undefined') setInterval(() => review(currentLibrary()), 60_000);

// ------------------------------------------------------------------ graphics card
// What the Go service would find on this computer. The first check misses cuDNN; once the guide has been followed (here:
// the check has been run again) it is found. `?no-gpu` in the address takes the cards out.
const CARDS = [
  { id: 'gpu-0', name: 'NVIDIA GeForce RTX 4070 SUPER', memory: 12 * GB, driver: '572.16' },
  { id: 'gpu-1', name: 'NVIDIA GeForce GTX 1650', memory: 4 * GB, driver: '572.16' },
];
const COMPONENTS = 318 * MB;
const CHECKS = ['card', 'cuda', 'cudnn'];
const NEED = { cuda: '12', cudnn: '9' };          // the versions the components are made for
let checking = null;             // the check that is running now
let fetching = null;             // the download of the components: its task, or { failed: code }

/** The cards as the last check found them: with the CUDA and cuDNN versions they can use, or null for none. */
function cardsFound() {
  const { checks } = settings().gpu;
  if (!checks || asked('no-gpu')) return [];
  return CARDS.map((c) => { const cudnn = checks > 1 ? '9.5' : null; return { ...c, cuda: '12.6', cudnn, usable: !!cudnn }; });
}
/**
 * steps: card, cuda, cudnn, components, in this order; each has a state: todo · waiting (for the ones before it) ·
 * checking · failed · ok, and for the components also available · downloading. `installed`: their files are on this computer, which they
 * can be without being of any use, once the card or its driver is gone.
 */
function gpuView() {
  const g = settings().gpu, cards = cardsFound(), at = checking ? CHECKS.indexOf(checking) : -1;
  const passed = { card: cards.length > 0, cuda: cards.some((c) => c.cuda), cudnn: cards.some((c) => c.usable) };
  const steps = CHECKS.map((id, i) => {
    const before = CHECKS.slice(0, i).every((k) => passed[k]);
    const settled = passed[id] ? 'ok' : before ? 'failed' : 'waiting';
    return { id, need: NEED[id] ?? null, state: checking ? (i === at ? 'checking' : i < at ? settled : 'waiting') : g.checks ? settled : 'todo' };
  });
  const able = !checking && passed.cudnn;
  const task = fetching && !fetching.failed ? fetching : null;
  steps.push({
    id: 'components', size: COMPONENTS, installed: g.runtime, progress: task && progressOf(task), error: fetching?.failed ?? null,
    state: !able ? 'waiting' : g.runtime ? 'ok' : task ? 'downloading' : fetching?.failed ? 'failed' : 'available',
  });
  const ready = passed.cudnn && g.runtime;
  return {
    checkedAt: g.checkedAt, checking: !!checking, steps, ready, enabled: ready && g.enabled, devices: g.devices,
    cards: checking ? cards.slice(0, at ? undefined : 0).map((c) => ({ ...c, cuda: at > 1 ? c.cuda : null, cudnn: null, usable: false })) : cards,
  };
}
const patchGpu = (part) => patch({ gpu: { ...settings().gpu, ...part } });

export function checkGpu() {
  if (checking) return { ok: false };
  patchGpu({ checks: Math.min(2, settings().gpu.checks + 1) });
  const next = (i) => {
    checking = CHECKS[i] ?? null;
    if (checking) setTimeout(() => next(i + 1), 850);
    else { patchGpu({ checkedAt: isoOf(new Date()) }); if (!gpuView().ready) patchGpu({ enabled: false }); }
    emit('indexing');
  };
  next(0);
  return { ok: true };
}
/**
 * Everything the models need to run on the card, except for what NVIDIA installs itself. `again` clears what is here first; until it is
 * done the processor does the work, and then the card is used as it was before.
 */
export function installGpuComponents({ again = false } = {}) {
  const here = settings().gpu.runtime;
  if ((here && !again) || (fetching && !fetching.failed)) return { ok: false };
  if (here) patchGpu({ runtime: false });
  fetching = newTask(currentLibrary(), { type: 'gpu-download', unit: 'bytes', total: COMPONENTS, firstStage: here ? 'clearing' : undefined });
  emit('indexing');
  return { ok: true };
}
export function deleteGpuComponents() {
  if (!settings().gpu.runtime) return { ok: false };
  patchGpu({ runtime: false, enabled: false });
  emit('indexing');
  return { ok: true };
}
export function cancelGpuComponents() { if (fetching?.id) cancelTask(fetching.id); return { ok: true }; }
registerTaskType('gpu-download', {
  lane: 'download', firstStage: 'downloading',
  step: download,
  ended(t) {
    fetching = t.state === 'failed' ? { failed: t.error.code } : null;
    // the cards that were used before, or the one with the most memory, which is a good one to begin with
    const usable = cardsFound().filter((c) => c.usable).sort((a, b) => b.memory - a.memory).map((c) => c.id), before = settings().gpu.devices.filter((id) => usable.includes(id));
    if (t.state === 'done') patchGpu({ runtime: true, devices: before.length ? before : usable.slice(0, 1) });
    emit('indexing');
  },
});
/** change: any of { enabled, devices (ids of usable cards, at least one) } */
export function setGpu({ enabled, devices }) {
  if (enabled && !gpuView().ready) return { ok: false };
  const chosen = devices?.filter((id) => cardsFound().some((c) => c.id === id && c.usable));
  patchGpu({ ...(enabled == null ? {} : { enabled }), ...(chosen?.length ? { devices: chosen } : {}) });
  emit('indexing');
  return { ok: true };
}

// ------------------------------------------------------------------ searching with the indexes
const SIMILAR = 40, CLOSE_ENOUGH = 0.5;
/** Is there a model for this kind of index that works? */
export const works = (kind) => !!working(kind);
/** Can this be found through its index: there, and made with the model in use? */
const findable = (L, id, kind) => { const e = state(L).entries.get(id), m = working(kind); return !!m && !!e && !e.error && e.model === m.id; };
const longest = (list, near) => list.reduce((best, text) => { const score = near(text); return score > best.score ? { text, score } : best; }, { text: null, score: 0 });

// A model is read into memory when it is needed, which takes the longer the larger it is, and leaves it again after five
// minutes without work.
const STAYS = 5 * 60_000, inMemory = new Map();                 // model id → { from (when it can be used), until }
const wait = (ms) => new Promise((done) => { setTimeout(done, ms); });
/** The time a model takes to look at what is searched for. onStage: 'loading' while it is not in memory yet, then 'running' */
export async function think(kind, onStage) {
  const m = working(kind);
  if (!m) throw new Error(`There is no ${kind} index model to search with`);
  const now = Date.now(), kept = inMemory.get(m.id), from = kept && now < kept.until ? kept.from : now + 1200 + Math.min(2400, (m.size / GB) * 480);
  inMemory.set(m.id, { from, until: Math.max(now, from) + STAYS });
  if (from > now) { onStage?.('loading'); await wait(from - now); onStage?.('running'); }
  await wait(kind === 'text' ? 520 + Math.random() * 560 : 760 + Math.random() * 640);
}

/**
 * → (doc, look) => what of a doc (see searchDocs) is close in meaning to the words, as a search result with its `score`, or null.
 * look: which of its fields are searched. A post is found through its text index, a document through its own.
 */
export function closeTo(text) {
  const L = currentLibrary(), near = closenessTo(text);
  return (d, look) => {
    const { post } = d, own = findable(L, post.id, 'text');
    const title = look.title && own ? near(meaningOf(post.title, post.lang)) : 0;
    const body = look.body && own ? longest(d.body.split('\n'), near) : { score: 0 };
    const files = !look.files ? [] : d.files.filter((f) => findable(L, f.id, 'text'))
      .map((f) => ({ f, ...longest(f.text.split('\n'), near) })).filter((x) => x.score >= CLOSE_ENOUGH);
    const notes = !look.notes || !own ? [] : d.notes.map((n) => ({ n, score: near(n.text) })).filter((x) => x.score >= CLOSE_ENOUGH);
    const score = Math.max(title, body.score * 0.95, ...files.map((x) => x.score * 0.9), ...notes.map((x) => x.score * 0.95));
    if (score < CLOSE_ENOUGH) return null;
    return {
      score, similar: true, matched: [], titleRanges: [], image: null,
      snippet: body.score * 0.95 > title && body.text ? { text: body.text, ranges: [] } : null,
      files: files.map(({ f, text: line }) => ({ id: f.id, name: f.name, kind: f.kind, ranges: [], snippet: { text: line, ranges: [] } })),
      notes: notes.map(({ n }) => ({ fileId: n.fileId, name: n.name, kind: n.kind, snippet: { text: n.text, ranges: [] } })),
    };
  };
}
/** Posts whose meaning is close to the words, the closest first, without those that have the words themselves. → { posts, total } */
export async function searchByMeaning(text, domains, onStage) {
  await think('text', onStage);
  const L = currentLibrary(), close = closeTo(text), fieldsOf = fieldsIn(domains), exact = new Set(search(text, domains).ids);
  const hits = searchDocs(L).filter((d) => !exact.has(d.post.id)).map((d) => ({ postId: d.post.id, hit: close(d, fieldsOf(d.post)) })).filter((x) => x.hit);
  hits.sort((a, b) => b.hit.score - a.hit.score || hashString(a.postId) - hashString(b.postId));
  return { posts: hits.slice(0, SIMILAR).map(({ postId, hit: { score, ...h } }) => ({ postId, ...h, ...postOf(L, postId) })), total: hits.length };
}

/** → (post, { title, notes: [text] }) => is it close in meaning to the words? What is asked about is found through the text index of the post. */
export function meansTheSame(text) {
  const L = currentLibrary();
  if (!working('text')) return null;
  const near = closenessTo(text), titles = new Map();
  return (post, { title, notes }) => {
    if (!titles.has(post.id)) titles.set(post.id, findable(L, post.id, 'text') ? near(meaningOf(post.title, post.lang)) : null);
    const own = titles.get(post.id);
    return own != null && ((title && own >= CLOSE_ENOUGH) || notes.some((n) => near(n) >= CLOSE_ENOUGH));
  };
}

const seen = (L, f) => indexKindOf(f.ext) === 'image' && f.url && L.postsById.has(f.postId) && findable(L, f.id, 'image');
function imagesOf(L, files) {
  return files.slice(0, SIMILAR).map((f) => { const { post, author } = postOf(L, f.postId); return { id: f.id, url: f.url, name: `${f.name}.${f.ext}`, cover: f.resource === 'cover', post: { id: post.id, title: post.title }, author }; });
}
const byScore = (a, b) => b.score - a.score || hashString(a.f.id) - hashString(b.f.id);
/** → (file) => how well it shows what the words say; 0 for one that does not, or that is not in the image index */
export function showing(text) {
  const L = currentLibrary(), fits = describedBy(text);
  return (f) => { const score = seen(L, f) ? fits(f) : 0; return score >= CLOSE_ENOUGH ? score : 0; };
}
/** Pictures that show what the words say, each of them once. → { images } */
export async function searchForImages(text, onStage) {
  await think('image', onStage);
  const L = currentLibrary(), fits = showing(text), there = new Set();
  const scored = L.files.map((f) => ({ f, score: fits(f) })).filter((x) => x.score).sort(byScore);
  return { images: imagesOf(L, scored.map((x) => x.f).filter((f) => !there.has(f.url) && there.add(f.url))) };
}
/** Those of the files that look like the picture at `url`, the most alike first. → { searched (pictures looked at), files } */
export async function alikeTo(url, files) {
  const L = currentLibrary(), like = await likenessTo(url);
  const pictures = files.filter((f) => seen(L, f));
  const scored = like ? await Promise.all(pictures.map(async (f) => ({ f, score: await like(f) }))) : [];
  return { searched: pictures.length, files: scored.filter((x) => x.score > 0.45).sort(byScore).map((x) => x.f) };
}
/** Pictures that look like the one at `url`. scope: { platforms, authors }; both empty means the whole library. */
export async function searchByImage(url, { platforms, authors }, onStage) {
  await think('image', onStage);
  const L = currentLibrary(), scoped = platforms.length || authors.length;
  const { searched, files } = await alikeTo(url, L.files.filter((f) => {
    const p = L.postsById.get(f.postId);
    return p && (!scoped || platforms.includes(p.platformId) || authors.includes(p.authorId));
  }));
  return { searched, images: imagesOf(L, files) };
}
