import { useT } from '../../../i18n/index.jsx';
import { Icon } from '../../icons/Icon.jsx';
import s from './ZoomControl.module.css';

/** How large the picture is, for the hand: a line to pull along, and the way back to where all of it can be seen. Faint until it is used. */
export function ZoomControl({ zoom: { z, most, share, moved, zoomTo, reset } }) {
  const t = useT();
  const p = Math.log(z) / Math.log(most), says = `${Math.round(share * 100)}%`;
  return (
    <div className={s.zoom} data-moved={moved} data-own="">
      <button type="button" className={s.fit} disabled={!moved} onClick={reset} aria-label={`${t('lightbox.fit')} (0)`} title={`${t('lightbox.fit')} (0)`}><Icon name="fit" size={16} /></button>
      <input type="range" min={0} max={1000} value={Math.round(p * 1000)} style={{ '--p': p }} aria-label={t('lightbox.zoom')} aria-valuetext={says} onChange={(e) => zoomTo(most ** (Number(e.target.value) / 1000))} />
      <span className="num">{says}</span>
    </div>
  );
}
