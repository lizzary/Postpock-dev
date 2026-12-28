// Public data layer consumed by the React bridge.
import { keyActions } from './keys.js';
import { library } from './library.js';
import { stars } from './favorites.js';
import { favoriteSearch } from './search.js';

export { events } from './events.js';
export { startup, initialize, prepareSession } from './startup.js';
export { access, settings, folders } from './access.js';
export { library, views, homeView } from './library.js';
export { importImage, importFile, releaseImage } from './uploads.js';
export { media, multimediaView } from './media.js';
export { connections } from './connections.js';
export { sync } from './sync.js';
export { exporter } from './exporter.js';
export { tasks } from './tasks.js';
export { indexing } from './indexing.js';
export { backup } from './backup.js';
export { stats } from './stats.js';
export { search } from './search.js';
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

export const favorites = { ...stars, search: favoriteSearch };
