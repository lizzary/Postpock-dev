import { useRef, useState } from 'react';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { useNarrow, useSlim } from '../../lib/useNarrow.js';
import { Icon } from '../../icons/Icon.jsx';
import { Arrangement, Looks, Miniature, Setting } from '../../components/arrangement.jsx';
import { Checkbox, IconButton, Opener, Select, Slider } from '../../components/controls.jsx';
import { Popover, Tooltip } from '../../components/overlay.jsx';
import { Pages } from '../../components/paging.jsx';
import { SearchBox } from '../../features/search/SearchBox.jsx';
import { FIELDS, SORTS, isFiltered } from './plan.js';
import { layWall } from './wallLayout.js';
import s from './Tools.module.css';

const KINDS = ['image', 'video', 'audio'], ONLY = ['noted', 'unindexed'];

/**
 * What stays in view over the walls. On the left is what hangs there: what is looked for, of which kind, and whether it is only some of it. On the
 * right is how: which page, in what order, how large; and at the end the way to choose some. Each says what it is set to, and has its choices behind it.
 * state, set(patch): what the page shows · counts: how many files there are of each kind, null while something is searched for: they are then in the order
 * they were found in · scoped: it is about one author · view, setView: its page settings · columns, most: files to a row, now and at most · paging: see Pages · search: the rest for SearchBox
 */
export function Tools({ ref, state, set, counts, scoped, view, setView, columns, most, paging, search, selecting, onSelect }) {
  const t = useT();
  const narrow = useNarrow(), slim = useSlim();
  const nothing = counts && !countOf(counts, 'all') && !isFiltered(state);          // there, so that there is nothing to choose or arrange
  const sort = counts && (
    <>
      <Select size="sm" icon="sort" className={s.sort} value={state.sort} label={t('author.sort.label')} onChange={(next) => set({ sort: next, seed: state.seed + 1 })} options={SORTS.map((value) => ({ value, label: t(`multimedia.sort.${value === 'library' && scoped ? 'page' : value}`) }))} />
      {state.sort === 'random' && <IconButton icon="shuffle" size="sm" label={t('multimedia.reshuffle')} onClick={() => set({ seed: state.seed + 1 })} />}
    </>
  );
  return (
    <div ref={ref} className={s.tools}>
      <div className={s.what}>
        <SearchBox label={t('multimedia.search')} fields={FIELDS} state={state} set={set} {...search} />
        {!narrow && !nothing && <><Kinds state={state} set={set} counts={counts} /><Filter state={state} set={set} /></>}
      </div>
      {!nothing && (
        <div className={s.how}>
          {narrow && <><KindsDrawer state={state} set={set} counts={counts} /><span className={s.gap} /></>}
          <Pages {...paging} />
          {!slim && sort}
          <Hanging view={view} setView={setView} columns={columns} most={most}>{slim && sort && <div className={s.line}>{sort}</div>}</Hanging>
          <IconButton icon="select" size="sm" label={t('multimedia.select')} active={selecting} onClick={onSelect} />
        </div>
      )}
    </div>
  );
}

// ------------------------------------------------------------------ what hangs there
/** The kinds there are any of, with all of them in front; only one of them is no choice. */
const kindsOf = (counts, kind) => { const some = KINDS.filter((k) => !counts || counts[k] || k === kind); return some.length > 1 || kind ? ['all', ...some] : some; };
const countOf = (counts, k) => (k === 'all' ? KINDS.reduce((n, x) => n + counts[x], 0) : counts[k]);

/** The kinds side by side, each with its number, on the lower edge of the tools. */
function Kinds({ state, set, counts }) {
  const t = useT();
  const fmt = useFormat();
  const kinds = kindsOf(counts, state.kind), now = state.kind ?? kinds[0];
  return (
    <div className={s.kinds} role="radiogroup" aria-label={t('multimedia.kind')}>
      {kinds.map((k) => (
        <button key={k} type="button" role="radio" aria-checked={k === now} disabled={kinds.length < 2} className={s.kind} onClick={() => set({ kind: k === 'all' ? null : k })}>
          {t(`multimedia.kinds.${k}`)}{counts && <span className="num">{fmt.number(countOf(counts, k))}</span>}
        </button>
      ))}
    </div>
  );
}

