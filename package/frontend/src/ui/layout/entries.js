import { navigate, paths } from '../../app/router.jsx';
import { useOverlays } from '../../app/shell.jsx';
import { bringKeyboard } from '../lib/keyboard.js';

/** What the entries of the bars do. They begin with what the page is about. meta: what it says about itself (see usePageMeta) */
export function useEntries(meta, route) {
  const { open } = useOverlays();
  const home = meta.scope === 'home';
  const scope = home ? { scope: 'home' } : { scope: 'author', authorId: meta.authorId, postId: meta.postId, postDay: meta.postDay };
  return {
    search: () => { bringKeyboard(); open('search', { authorId: home ? null : meta.authorId }); },
    sync: () => open('sync', scope),
    export: () => open('export', scope),
    index: () => open('index'),
    libraries: () => open('libraries'),
    settings: (section) => open('settings', typeof section === 'string' ? { section } : {}),
    multimedia: () => navigate(paths.multimedia(route.name === 'multimedia' ? {} : home ? { platformId: meta.platformId } : { authorId: meta.authorId }), { to: 'top' }),
    favorites: () => navigate(paths.favorites(), { to: 'top' }),
    stats: () => navigate(paths.stats(), { to: 'top' }),
  };
}
