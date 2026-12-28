import { useRef, useState } from 'react';
import { useAuthorList, usePlatforms } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { Icon } from '../../icons/Icon.jsx';
import { Button, Checkbox, IconButton, Segmented, Select } from '../../components/controls.jsx';
import { Popover } from '../../components/overlay.jsx';
import { useNarrow } from '../../lib/useNarrow.js';
import { SearchField } from '../../features/search/SearchField.jsx';
import { FIELDS, SORTS } from './plan.js';
import s from './Tools.module.css';

const KINDS = ['all', 'image', 'video', 'audio'], FIELD_ICON = { title: 'text', name: 'file', notes: 'note' };

/**
 * What stays in view above the wall: what is looked for, and how it hangs. state, set: what the page shows · ways: how far
 * the search for it is ·
 * view, setView: its page settings · can: { text, image }, the index models that work · onPlay: null when there is nothing to play
 */
export function Tools({ ref, state, ways, set, setScope, view, setView, columns, most, can, onRefused, onPicture, onPaste, selecting, onSelect, onPlay }) {
  const t = useT();
  const narrow = useNarrow();
  const { data: platforms = [] } = usePlatforms(), { data: authors = [] } = useAuthorList();
  const kinds = <Segmented size="sm" className={s.kinds} label={t('multimedia.kind')} value={state.kind ?? 'all'} onChange={(k) => set({ kind: k === 'all' ? null : k })} options={KINDS.map((value) => ({ value, label: t(`multimedia.kinds.${value}`) }))} />;
  // what is most alike comes first: there is nothing to sort
  const sorted = !(state.like && can.image) && (
    <>
      <Select size="sm" icon="sort" className={s.sort} value={state.sort} label={t('author.sort.label')} onChange={(sort) => set({ sort, seed: state.seed + 1 })} options={SORTS.map((value) => ({ value, label: t(`multimedia.sort.${value === 'library' && state.authors.length === 1 && !state.platforms.length ? 'page' : value}`) }))} />
      {state.sort === 'random' && <IconButton icon="shuffle" size="sm" label={t('multimedia.reshuffle')} onClick={() => set({ seed: state.seed + 1 })} />}
    </>
  );
  const perRow = <PerRow value={columns} most={most} onChange={(n) => setView({ columns: n })} />;
  const shape = <Segmented size="sm" iconOnly={!narrow} label={t('multimedia.shape')} value={view.crop} onChange={(crop) => setView({ crop })} options={[{ value: false, label: t('multimedia.whole'), icon: 'whole' }, { value: true, label: t('multimedia.crop'), icon: 'crop' }]} />;
  const select = <IconButton icon="select" size="sm" label={t('multimedia.select')} active={selecting} onClick={onSelect} />;
  const play = <Button variant={narrow ? 'secondary' : 'ghost'} size="sm" icon="slides" className={s.play} disabled={!onPlay} onClick={onPlay}>{t('multimedia.slideshow')}</Button>;
  return (
    <div ref={ref} className={s.tools}>
      <SearchField label={t('multimedia.search')} fields={FIELDS.map((id) => ({ id, icon: FIELD_ICON[id], label: t(`multimedia.fields.${id}`) }))} platforms={platforms} authors={authors}
        state={state} ways={ways} set={set} setScope={setScope} can={can} onRefused={onRefused} onPicture={onPicture} onPaste={onPaste} />
      {narrow ? (
        // the row that stays: how it hangs is in the drawer
        <div className={s.rest}>
          {kinds}<span className={s.gap} />{select}
          <Show state={state} set={set} view={view} setView={setView}>
            {sorted && <div className={s.line}>{sorted}</div>}
            <div className={s.line}>{perRow}</div>
            <div className={s.line}>{shape}</div>
            <div className={s.line}>{play}</div>
          </Show>
        </div>
      ) : (
        <div className={s.rest}>
          {kinds}{sorted}
          <Show state={state} set={set} view={view} setView={setView} />
          <span className={s.sep} />
          {perRow}{shape}
          <span className={s.sep} />
          {select}{play}
        </div>
      )}
    </div>
  );
}

/** How many files to a row: few large ones on the left, many small ones on the right. */
function PerRow({ value, most, onChange }) {
  const t = useT();
  const says = t('multimedia.nPerRow', { n: value });
  return (
    <label className={s.perRow}>
      <span className="num">{says}</span>
      <input type="range" min={2} max={most} value={value} aria-label={t('multimedia.perRow')} aria-valuetext={says} style={{ '--p': (value - 2) / Math.max(1, most - 2) }} onChange={(e) => onChange(Number(e.target.value))} />
    </label>
  );
}

/** What is left out, and what is written on the wall. children: on a phone, everything else that can be set */
function Show({ state, set, view, setView, children }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const anchor = useRef(null);
  const active = state.noted || state.unindexed;
  return (
    <>
      <span ref={anchor} className={s.show} data-on={active}><IconButton icon="sliders" size="sm" label={t('multimedia.show')} active={open || undefined} aria-expanded={open} onClick={() => setOpen((v) => !v)} /></span>
      <Popover open={open} onClose={() => setOpen(false)} anchor={anchor} placement="bottom-start" label={t('multimedia.show')}>
        <div className={s.options}>
          {children}
          <Checkbox label={t('multimedia.titles')} checked={view.titles} onChange={(titles) => setView({ titles })} />
          <hr />
          <Checkbox label={t('multimedia.noted')} checked={state.noted} onChange={(noted) => set({ noted })} />
          <Checkbox label={t('multimedia.unindexed')} checked={state.unindexed} onChange={(unindexed) => set({ unindexed })} />
        </div>
      </Popover>
    </>
  );
}
