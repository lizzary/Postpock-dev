import { useRef, useState } from 'react';
import { FAVORITE_KINDS } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { useNarrow, useSlim } from '../../lib/useNarrow.js';
import { Icon } from '../../icons/Icon.jsx';
import { Checkbox, IconButton, Segmented, Select } from '../../components/controls.jsx';
import { Popover } from '../../components/overlay.jsx';
import { SearchField } from '../../features/search/SearchField.jsx';
import { FIELDS, SIZES, SORTS } from './plan.js';
import own from './Tools.module.css';
import s from '../multimedia/Tools.module.css';

/**
 * What stays in view above the favorites: what is looked for among them, of which kind, and how they are arranged. counts: how many there are of each
 * kind · scope: { platforms, authors } there are to choose from · size: how high the rows are, 1–6 · the rest: see SearchField
 */
export function Tools({ ref, state, set, setScope, counts, scope, view, setView, size, ways, can, onRefused, onPicture, onPaste, selecting, onSelect }) {
  const t = useT();
  const fmt = useFormat();
  const narrow = useNarrow(), slim = useSlim();
  const kinds = ['all', ...FAVORITE_KINDS.filter((k) => counts[k] || state.kind === k)];
  const which = kinds.length > 2 && (
    <Segmented size="sm" className={`${s.kinds} ${own.kinds}`} label={t('multimedia.kind')} value={state.kind ?? 'all'} onChange={(k) => set({ kind: k === 'all' ? null : k })}
      options={kinds.map((value) => ({ value, label: <>{t(`favorites.kinds.${value}`)}<small className="num">{fmt.number(counts[value] ?? 0)}</small></> }))} />
  );
  const sort = <Select size="sm" icon="sort" className={s.sort} value={view.sort} label={t('author.sort.label')} onChange={(next) => setView({ sort: next })} options={SORTS.map((value) => ({ value, label: t(`favorites.sort.${value}`) }))} />;
  const sizes = (
    <label className={s.perRow}>
      <Icon name="tiles" size={14} />
      <input type="range" min={1} max={SIZES} value={size} aria-label={t('favorites.size')} style={{ '--p': (size - 1) / (SIZES - 1) }} onChange={(e) => setView({ size: Number(e.target.value) })} />
      <Icon name="image" size={19} />
    </label>
  );
  const titles = <Checkbox label={t('favorites.titles')} checked={view.titles} onChange={(on) => setView({ titles: on })} />;
  const select = <IconButton icon="select" size="sm" label={t('multimedia.select')} active={selecting} onClick={onSelect} />;
  return (
    <div ref={ref} className={s.tools}>
      <SearchField label={t('favorites.search')} fields={FIELDS.map(([id, icon]) => ({ id, icon, label: t(`search.${id}`) }))} {...scope}
        state={state} ways={ways} set={set} setScope={setScope} can={can} onRefused={onRefused} onPicture={onPicture} onPaste={onPaste} />
      <div className={s.rest}>
        {which}
        {narrow ? <><span className={s.gap} />{select}<Show><div className={s.line}>{sort}</div><div className={s.line}>{sizes}</div>{titles}</Show></>
          : <>{sort}<span className={s.sep} />{!slim && sizes}<Show>{slim && <div className={own.sizes}>{sizes}</div>}{titles}</Show><span className={s.sep} />{select}</>}
      </div>
    </div>
  );
}

/** What is set now and then; on a phone, everything about how they are arranged. */
function Show({ children }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const anchor = useRef(null);
  return (
    <>
      <IconButton ref={anchor} icon="sliders" size="sm" label={t('multimedia.show')} active={open || undefined} aria-expanded={open} onClick={() => setOpen((v) => !v)} />
      <Popover open={open} onClose={() => setOpen(false)} anchor={anchor} placement="bottom-end" label={t('multimedia.show')}><div className={s.options}>{children}</div></Popover>
    </>
  );
}
