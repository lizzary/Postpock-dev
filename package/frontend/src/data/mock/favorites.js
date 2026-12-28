// Favorites: posts and single files that somebody wants to have at hand. They are kept with the page settings of a database, by the
// id of the post or the file, and are there for as long as that is in the library: a post that is deleted takes them along,
// and brings them back when it is restored.
// Topic: 'favorites'
import { currentLibrary, emit, postOf, savePrefs, searchDocs } from './backend.js';
import { SAMPLE_FAVORITES } from './content.js';
import { alikeTo, closeTo, showing, think } from './indexing.js';
import { fileView, platformMap } from './media.js';
import { daysAgo } from './seed.js';
import { norm, lookInto, ranges } from '../domain/search.js';

const RETURNABLE = 10 * 60_000;    // for how long something that was taken out finds its old place and date again
const DEFAULT_VIEW = { sort: 'added-desc', order: [], size: null, titles: true };

/** Now, down to the millisecond: several can be added within the same second. */
function now() { const d = new Date(); return new Date(d - d.getTimezoneOffset() * 60_000).toISOString().slice(0, -1); }
/** Posts and files that come after the sample library get their ids anew with every page load: what an id stood for tells whether it still does. */
function nameplate(L, id) {
  const f = L.filesById.get(id), post = L.postsById.get(f ? f.postId : id);
  return post ? [post.remoteId, f?.name].filter(Boolean).join('/') : null;
}

/** { kept: { [id]: { at, of (see nameplate) } }, view }, and in memory `gone`: what was taken out a moment ago */
function state(L) {
  L.prefs.favorites ??= { kept: L.seeded ? sample(L) : {}, view: {} };
  L.goneFavorites ??= new Map();
  return L.prefs.favorites;
}
function sample(L) {
  return Object.fromEntries(SAMPLE_FAVORITES.map(({ author, post, kind, n, days }, i) => {
    const posts = L.postsByAuthor.get(`a_${author}`) ?? [], files = kind ? posts.flatMap((p) => (L.filesByPost.get(p.id) ?? []).filter((f) => f.resource === kind)) : [];
    const id = (kind ? files[n] : posts[post])?.id;
    return [id, { at: `${days ? daysAgo(days, 21, 59 - i) : daysAgo(0, Math.max(0, new Date().getHours() - 3), 0)}:00.000`, of: id && nameplate(L, id) }];
  }).filter(([id]) => id));
}
/** Those that are in the library right now: [{ id, at }] */
const present = (L) => Object.entries(state(L).kept).filter(([id, x]) => x.of === nameplate(L, id)).map(([id, x]) => ({ id, at: x.at }));

/** What a snapshot keeps of them, and what there is after it was loaded; one of the sample library has those that were there by then. */
export const favoritesOf = (L, until) => { const { kept } = state(L); return structuredClone(until ? Object.fromEntries(Object.entries(kept).filter(([, x]) => x.at <= until)) : kept); };
export function restoreFavorites(L, kept) { state(L).kept = structuredClone(kept ?? {}); savePrefs(L); emit('favorites'); }

// ------------------------------------------------------------------ reading
export const getFavorites = () => ({ on: Object.fromEntries(present(currentLibrary()).map(({ id }) => [id, true])) });
const viewOf = (L) => ({ ...DEFAULT_VIEW, ...state(L).view });

export function listFavorites() {
  const L = currentLibrary(), platforms = platformMap();
  const items = present(L).map(({ id, at }) => {
    const f = L.filesById.get(id), { post, author } = postOf(L, f ? f.postId : id), about = { id, addedAt: at, publishedAt: post.publishedAt };
    if (f) return { ...fileView(L, f, platforms), ...about, type: 'file' };
    const { name, color, icon } = platforms.get(post.platformId);
    return { ...about, type: 'post', title: post.title, subtitle: post.subtitle, cover: post.cover, counts: post.counts, size: L.filesByPost.get(id)?.reduce((sum, x) => sum + x.size, 0) ?? 0, post: { id, title: post.title }, author, platform: { id: post.platformId, name, color, icon } };
  });
  return { items, view: viewOf(L) };
}

