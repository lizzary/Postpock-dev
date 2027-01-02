// What the search boxes are made of: the one for the whole library (SearchPalette.jsx) and the one in the multimedia page (SearchBox.jsx).
import { previewUrl } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { Icon } from '../../icons/Icon.jsx';
import { Tooltip } from '../../components/overlay.jsx';
import s from './parts.module.css';

/** Where words are looked for. fields: [[id, icon]] · chosen: { [id]: true }; with none chosen it is everywhere */
export function Fields({ fields, chosen, onToggle }) {
  const t = useT();
  return (
    <span className={s.fields} role="group" aria-label={t('search.domains')}>
      {fields.map(([id, icon]) => <button key={id} type="button" className={s.field} aria-pressed={!!chosen[id]} onClick={() => onToggle(id)}><Icon name={icon} size={14} />{t(`search.${id}`)}</button>)}
    </span>
  );
}

/**
 * The ways to search other than by the letters: by meaning, and with a picture. can: { text, image }, the index models that work. A way without
 * one can be pressed all the same, to be told why it is off.
 */
export function Ways({ can, fuzzy, onFuzzy, onPicture }) {
  const t = useT();
  return (
    <>
      <Tooltip label={t(can.text ? 'search.fuzzyTip' : 'search.fuzzyNeeds')}>
        <button type="button" className={s.way} aria-label={t('search.fuzzy')} aria-pressed={fuzzy} aria-disabled={!can.text} onClick={onFuzzy}><Icon name="fuzzy" size={17} /><span>{t('search.fuzzy')}</span></button>
      </Tooltip>
      <Tooltip label={t(can.image ? 'search.byImage' : 'search.imageNeeds')}>
        <button type="button" className={`${s.way} ${s.wayIcon}`} aria-label={t('search.byImage')} aria-disabled={!can.image} onClick={onPicture}><Icon name="image-search" size={19} /></button>
      </Tooltip>
    </>
  );
}

/** The picture that others are compared with, in front of the words. picture: { url, name } */
export function Brought({ picture, onClear }) {
  const t = useT();
  return (
    <span className={s.picture}>
      <img src={previewUrl(picture.url, 400)} alt={picture.name} draggable={false} />
      <button type="button" onClick={onClear} aria-label={t('search.removeImage')}><Icon name="close" size={11} stroke={2.4} /></button>
    </span>
  );
}
