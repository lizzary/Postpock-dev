// Public data layer consumed by the React bridge.
import { keyActions } from './keys.js';
import { library } from './library.js';
import { stars } from './favorites.js';
import { indexSettings } from './indexSettings.js';
import { request } from './http.js';
import { stripIllegal, validateTemplate } from '../domain/filename.js';

export { events } from './events.js';
export { startup, initialize, prepareSession } from './startup.js';
export { access, settings, folders } from './access.js';
export { library, views, homeView } from './library.js';
export { importImage, importFile, releaseImage } from './uploads.js';
export { media, multimediaView } from './media.js';
export { connections } from './connections.js';
export { tasks } from './tasks.js';
export { FILE_KINDS, kindOfExt } from '../domain/fileKinds.js';
export { reminderStep } from '../domain/indexing.js';
export { IDLE_AFTER } from '../domain/stats.js';
export { NOTE_LIMITS, mediaKindOf } from '../domain/media.js';
export { sortAuthors, sortFavorites } from '../domain/order.js';
export { FAVORITE_KINDS, favoriteKind, nameOf } from '../domain/favorites.js';

export const mcp = {
  ...keyActions,
  async directory() {
    const [platforms, authors] = await Promise.all([library.platforms(), library.authors()]);
    return { platforms, authors };
  },
};

// Only load the remaining demo screens when opened. They never populate the
// session, stores, tasks or caches of the real library.
const remaining = () => import('../mock/remaining.js');
const later = (area, names) => Object.fromEntries(names.map((name) => [name, async (...args) => (await remaining())[area][name](...args)]));
const searchIn = (area) => ({
  run(query, tell) {
    let stopped = false, stop;
    remaining().then((api) => { if (!stopped) stop = api[area].run(query, tell); });
    return () => { stopped = true; stop?.(); };
  },
});
export const search = searchIn('search');
export const favorites = { ...stars, search: searchIn('favoriteSearch') };
export const indexing = { ...indexSettings, ...later('indexing', ['map', 'covers', 'files', 'submit']) };
export const backup = later('backup', ['overview', 'changes', 'create', 'load', 'remove', 'restore', 'exportTo', 'inspect', 'importFrom']);
export const sync = later('sync', ['scope', 'refreshAuthors', 'checklists', 'checkStatus', 'ignore', 'submit']);
export const stats = {
  ...later('stats', ['overview', 'day', 'space', 'files']),
  addUse: (seconds) => request('/stats/usage', { method: 'POST', body: { seconds }, quiet: true }).catch(() => {}),
};
export const exporter = {
  ...later('exporter', ['options', 'dayPosts', 'preview', 'start', 'archive', 'lastConfig', 'saveConfig']),
  filterText: stripIllegal,
  validate: validateTemplate,
};
