// The bridge: React hooks and actions over the data layer. UI components import from here and nowhere else.
import { useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react';
import * as api from '../data/api/index.js';
import { useQuery, useSuspenseQuery, useDebounced, useSteady, preloadQuery, preloadSuspense, releaseSuspense, renewSuspense, replaceSuspense, startSuspense } from './query.js';
import { loadMedia, saveNotes, useMediaItems } from './media.js';

export { useMediaItems };
export { clearFailedPages } from './query.js';
export { findTitles } from '../data/api/posts.js';
export { PENS } from '../data/api/media.js';
export { hasPreview, previewUrl } from '../data/api/files.js';
export const onDataEvent = api.events.subscribe;
export const useStartup = () => useLive(api.startup);
export const initialize = api.initialize;
export { useFavoritesSearch, useSearch } from './search.js';
export const FILE_KINDS = api.FILE_KINDS;
export const kindOfExt = api.kindOfExt;
export const NOTE_LIMITS = api.NOTE_LIMITS;
export const { FAVORITE_KINDS, favoriteKind, nameOf } = api;
export { useUseClock } from './useClock.js';

// ------------------------------------------------------------------ library
// An in-flight refresh may still contain the order from before a drag.
// Only reads started after the edit can supersede its optimistic result.
let orderVersion = 0;
const orderedPage = (load) => async () => ({ orderVersion, ...await load() });
export function usePageOrder(version, saved = null) {
  const [edit, setEdit] = useState(null);
  return [edit?.version > version ? edit.value : saved, (value) => setEdit({ value, version: ++orderVersion })];
}

// Page data suspends (see useSuspenseQuery); smaller pieces load in place.
const PAGE_DATA = {
  home: () => ['home', orderedPage(api.library.home), ['library', 'connectionChange']],
  author: (id) => [`author:${id}`, () => api.library.author(id), ['library', 'connectionChange', 'postLists']],
  view: (authorId) => [`view:${authorId}`, () => api.views.get(authorId), []],
  posts: (authorId, { page, pageSize, sort, whole }) => [`posts:${authorId}:${page}:${pageSize}:${sort}:${whole}`, () => api.library.posts(authorId, { page, pageSize, sort, whole }), ['library', 'postLists']],
  post: (id) => [`post:${id}`, () => api.library.post(id), ['library', 'postLists']],
  stats: () => ['stats', api.stats.overview, ['stats']],
  favorites: () => ['favorites', orderedPage(api.favorites.all), ['favorites', 'library']],
  /** first(found, view): the files that are shown first; they are read along, so that the wall is there as a whole */
  multimedia: (query, scope, first) => [`multimedia:${scope}:${JSON.stringify(query)}`, async () => {
    const [found, view] = await Promise.all([api.media.find(query), api.multimediaView.get(scope), preloadQuery(...PLATFORMS), preloadQuery(...AUTHORS)]);
    if (first) await loadMedia(first(found, view));
    return { found, view };
  }, query.unindexed || query.like ? ['library', 'index'] : ['library']],
};
const PLATFORMS = ['platforms', api.library.platforms, ['library', 'connectionChange']], AUTHORS = ['authors', api.library.authors, ['library']];
export const PAGE_SIZES = api.PAGE_SIZES;
/** What there is to read for a page of an author's posts, the way they are shown (see useAuthorView): the query for usePosts. */
export const postsOn = (page, { pageSize, sort, crop }) => ({ page, pageSize, sort, whole: !crop });
export const useHome = () => useSuspenseQuery(...PAGE_DATA.home());
export const useAuthor = (id) => { startSuspense(...PAGE_DATA.view(id)); return useSuspenseQuery(...PAGE_DATA.author(id)); };
export const usePosts = (authorId, query) => useSuspenseQuery(...PAGE_DATA.posts(authorId, query));
export const usePost = (id) => useSuspenseQuery(...PAGE_DATA.post(id));
export const useStats = () => useSuspenseQuery(...PAGE_DATA.stats());
/** { items, view }, see api.favorites.all */
export const useFavorites = () => useSuspenseQuery(...PAGE_DATA.favorites());
/** On a sort change only the IDs are needed. Keep the current wall while they load. */
export function useFavoriteOrder(sort) {
  const { data } = useQuery(sort ? 'favorite-order:' + sort : null, () => api.favorites.order(sort), ['favorites', 'library'], { retain: false });
  return sort ? data : null;
}
/**
 * What the multimedia page finds for a query, and how it is set: { found (see api.media.find), view, … }. For what is close
 * in meaning a model takes its time, so what has the words is there before it. done: that was all · failed: the rest could
 * not be found
 */
export function useMultimedia({ fuzzy, ...words }, scope, first) {
  const all = fuzzy ? [`multimedia-all:${JSON.stringify(words)}`, () => api.media.find({ ...words, fuzzy }), ['library', 'index']] : [null];
  if (fuzzy) preloadQuery(...all);                       // at the same time as the words, not after them
  const { found, view } = useSuspenseQuery(...PAGE_DATA.multimedia(words, scope, first));
  const { data, settled, error } = useQuery(...all);
  return { found: useSteady(settled && !error ? data : found), done: !fuzzy || settled || !!error, failed: !!error, view };
}
export const preloadMultimedia = (...asked) => preloadSuspense(...PAGE_DATA.multimedia(...asked));
/** Load a page's data before it is shown, so that it opens whole (the first page of a visit, or after signing in). */
export const preloadPage = async ({ name, id, ...scope }) => {
  await api.prepareSession();
  if (api.access.getSnapshot().locked || api.access.getSnapshot().databaseProblem) return;
  if (name === 'multimedia') {
    await preloadQuery(...PLATFORMS);
    return;
  }
  return Promise.all([
    preloadSuspense(...PAGE_DATA[name](id)),
    name === 'author' && preloadSuspense(...PAGE_DATA.view(id)).then((view) => view && preloadSuspense(...PAGE_DATA.posts(id, postsOn(1, view)))),
    name === 'stats' && prepareSpace(scope),
  ]);
};
export const usePlatforms = () => useQuery(...PLATFORMS);
export const useAuthorList = () => useQuery(...AUTHORS);
/** What goes when an author ([{ authorId }]) or a platform ([{ platformId, databaseId }], one for each database that has it) is deleted, see api.library.wouldDelete. */
export const useWouldDelete = (parts) => useQuery(parts && `would-delete:${JSON.stringify(parts)}`, async () => (await Promise.all(parts.map(api.library.wouldDelete))).filter(Boolean), ['library', 'snapshots', 'connectionChange', 'postLists']);
/** Some covers from the posts of a few authors: [{ id, url }] */
export const useCoversOf = (authorIds, limit) => useQuery(authorIds.length ? `covers-of:${limit}:${authorIds.join(',')}` : null, () => api.library.coversOf(authorIds, limit), ['library']);
/** One post by its id, for showing where a link leads. `data` is null when there is no such post. */
export const useFoundPost = (id) => useQuery(id ? `found-post:${id}` : null, () => api.library.post(id), ['library']);

export const libraryActions = {
  recordView: api.library.recordView,
  randomPost: api.library.randomPost,
  sampleCovers: api.library.sampleCovers,
  createAuthor: api.library.createAuthor,
  updateAuthor: api.library.updateAuthor,
  createPlatform: api.library.createPlatform,
  updatePlatform: api.library.updatePlatform,
  findPost: api.library.post,
  findAuthor: api.library.author,
  createPost: api.library.createPost,
  /** A file edit is accepted as a task. For an immediate save, replace the visible revision. */
  updatePost: async (id, patch) => {
    const post = await api.library.updatePost(id, patch);
    const [key, , topics] = PAGE_DATA.post(id);
    if (post && !post.taskId) replaceSuspense(key, topics, post);
    return post;
  },
  setPlatformOrder: api.library.setPlatformOrder,
  postIds: api.library.postIds,
  /** Have a page of posts at hand before it is shown. → whether it could be read. What is then not shown after all has to be released. */
  readPosts: async (authorId, query) => {
    const [key, load, topics] = PAGE_DATA.posts(authorId, query), found = await preloadSuspense(key, load, topics);
    if (!found) releaseSuspense(key, topics);
    return !!found;
  },
  releasePosts: (authorId, query) => { const [key, , topics] = PAGE_DATA.posts(authorId, query); releaseSuspense(key, topics); },
  deletePosts: api.library.deletePosts,
  /** Their pages still say that there is no such post. That is put right first, so that one can go back to them at once. */
  restorePosts: async (tokens) => {
    const ids = await api.library.restorePosts(tokens);
    await Promise.all(ids.map((id) => { const [key, , topics] = PAGE_DATA.post(id); return renewSuspense(key, topics); }));
    return ids;
  },
  deleteAuthor: api.library.deleteAuthor,
  deletePlatform: api.library.deletePlatform,
  saveHomeView: api.homeView.save,
  importImage: api.importImage,
  releaseImage: api.releaseImage,
  importFile: api.importFile,
};

/**
 * How the posts of one author are shown (see data/domain/authorView.js), updated optimistically: the UI changes at once, the
 * save is fire-and-forget, and the stored value is only read again the next time the page loads.
 */
export function useAuthorView(authorId) {
  const saved = useSuspenseQuery(...PAGE_DATA.view(authorId));
  const [own, setOwn] = useState(null);
  const view = own ?? saved;
  const current = useRef(view);
  current.current = view;
  const update = useCallback((patch) => {
    const next = { ...current.current, ...patch };
    current.current = next;
    setOwn(next);
    api.views.save(authorId, next);
  }, [authorId]);
  return [view, update];
}

// ------------------------------------------------------------------ media
/** The media of a post, in its order: { ids, … }, for turning over in the lightbox. `data` is undefined until it is read. */
export const usePostMedia = (postId) => useQuery(`post-media:${postId}`, () => api.media.find({ postId }), ['library']);
/** How much there is in a scope ({ platforms, authors }): { image, video, audio, authors }. */
export const useMediaCounts = (scope) => useQuery(scope && `media-counts:${JSON.stringify(scope)}`, async () => (await api.media.find(scope)).counts, ['library']);
/** A few pictures from a scope, others for every seed. */
export const useMediaPicks = (scope, count, seed) => useQuery(`media-picks:${JSON.stringify(scope)}:${count}:${seed}`, () => api.media.pick(scope, { count, seed }), ['library']);
export const mediaActions = {
  load: loadMedia, saveNotes, saveView: api.multimediaView.save, download: api.media.download, submitIndex: api.media.submitIndex,
};

// ------------------------------------------------------------------ the databases that are open together
/** { list, primary, several, problem }, each { id, path, name, slot, primary, available, problem, free }. The primary one comes first. */
export const useDatabases = () => useLive(api.databases);
/** The database somebody or something is in, while there are several to tell apart. Otherwise undefined: then it goes without saying. */
export const useDatabaseOf = (id) => useSyncExternalStore(api.databases.subscribe, () => {
  const { several, list } = api.databases.getSnapshot();
  return several ? list.find((l) => l.id === id) : undefined;
});
/** Map(id → { authors, posts, bytes, faces }), see api.library.contents. */
export const useDatabaseContents = (open) => useQuery(open ? 'database-contents' : null, api.library.contents, ['library'], { retain: false });
// What was just changed on a page is still meant for the database that is the primary one now.
const afterSaving = (action) => async (...args) => {
  await Promise.all([api.settings.settled(), api.viewsSaved()]);
  return action(...args);
};
/** Each resolves to { ok, error }: why a folder cannot be used is said where it was chosen. */
export const storageActions = {
  open: afterSaving(api.databases.open),
  promote: afterSaving(api.databases.promote),
  copySettings: afterSaving(api.databases.copySettings),
  mount: api.databases.mount,
  unmount: api.databases.unmount,
};

// ------------------------------------------------------------------ favorites
const onFavorites = () => api.favorites.getSnapshot().on;
/** Is this post or file among the favorites? Follows at once when that changes. */
export const useIsFavorite = (id) => useSyncExternalStore(api.favorites.subscribe, () => !!onFavorites()[id]);
/** All of them, as { [id]: true }. */
export const useFavoriteIds = () => useSyncExternalStore(api.favorites.subscribe, onFavorites);
export const favoriteActions = {
  is: (id) => !!onFavorites()[id],
  /** Shows at once everywhere; saved in the background. */
  set: (ids, on) => api.favorites.set(Object.fromEntries(ids.map((id) => [id, on]))),
  saveView: api.favorites.saveView,
};

// ------------------------------------------------------------------ live stores
const useLive = (store) => useSyncExternalStore(store.subscribe, store.getSnapshot);

export const useConnections = () => useLive(api.connections);
export const connectionActions = {
  startLogin: api.connections.startLogin,
  confirmLogin: api.connections.confirmLogin,
  cancelLogin: api.connections.cancelLogin,
  disconnect: api.connections.disconnect,
};

export const useTasks = () => useLive(api.tasks);
export const taskActions = { archive: api.tasks.archive, clearHistory: api.tasks.clearHistory, cancel: api.tasks.cancel };

export const useSettings = () => useLive(api.settings);
export const settingsActions = { update: api.settings.update };
export const folderActions = { roots: api.folders.roots, list: api.folders.list, create: api.folders.create };

// ------------------------------------------------------------------ indexing
export const useIndexing = () => useLive(api.indexing);
/** Is anything being indexed, or waiting for its turn? */
export const useIsIndexing = () => useSyncExternalStore(api.tasks.subscribe, () => api.tasks.getSnapshot().some((x) => x.type === 'index' && (x.state === 'running' || x.state === 'queued')));
/** Every post and file with its status. Reads the whole library, so only the index page asks for it. */
export function useIndexMap(open) {
  useEffect(() => open ? api.indexing.releaseMap : undefined, [open]);
  return useQuery(open ? 'index-map' : null, api.indexing.map, ['indexStatus'], { retain: false });
}
export const useAuthorIndex = (id) => useQuery(id ? `author-index:${id}` : null, () => api.indexing.author(id), ['indexStatus'], { retain: false });
export const useIndexFiles = (postId) => useQuery(`index-files:${postId}`, () => api.indexing.files(postId), ['indexStatus'], { retain: false });
export const indexActions = {
  submit: api.indexing.submit,
  updateSettings: api.indexing.updateSettings,
  dismissReminder: api.indexing.dismissReminder,
  muteReminders: api.indexing.muteReminders,
  downloadModel: api.indexing.downloadModel,
  redownloadModel: api.indexing.redownloadModel,
  cancelDownload: api.indexing.cancelDownload,
  chooseModel: api.indexing.chooseModel,
  changeModelFolder: api.indexing.changeModelFolder,
  leftToDo: api.indexing.leftToDo,
  deleteModel: api.indexing.deleteModel,
  checkGpu: api.indexing.checkGpu,
  installGpuComponents: api.indexing.installGpuComponents,
  cancelGpuComponents: api.indexing.cancelGpuComponents,
  reinstallGpuComponents: api.indexing.reinstallGpuComponents,
  deleteGpuComponents: api.indexing.deleteGpuComponents,
  setGpu: api.indexing.setGpu,
};

// ------------------------------------------------------------------ statistics
const spaceQuery = (scope) => [`space:${scope.platformId ?? ''}:${scope.authorId ?? ''}`, () => api.stats.space(scope), ['stats']];
export const useSettingsStorage = () => useQuery('settings-storage', api.stats.overview, ['stats']);
/** The snapshots of all databases together. troubles: those that cannot be read */
export const useSettingsBackup = () => useQuery('settings-backup', api.settings.backup, ['snapshots']);
/** What takes up the room in a scope. `data` stays that of the scope before until the new one is here. */
export function useSpace(scope) { const query = useQuery(...spaceQuery(scope)); return { ...query, data: useSteady(query.data) }; }
/** Read a scope ahead, when it looks as if it is going to be opened. */
export const prepareSpace = (scope) => preloadQuery(...spaceQuery(scope));
export const useLargestFiles = (query) => useQuery(`largest-files:${JSON.stringify(query)}`, () => api.stats.files(query), ['stats'], { retain: false });
export const usePostFiles = (id) => useQuery(`stats-post-files:${id}`, () => api.stats.postFiles(id), ['library'], { retain: false });
export const useSavedOn = (day) => useQuery(day ? `saved-on:${day}` : null, () => api.stats.day(day), ['stats']);

// ------------------------------------------------------------------ access: sign-in, server mode, MCP, first run
export const useAccess = () => useLive(api.access);
export const accessActions = {
  login: api.access.login,
  lock: api.access.lock,
  setPassword: api.access.setPassword,
  disablePassword: api.access.disablePassword,
  setServer: api.access.setServer,
  setMcp: api.access.setMcp,
  completeSetup: api.access.completeSetup,
};

// ------------------------------------------------------------------ MCP keys
/** What a key may do and what it reaches, see data/domain/mcpKey.js. */
export const { mcpKey } = api;
export const useMcpKeys = (open = true) => useQuery(open ? 'mcp-keys' : null, api.mcp.keys, ['mcpKeys', 'library'], { retain: false });
export const useAuthorDirectory = (open) => useQuery(open ? 'author-directory' : null, api.mcp.directory, ['library'], { retain: false });
export const mcpActions = { create: api.mcp.create, update: api.mcp.update, remove: api.mcp.remove, regenerate: api.mcp.regenerate };
export const mcpClientConfig = api.mcp.clientConfig;

// ------------------------------------------------------------------ snapshots (data security)
/** trouble: what is the matter with the snapshots, so that they cannot be read. See snapshotTrouble in data/domain/snapshots.js. It is not announced, but left to whoever asks. */
const withTrouble = (query) => ({ ...query, trouble: api.snapshotTrouble(query.error) });
// Every database has a history of its own. databaseId: undefined when there is only one
export const useBackup = (open, databaseId) => withTrouble(useQuery(open ? `backup:${databaseId ?? ''}` : null, () => api.backup.overview(databaseId), ['snapshots'], { retain: false }));
export const useBackupChanges = (id, databaseId) => withTrouble(useQuery(id ? `backup-changes:${databaseId ?? ''}:${id}` : null, () => api.backup.changes(id, databaseId), ['snapshots'], { retain: false }));
export const backupActions = {
  defaultDirectory: api.backup.defaultDirectory,
  create: api.backup.create,
  load: api.backup.load,
  remove: api.backup.remove,
  restore: api.backup.restore,
  exportTo: api.backup.exportTo,
  inspect: api.backup.inspect,
  importFrom: api.backup.importFrom,
};

// ------------------------------------------------------------------ sync
export const useSyncScope = (open) => useQuery(open ? 'sync-scope' : null, api.sync.scope, ['library', 'connectionChange', 'postLists'], { retain: false });
/** What the authors have posted, as far as their lists have been fetched: [{ authorId, fetchedAt, items }] */
export function usePostLists(authorIds) {
  const key = authorIds.length ? `post-lists:${[...authorIds].sort().join(',')}` : null;
  const query = useQuery(key, () => api.sync.lists(authorIds), ['postLists', 'library'], { retain: false });
  useEffect(() => api.sync.acknowledge(query.data), [query.data]);
  return query;
}
export const usePendingIgnores = () => useLive(api.sync.pending);
export const { LIST_RANGES, daysOf, isWithin } = api;
export const syncActions = {
  refreshAuthors: api.sync.refreshAuthors, addAuthors: api.sync.addAuthors, fetchLists: api.sync.fetchLists, save: api.sync.save, fetchUpdates: api.sync.fetchUpdates, ignore: api.sync.ignore,
};

// ------------------------------------------------------------------ new versions of saved posts, which wait to be confirmed
/** All that wait: [{ id, postId, title, difference, … }], without those that have just been decided against. */
export function useUpdates(open = true) {
  const query = useQuery(open ? 'updates' : null, api.updates.list, ['postLists', 'library'], { retain: false });
  const declined = useLive(api.updates.declined);
  const data = useMemo(() => query.data?.filter((u) => !declined.has(u.id)), [query.data, declined]);
  return { ...query, data };
}
/** One of them, with both versions of the post and what differs between them: { …, before, after, keys, title, subtitle, spacing, rows }, see diffPosts. */
export function useUpdate(update) {
  const query = useQuery(update ? `update:${update.id}:${update.revision}` : null, () => api.updates.detail(update.postId));
  const kept = useRef(null);                       // fetched once more, it is there until the new one is
  if (query.settled) kept.current = query.data;
  const detail = kept.current;
  const diff = useMemo(() => detail && api.diffPosts(detail.before, detail.after), [detail]);
  return { ...query, data: detail && { ...detail, ...diff } };
}
export const updateActions = { apply: api.updates.apply, decline: api.updates.decline };

// ------------------------------------------------------------------ export
function useExportOptions(scope, authorIds) {
  const { language } = useSettings();
  const ids = useDebounced(authorIds, 120);
  const key = authorIds && ids && `export-options:${language}:${scope}:${ids.join(',')}`;
  const query = useQuery(key, () => api.exporter.options({ scope, authorIds: ids, language }), ['library', 'settings'], { retain: false });
  return { ...query, ready: ids === authorIds && query.settled && !query.loading && !query.error };
}
function useDayPosts(authorIds, day) {
  const key = day && authorIds.length ? `day-posts:${day}:${authorIds.join(',')}` : null;
  return useQuery(key, () => api.exporter.dayPosts({ authorIds, day }), ['library'], { retain: false });
}
function useExportPreview(config) {
  const { language } = useSettings();
  const key = config && `export-preview:${language}:${JSON.stringify(config)}`;
  const debounced = useDebounced(key, 160);
  // A preview tree can be large. Don't retain one for each keystroke, or
  // allow submission while the controls and the fetched plan disagree.
  const query = useQuery(key === debounced ? key : null, () => api.exporter.preview(config), ['library', 'settings'], { retain: false });
  const loading = key !== debounced || query.loading;
  return { loading, error: query.error, data: query.settled && !loading && !query.error ? query.data : null };
}
export function useExportPlan(scope, config) {
  const { data: platforms } = usePlatforms();
  const { data: options, ready } = useExportOptions(scope, config?.authorIds);
  const dates = config?.dates;
  const single = dates?.mode === 'range' && dates.from === dates.to ? dates.from : null;
  const day = useDayPosts(config?.authorIds, single);
  const authors = new Map(options?.authors.map((a) => [a.id, a]));
  const platformId = authors.get(config?.authorIds[0])?.platformId;
  const platform = platforms?.find((p) => p.id === platformId)?.name;
  const posts = day.settled && day.data.map((p) => ({ ...p, author: authors.get(p.authorId) }));
  // Deleted posts can outlive their last saved selection. An empty selection
  // must remain empty, since omitting the filter would export the whole day.
  const chosen = config?.dayPosts && posts ? new Set(config.dayPosts) : null;
  const dayPosts = chosen ? posts.filter((p) => chosen.has(p.id)).map((p) => p.id) : null;
  const localErrors = config ? api.exporter.validate(config) : [];
  const valid = ready && config?.authorIds.length && !localErrors.length && (!single || (posts && !day.loading && !day.error));
  const preview = useExportPreview(valid ? { ...config, dayPosts } : null);
  return {
    options, platforms, keys: options && config && { ...options.keys[config.mode], platform },
    posts, dayPosts, loadingDay: !!single && day.loading && !posts,
    plan: preview.data?.request ? preview.data : null, planning: preview.loading,
    problems: preview.data?.errors ?? localErrors, error: preview.error,
  };
}
export const useLastExportConfig = (scope) => useQuery(scope && `export-last:${scope}`, () => api.exporter.lastConfig(scope), [], { retain: false });
export const exportActions = {
  start: api.exporter.start,
  archive: api.exporter.archive,
  saveConfig: api.exporter.saveConfig,
  filterText: api.exporter.filterText,
};

// ------------------------------------------------------------------ import
export const importActions = { find: api.importing.find, start: api.importing.start, failures: api.importing.failures };

/** Re-run an effect whenever the data layer announces a topic (e.g. to reset state after a database switch). */
export function useDataEvent(topic, fn) {
  const ref = useRef(fn);
  ref.current = fn;
  useEffect(() => api.events.subscribe((t, data) => { if (t === topic) ref.current(data); }), [topic]);
}
