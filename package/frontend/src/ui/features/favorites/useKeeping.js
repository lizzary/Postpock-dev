import { favoriteActions } from '../../../bridge/index.js';
import { currentRoute, navigate, paths } from '../../../app/router.jsx';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { toast, undoToast } from '../../components/feedback.jsx';
import { toss } from './toss.js';

/**
 * → (ids: of posts and files, on: add them, or take them out, from: { x, y }, where that was pressed)
 * For where no star is pressed that shows it by itself. What is added goes to the bookmark in the top bar, or if that cannot be seen a
 * message says so; what is taken out can be put back for a while.
 */
export function useKeeping() {
  const t = useT();
  const fmt = useFormat();
  return (ids, on, from) => {
    const changed = ids.filter((id) => favoriteActions.is(id) !== on), n = fmt.number(changed.length);
    if (!changed.length) return;
    favoriteActions.set(changed, on);
    const says = (what) => (changed.length > 1 ? t(`favorites.${what}N`, { n }) : t(`favorites.${what}`));
    if (!on) undoToast(says('removed'), { icon: 'star', label: t('common.undo'), onUndo: () => favoriteActions.set(changed, true) });
    else if (!from || !toss(from)) toast(says('added'), { tone: 'ok', icon: 'star-on', action: currentRoute().name === 'favorites' ? undefined : { label: t('connections.show'), onClick: () => navigate(paths.favorites(), { to: 'top' }) } });
  };
}
