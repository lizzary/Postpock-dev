import { useRef, useState } from 'react';
import { useT } from '../../../i18n/index.jsx';
import { Icon } from '../../icons/Icon.jsx';
import { Button, Checkbox, IconButton, Segmented, Select } from '../../components/controls.jsx';
import { Popover } from '../../components/overlay.jsx';
import { SORTS, coversHabit } from './plan.js';
import { SearchField } from './SearchField.jsx';
import s from './Tools.module.css';

const KINDS = ['all', 'image', 'video', 'audio'];

/**
 * What stays in view above the wall: what is looked for, and how it hangs. state, set: what the gallery shows ·
 * view, setView: its page settings · can: { text, image }, the index models that work · onPlay: null when there is nothing to play
 */
export function Tools({ ref, state, set, setScope, view, setView, columns, most, can, onRefused, onPicture, onPaste, selecting, onSelect, onPlay }) {
  const t = useT();
  return (
    <div ref={ref} className={s.tools}>
      <SearchField state={state} set={set} setScope={setScope} can={can} onRefused={onRefused} onPicture={onPicture} onPaste={onPaste} />
      <div className={s.rest}>
        <Segmented size="sm" label={t('gallery.kind')} value={state.kind ?? 'all'} onChange={(k) => set({ kind: k === 'all' ? null : k })} options={KINDS.map((value) => ({ value, label: t(`gallery.kinds.${value}`) }))} />
        {/* what is most alike comes first: there is nothing to sort */}
        {!(state.like && can.image) && (
          <>
            <Select size="sm" icon="sort" className={s.sort} value={state.sort} label={t('author.sort.label')} onChange={(sort) => set({ sort, seed: state.seed + 1 })} options={SORTS.map((value) => ({ value, label: t(`gallery.sort.${value === 'library' && state.authors.length === 1 && !state.platforms.length ? 'page' : value}`) }))} />
            {state.sort === 'random' && <IconButton icon="shuffle" size="sm" label={t('gallery.reshuffle')} onClick={() => set({ seed: state.seed + 1 })} />}
          </>
        )}
        <Show state={state} set={set} view={view} setView={setView} />
        <span className={s.sep} />
        <PerRow value={columns} most={most} onChange={(n) => setView({ columns: n })} />
        <Segmented size="sm" iconOnly label={t('gallery.shape')} value={view.crop} onChange={(crop) => setView({ crop })} options={[{ value: false, label: t('gallery.whole'), icon: 'whole' }, { value: true, label: t('gallery.crop'), icon: 'crop' }]} />
        <span className={s.sep} />
        <IconButton icon="select" size="sm" label={t('gallery.select')} active={selecting} onClick={onSelect} />
        <Button variant="ghost" size="sm" icon="slides" className={s.play} disabled={!onPlay} onClick={onPlay}>{t('gallery.slideshow')}</Button>
      </div>
    </div>
  );
}

/** How many files to a row: few large ones on the left, many small ones on the right. */
function PerRow({ value, most, onChange }) {
  const t = useT();
  const says = t('gallery.nPerRow', { n: value });
  return (
    <label className={s.perRow}>
      <span className="num">{says}</span>
      <input type="range" min={2} max={most} value={value} aria-label={t('gallery.perRow')} aria-valuetext={says} style={{ '--p': (value - 2) / Math.max(1, most - 2) }} onChange={(e) => onChange(Number(e.target.value))} />
    </label>
  );
}

/** What is left out, and what is written on the wall. */
function Show({ state, set, view, setView }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const anchor = useRef(null);
  const active = !state.covers || state.noted || state.unindexed;
  return (
    <>
      <span ref={anchor} className={s.show} data-on={active}><IconButton icon="sliders" size="sm" label={t('gallery.show')} active={open || undefined} aria-expanded={open} onClick={() => setOpen((v) => !v)} /></span>
      <Popover open={open} onClose={() => setOpen(false)} anchor={anchor} placement="bottom-start" label={t('gallery.show')}>
        <div className={s.options}>
          <Checkbox label={t('gallery.covers')} checked={state.covers} onChange={(covers) => { coversHabit.set(covers); set({ covers }); }} />
          <Checkbox label={t('gallery.titles')} checked={view.titles} onChange={(titles) => setView({ titles })} />
          <hr />
          <Checkbox label={t('gallery.noted')} checked={state.noted} onChange={(noted) => set({ noted })} />
          <Checkbox label={t('gallery.unindexed')} checked={state.unindexed} onChange={(unindexed) => set({ unindexed })} />
        </div>
      </Popover>
    </>
  );
}
