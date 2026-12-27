import { useState } from 'react';
import { useT } from '../../i18n/index.jsx';
import { Icon } from '../icons/Icon.jsx';
import { isTouch } from '../lib/useNarrow.js';
import { Checkbox } from './controls.jsx';
import { PlatformMark } from './platform.jsx';
import s from './PlatformPicker.module.css';

/** A searchable list of every platform; several can be picked. authors: whom to count */
export function PlatformPicker({ platforms, authors, value, onToggle, onClear }) {
  const t = useT();
  const [q, setQ] = useState('');
  const shown = platforms.filter((p) => !q || p.name.toLowerCase().includes(q.toLowerCase()));
  const count = (id) => authors.filter((a) => a.platformId === id).length;
  return (
    <div className={s.picker}>
      <div className={s.search}>
        <Icon name="search" size={15} />
        <input value={q} onChange={(e) => setQ(e.target.value)} placeholder={t('home.findPlatform')} autoFocus={!isTouch()} enterKeyHint="search" />
      </div>
      <ul className={s.list}>
        {shown.map((p) => (
          <li key={p.id}>
            <Checkbox className={s.row} checked={value.includes(p.id)} onChange={() => onToggle(p.id)} label={
              <span className={s.item}>
                <PlatformMark platform={p} size={20} />
                <span className={s.name}>{p.name}</span>
                <span className={`${s.count} num`}>{count(p.id)}</span>
              </span>
            } />
          </li>
        ))}
      </ul>
      <div className={s.foot}>
        <span>{value.length ? t('picker.platformsCount', { n: value.length }) : t('picker.allPlatforms')}</span>
        {value.length > 0 && <button type="button" onClick={onClear}>{t('common.clear')}</button>}
      </div>
    </div>
  );
}
