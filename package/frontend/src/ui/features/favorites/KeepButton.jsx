import { useFavoriteIds } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { Button } from '../../components/controls.jsx';
import { useKeeping } from './useKeeping.js';

/** For the bar of what is chosen: adds all of it to the favorites, or when it is there already takes it out. ids: a Set · onDone(): it is done */
export function KeepButton({ ids, onDone }) {
  const t = useT();
  const kept = useFavoriteIds(), keep = useKeeping();
  const all = [...ids], on = all.length > 0 && all.every((id) => kept[id]);
  return <Button variant="ghost" size="sm" icon={on ? 'star-on' : 'star'} onClick={() => { keep(all, !on); onDone(); }}>{t(on ? 'favorites.remove' : 'favorites.add')}</Button>;
}