/** Only files with notes, or those that have to be indexed: needed now and then, so they are behind a sign, which says what is set. */
function Filter({ state, set }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const anchor = useRef(null);
  const says = filtersOf(t, state).join(' · '), label = t('multimedia.filter');
  return (
    <>
      <Tooltip label={says || label}>
        <button ref={anchor} type="button" className={s.filter} data-set={!!says} aria-label={says ? `${label}: ${says}` : label} aria-haspopup="dialog" aria-expanded={open} onClick={() => setOpen((v) => !v)}><Icon name="filter" size={18} />{says && <span>{says}</span>}</button>
      </Tooltip>
      <Popover open={open} onClose={() => setOpen(false)} anchor={anchor} placement="bottom-start" label={label}><div className={s.options}><Only state={state} set={set} /></div></Popover>
    </>
  );
}
const filtersOf = (t, state) => ONLY.filter((k) => state[k]).map((k) => t(`multimedia.is.${k}`));
const Only = ({ state, set }) => { const t = useT(); return ONLY.map((k) => <Checkbox key={k} label={t(`multimedia.${k}`)} checked={state[k]} onChange={(on) => set({ [k]: on })} />); };

/** On a phone all of that is behind one button, which says what is set. */
function KindsDrawer({ state, set, counts }) {
  const t = useT();
  const fmt = useFormat();
  const [open, setOpen] = useState(false);
  const anchor = useRef(null);
  const kinds = kindsOf(counts, state.kind), now = state.kind ?? kinds[0];
  return (
    <>
      <Opener ref={anchor} size="sm" open={open} className={s.opener} aria-label={t('multimedia.filter')} onClick={() => setOpen((v) => !v)}>{[t(`multimedia.kinds.${now}`), ...filtersOf(t, state)].join(' · ')}</Opener>
      <Popover open={open} onClose={() => setOpen(false)} anchor={anchor} label={t('multimedia.filter')}>
        <div className={s.options}>
          <div role="radiogroup" aria-label={t('multimedia.kind')}>
            {kinds.map((k) => <button key={k} type="button" role="radio" aria-checked={k === now} className={s.option} onClick={() => { setOpen(false); set({ kind: k === 'all' ? null : k }); }}>{t(`multimedia.kinds.${k}`)}{counts && <span className="num">{fmt.number(countOf(counts, k))}</span>}{k === now && <Icon name="check" size={16} />}</button>)}
          </div>
          <hr />
          <Only state={state} set={set} />
        </div>
      </Popover>
    </>
  );
}

// ------------------------------------------------------------------ how it hangs
/** In their own proportions or as squares, how many to a row, and whether the titles of their posts are over them. children: what else can be set there */
function Hanging({ view, setView, columns, most, children }) {
  const t = useT();
  const says = t('multimedia.nPerRow', { n: columns });
  return (
    <Arrangement icon="tiles" label={t('multimedia.layout')} says={says}>
      {children}
      <Looks label={t('multimedia.shape')} value={view.crop} onChange={(crop) => setView({ crop })}
        options={[false, true].map((crop) => ({ value: crop, label: t(crop ? 'multimedia.crop' : 'multimedia.whole'), picture: <Miniature kind="files" width={SMALL} height={SMALL * 0.53} boxes={smallWall(columns, crop)} /> }))} />
      <Setting label={says}><Slider min={2} max={most} value={columns} label={t('multimedia.perRow')} says={says} onChange={(n) => setView({ columns: n })} /></Setting>
      <Setting label={t('multimedia.titles')}><Checkbox checked={view.titles} aria-label={t('multimedia.titles')} onChange={(titles) => setView({ titles })} /></Setting>
    </Arrangement>
  );
}
const SMALL = 900, SHAPES = [0.75, 1.6, 1, 0.7, 1.4, 1.8, 0.8, 1.1, 0.72, 1.5];         // px it is laid out in before it is made small, and proportions such as they come
/** The wall as it is set, for the miniature: as many rows as can be seen there, and wider apart, or that could not be. */
function smallWall(columns, crop) {
  const files = Array.from({ length: columns * 9 }, (_, i) => ({ ratio: SHAPES[i % SHAPES.length], post: 0 }));
  return layWall(files, { width: SMALL + 6, columns, crop, titled: false, tallest: SMALL }).tiles.filter((x) => x.y < SMALL * 0.53).map(({ x, y, w, h }) => ({ x, y, w: w - 6, h: h - 6 }));
}