// ------------------------------------------------------------------ changing
/** change: { [id of a post or file]: is it one } */
export function setFavorites(change) {
  const L = currentLibrary(), S = state(L), gone = L.goneFavorites, at = now();        // those that are added together stay in their order
  for (const [given, on] of Object.entries(change)) {
    // a cover only dresses its post: whoever wants to keep it means that
    const file = L.filesById.get(given), id = file?.resource === 'cover' ? file.postId : given, of = nameplate(L, id), here = S.kept[id]?.of === of;
    if (!of || here === on) continue;
    if (!on) { gone.set(id, { ...S.kept[id], until: Date.now() + RETURNABLE }); delete S.kept[id]; continue; }
    const before = gone.get(id), back = before?.of === of && Date.now() < before.until;
    gone.delete(id);
    if (!back) S.view.order = S.view.order?.filter((x) => x !== id);                // new again, whatever place it had long ago
    S.kept[id] = { at: back ? before.at : at, of };
  }
  savePrefs(L);
  emit('favorites');
  return { ok: true };
}
export function saveFavoritesView(view) { const L = currentLibrary(); state(L).view = { ...viewOf(L), ...view }; savePrefs(L); }

// ------------------------------------------------------------------ searching among them
/** What there is to look through of each: all of a post, and of a file only what belongs to it. pictures: those one can see in it */
function docsOf(L) {
  const posts = new Map(searchDocs(L).map((d) => [d.post.id, d]));
  return present(L).map(({ id }) => {
    const f = L.filesById.get(id), whole = posts.get(f ? f.postId : id), author = L.authorsById.get(whole.post.authorId).name;
    // who it is by is looked for together with the title
    const named = { ...whole, author, title: `${whole.title} ${author}`, nTitle: `${whole.nTitle} ${norm(author)}` };
    if (!f) return { id, doc: named, pictures: L.filesByPost.get(id) ?? [] };
    const body = whole.post.blocks.find((b) => b.fileId === id)?.caption ?? '', files = whole.files.filter((x) => x.id === id), imageNames = files.length ? [] : [`${f.name}.${f.ext}`, f.alt].filter(Boolean);
    return { id, doc: { ...named, body, nBody: norm(body), files, imageNames, nImages: norm(imageNames.join(' ')), notes: whole.notes.filter((n) => n.fileId === id) }, pictures: [f] };
  });
}
/** None chosen means all of them. */
const lookFor = (fields) => (Object.values(fields).some(Boolean) ? fields : { title: true, body: true, image: true, files: true, notes: true });
const byScore = (a, b) => b.score - a.score || a.id.localeCompare(b.id, undefined, { numeric: true });

export function searchWords(text, fields) {
  const q = norm(text.trim()), look = lookFor(fields);
  return { hits: docsOf(currentLibrary()).flatMap(({ id, doc }) => { const hit = lookInto(doc, q, look); return hit ? [{ id, ...hit, authorRanges: look.title ? ranges(norm(doc.author), q) : [] }] : []; }) };
}
export async function searchMeaning(text, fields, onStage) {
  await think('text', onStage);
  const close = closeTo(text), look = lookFor(fields), exact = new Set(searchWords(text, fields).hits.map((h) => h.id));
  const hits = docsOf(currentLibrary()).filter((x) => !exact.has(x.id)).flatMap(({ id, doc }) => { const hit = close(doc, look); return hit ? [{ id, ...hit }] : []; });
  return { hits: hits.sort(byScore).map(({ score, ...hit }) => hit) };
}
/** A post is as good as the best of its pictures. */
export async function searchScenes(text, onStage) {
  await think('image', onStage);
  const fits = showing(text);
  return { hits: docsOf(currentLibrary()).map(({ id, pictures }) => ({ id, score: Math.max(0, ...pictures.map(fits)) })).filter((x) => x.score).sort(byScore).map(({ id }) => ({ id })) };
}
export async function searchPicture(url, onStage) {
  await think('image', onStage);
  const of = new Map();                                    // picture → the favorites it is part of
  for (const { id, pictures } of docsOf(currentLibrary())) for (const f of pictures) of.set(f, [...(of.get(f) ?? []), id]);
  const { searched, files } = await alikeTo(url, [...of.keys()]);
  return { hits: [...new Set(files.flatMap((f) => of.get(f)))].map((id) => ({ id })), searched };
}
