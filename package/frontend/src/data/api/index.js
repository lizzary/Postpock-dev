// Public data layer consumed by the React bridge.
import { keyActions } from './keys.js';
import { library } from './library.js';
import { stars } from './favorites.js';
import { favoriteSearch } from './search.js';

export { events } from './events.js';
export { startup, initialize, prepareSession } from './startup.js';
export { access, settings, folders } from './access.js';
export { databases } from './databases.js';
export { library, views, homeView, viewsSaved } from './library.js';
export { importImage, importFile, releaseImage } from './uploads.js';
export { media, multimediaView } from './media.js';
export { connections } from './connections.js';
export { sync } from './sync.js';
export { updates } from './updates.js';
export { exporter } from './exporter.js';
export { importing } from './importing.js';
export { tasks } from './tasks.js';
export { indexing } from './indexing.js';
export { backup } from './backup.js';
export { stats } from './stats.js';
export { search, mediaSearch } from './search.js';
export { PAGE_SIZES } from '../domain/authorView.js';
export { MEDIA_PAGE_SIZES } from '../domain/mediaView.js';
export { LIST_RANGES, daysOf, isWithin } from '../domain/listRange.js';
export { diffPosts } from '../domain/postDiff.js';
export { FILE_KINDS, kindOfExt } from '../domain/fileKinds.js';
export { NOTE_LIMITS } from '../domain/media.js';
export * as mcpKey from '../domain/mcpKey.js';
export { snapshotTrouble } from '../domain/snapshots.js';
export { FAVORITE_KINDS, favoriteKind, nameOf } from '../domain/favorites.js';

export const mcp = {
  ...keyActions,
  async directory() {
    const [platforms, authors] = await Promise.all([library.platforms(), library.authors()]);
    return { platforms, authors };
  },
};

export const favorites = { ...stars, search: favoriteSearch };
