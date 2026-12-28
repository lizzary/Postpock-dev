import { useMemo } from 'react';
import { previewUrl, useMediaItems } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { Icon } from '../../icons/Icon.jsx';
import s from './Arrivals.module.css';

/** New files that wait beside the wall: how many, a glimpse of the first ones, and the way to them. searched: they are among what was searched for · low: there is a heading in the place under the tools */
export function Arrivals({ ids, searched, low, onShow }) {
  const t = useT();
  const fmt = useFormat();
  const first = useMemo(() => ids.slice(0, 3), [ids]);
  const get = useMediaItems(first);
  return (
    <div className={s.place} data-low={low} role="status">
      {ids.length > 0 && (
        <button type="button" className={`${s.label} num`} onClick={onShow}>
          <span className={s.stack}>{first.map((id) => <span key={id}>{get(id)?.preview ? <img src={previewUrl(get(id).previewSource, 400)} alt="" draggable={false} /> : <Icon name={get(id)?.kind ?? 'image'} size={13} />}</span>)}</span>
          {t(searched ? 'multimedia.more' : 'multimedia.arrived', { n: fmt.number(ids.length) })}
        </button>
      )}
    </div>
  );
}
