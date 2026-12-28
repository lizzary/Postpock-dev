import { favoriteActions, useIsFavorite } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { Icon } from '../../icons/Icon.jsx';
import { IconButton } from '../../components/controls.jsx';
import { give } from './toss.js';
import s from './Star.module.css';

/**
 * The star of a post or a file: pressed, that is among the favorites, and pressed again it is not. There is nothing to be seen of it
 * until what it belongs to is pointed at (that needs data-keeps), except a small star of gold on what is a favorite.
 * still: it is only that, and cannot be pressed
 */
export function Star({ id, still, className = '', ...rest }) {
  const t = useT();
  const on = useIsFavorite(id), label = t(on ? 'favorites.remove' : 'favorites.add');
  if (still) return on && <span className={`${s.star} ${className}`} data-star="" data-still=""><Icon name="star-on" size={17} label={t('favorites.title')} /></span>;
  return (
    <button type="button" className={`${s.star} ${className}`} data-star="" aria-pressed={on} aria-label={label} title={label} onPointerDown={(e) => e.stopPropagation()} {...press(id, on)} {...rest}>
      <Icon name={on ? 'star-on' : 'star'} size={17} />
    </button>
  );
}

/** The same as a button among others. keys: the key that does it too · the rest goes to the button */
export function StarButton({ id, keys, className = '', ...rest }) {
  const t = useT();
  const on = useIsFavorite(id);
  return <IconButton icon={on ? 'star-on' : 'star'} label={`${t(on ? 'favorites.remove' : 'favorites.add')}${keys ? ` (${keys})` : ''}`} aria-pressed={on} data-star="" className={`${s.button} ${className}`} {...press(id, on)} {...rest} />;
}
const press = (id, on) => ({ onClick: (e) => { e.preventDefault(); e.stopPropagation(); favoriteActions.set([id], !on); if (!on) give(e.currentTarget); } });
