import { useLayoutEffect, useRef, useState } from 'react';
import { PAGE_SIZES } from '../../../bridge/index.js';
import { useOverlays } from '../../../app/shell.jsx';
import { Link, paths } from '../../../app/router.jsx';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { useNarrow } from '../../lib/useNarrow.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, IconButton, Opener, Segmented, Select, Slider } from '../../components/controls.jsx';
import { Menu } from '../../components/Menu.jsx';
import { Pagination } from '../../components/media.jsx';
import { Popover } from '../../components/overlay.jsx';
import { LEAST, cropFor, hangRows, rangeOf } from './arrange.js';
import s from './Tools.module.css';

const SORTS = ['published-desc', 'published-asc', 'archived-desc', 'title'];
/** With so few posts there is one page, whatever is chosen. */
const isPaged = (total) => total > PAGE_SIZES[0];
/** Sizes that make a difference with so many posts, and the one that is set. */
const sizesFor = (total, now) => PAGE_SIZES.filter((n, i) => !i || PAGE_SIZES[i - 1] < total || n === now);

/**
 * What stays in view above the posts: on the left what there is of this author; on the right which of the posts are shown, in
 * what order and how, each behind a button that says what it is set to; and at the end what can be done.
 * paging: { page, pageCount, pageSize, total, onPage, onPageSize } · view: see useAuthorView, set(patch) · perRow: how many cards
 * stand beside each other now, of `most` · stuck: the page is scrolled under it
 */
export function Tools({ author, paging, view, set, perRow, most, stuck, selecting, onSelect }) {
  const t = useT();
  const fmt = useFormat();
  const narrow = useNarrow();
  const { total } = paging;
  const sort = <Select size="sm" icon="sort" className={s.sort} value={view.sort} label={t('author.sort.label')} options={SORTS.map((value) => ({ value, label: t(`author.sort.${value}`) }))} onChange={(next) => set({ sort: next })} />;
  const arrangement = <Arrangement view={view} set={set} perRow={perRow} most={most}>{narrow && sort}</Arrangement>;
  return (
    <header className={s.toolbar} data-stuck={stuck}>
      <div className={s.views}>
        <h2 className={s.title}>{t('author.posts')}<span className={`${s.count} num`}>{fmt.number(total)}</span></h2>
        {author.stats.media > 0 && <Link to={paths.multimedia({ authorId: author.id })} className={s.toMultimedia}><Icon name="multimedia" size={20} />{t('multimedia.title')}<span className={`${s.count} num`}>{fmt.number(author.stats.media)}</span></Link>}
      </div>
      {total > 0 && (
        <div className={s.tools}>
          {isPaged(total) && <Pages {...paging} />}
          {!narrow && <>{sort}{arrangement}</>}
          <span className={s.gap} />
          {narrow && arrangement}
          <IconButton icon="select" size="sm" label={t('author.select')} active={selecting} onClick={onSelect} />
          <AddPost author={author} narrow={narrow} />
        </div>
      )}
    </header>
  );
}

/** A post is written at a press, and one that is written already brought in by the part beside it. On a phone both are behind the plus. */
function AddPost({ author, narrow }) {
  const t = useT();
  const { open } = useOverlays();
  const add = () => open('addPost', { authorId: author.id }), bringIn = () => open('import', { author });
  if (narrow) return <Menu icon="plus" size="sm" headed label={t('author.addPost')} className={s.plus} items={[{ icon: 'edit', label: t('author.addPost'), onClick: add }, { icon: 'import', label: t('import.title'), onClick: bringIn }]} />;
  return (
    <span className={s.add}>
      <Button variant="primary" size="sm" icon="plus" onClick={add}>{t('author.addPost')}</Button>
      <IconButton icon="import" size="sm" label={t('import.title')} onClick={bringIn} />
    </span>
  );
}

// ------------------------------------------------------------------ pages
/** Which page this is. The ones beside it are a press away; behind the number are all others, and how many posts there are on each. */
function Pages({ page, pageCount, pageSize, total, onPage, onPageSize }) {
  const t = useT();
  const fmt = useFormat();
  const [open, setOpen] = useState(false);
  const anchor = useRef(null);
  return (
    <>
      <span ref={anchor} className={s.pages} role="group" aria-label={t('common.pages')}>
        <button type="button" disabled={page <= 1} aria-label={t('common.prev')} onClick={() => onPage(page - 1)}><Icon name="chevron-left" size={16} /></button>
        <button type="button" className="num" aria-haspopup="dialog" aria-expanded={open} aria-label={t('author.pages.at', { page, count: pageCount })} onClick={() => setOpen((v) => !v)}><b>{fmt.number(page)}</b><i>/</i>{fmt.number(pageCount)}</button>
        <button type="button" disabled={page >= pageCount} aria-label={t('common.next')} onClick={() => onPage(page + 1)}><Icon name="chevron-right" size={16} /></button>
      </span>
      <Popover open={open} onClose={() => setOpen(false)} anchor={anchor} placement="bottom" label={t('common.pages')}>
        <div className={s.paging}>
          {pageCount > 1 && <Numbers page={page} pageCount={pageCount} onPage={(p) => { setOpen(false); onPage(p); }} />}
          <div className={s.field}>
            <span>{t('author.pages.per')}</span>
            <Segmented size="sm" className="num" label={t('author.pages.per')} value={pageSize} onChange={onPageSize} options={sizesFor(total, pageSize).map((n) => ({ value: n, label: n }))} />
          </div>
        </div>
      </Popover>
    </>
  );
}

const ACROSS = 7;                // numbers in a row
/** The numbers of all pages. One stop for the Tab key; the arrows go from one to the next. */
function Numbers({ page, pageCount, onPage }) {
  const t = useT();
  const box = useRef(null);
  useLayoutEffect(() => {
    const on = box.current.querySelector('[aria-current]');
    box.current.scrollTop = on.offsetTop - (box.current.clientHeight - on.offsetHeight) / 2;
  }, [page, pageCount]);
  const onKey = (e) => {
    const step = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -ACROSS, ArrowDown: ACROSS }[e.key], all = [...box.current.children];
    const next = step && all[all.indexOf(e.target) + step];
    if (!step) return;
    e.preventDefault();
    next?.focus();
  };
  return (
    <div ref={box} className={`${s.numbers} num`} style={{ '--across': Math.min(ACROSS, pageCount) }} onKeyDown={onKey}>
      {Array.from({ length: pageCount }, (_, i) => i + 1).map((p) => (
        <button key={p} type="button" tabIndex={p === page ? 0 : -1} data-autofocus={p === page ? '' : undefined} aria-current={p === page ? 'page' : undefined} aria-label={t('author.pages.go', { page: p })} onClick={() => onPage(p)}>{p}</button>
      ))}
    </div>
  );
}

/** Under the posts: which of them these were, the way on, and how many there are to a page. */
export function PageFoot({ page, pageCount, pageSize, total, onPage, onPageSize }) {
  const t = useT();
  const fmt = useFormat();
  if (!isPaged(total)) return null;
  const [from, to] = rangeOf(page, pageSize, total);
  return (
    <footer className={s.foot}>
      <span className={`${s.range} num`}>{t('author.pages.range', { from: fmt.number(from), to: fmt.number(to), total: fmt.number(total) })}</span>
      <Pagination page={page} pageCount={pageCount} onChange={onPage} labels={{ nav: t('common.pages'), prev: t('common.prev'), next: t('common.next') }} />
      <Select size="sm" className={`${s.per} num`} value={pageSize} label={t('author.pages.per')} options={sizesFor(total, pageSize).map((n) => ({ value: n, label: t('author.pages.nPer', { n }) }))} onChange={onPageSize} />
    </footer>
  );
}

// ------------------------------------------------------------------ how they are shown
/** Side by side or one under the other, how many to a row, and what becomes of their covers. children: on a phone, what else can be set */
function Arrangement({ view: { layout, crop }, set, perRow, most, children }) {
  const t = useT();
  const narrow = useNarrow();
  const [open, setOpen] = useState(false);
  const anchor = useRef(null);
  const grid = layout === 'grid', says = t('author.layout.nPerRow', { n: perRow });
  const button = { ref: anchor, size: 'sm', onClick: () => setOpen((v) => !v) };
  return (
    <>
      {narrow ? <IconButton icon="sliders" label={t('author.layout.label')} active={open || undefined} aria-expanded={open} aria-haspopup="dialog" {...button} />
        : <Opener open={open} icon={grid ? 'tiles' : 'cols-1'} className="num" aria-label={`${t('author.layout.label')}: ${grid ? says : t('author.layout.single')}`} {...button}>{grid ? says : t('author.layout.single')}</Opener>}
      <Popover open={open} onClose={() => setOpen(false)} anchor={anchor} placement="bottom-end" label={t('author.layout.label')}>
        <div className={s.arrangement}>
          {children}
          <div className={s.layouts} role="radiogroup" aria-label={t('author.layout.label')}>
            {['grid', 'single'].map((x) => (
              <button key={x} type="button" role="radio" aria-checked={layout === x} className={s.layout} onClick={() => set({ layout: x })}>
                <Miniature layout={x} n={perRow} crop={crop} phone={narrow} /><b>{t(`author.layout.${x}`)}</b>
              </button>
            ))}
          </div>
          <div className={s.field} data-off={!grid}>
            <span className="num">{says}</span>
            <Slider min={LEAST} max={most} value={perRow} disabled={!grid} label={t('author.layout.perRow')} says={says} onChange={(n) => set({ perRow: n })} />
          </div>
          <div className={s.field}>
            <span>{t('author.layout.covers')}</span>
            <Segmented size="sm" label={t('author.layout.covers')} value={crop} onChange={(next) => set({ crop: next })} options={[{ value: true, label: t('author.layout.crop') }, { value: false, label: t('author.layout.whole') }]} />
          </div>
        </div>
      </Popover>
    </>
  );
}

const WIDE = 116, HIGH = 62;     // the miniature, in px at its usual size
const COVERS = [0.75, 1.6, 1, 0.7, 1.4, 1.8, 0.8, 1.1, 0.72, 1.5];     // such as they come
/** The page as it is set, very small. It follows the handle while that is moved. */
function Miniature({ layout, n, crop, phone }) {
  const cards = [], single = layout === 'single', apart = single ? 5 : n > 5 ? 2.5 : 4, under = single ? 0 : 4.5;
  const shapes = Array.from({ length: single ? 3 : 32 }, (_, i) => COVERS[i % COVERS.length]);
  const hung = single ? shapes.map(() => ({ share: 0.32, ratio: 1.78 })) : crop ? shapes.map(() => ({ share: 1 / n, ratio: cropFor(n, phone) })) : hangRows(shapes, n, phone);
  let x = 0, y = 0;
  hung.forEach(({ share, ratio }, i) => {
    const first = single || i % n === 0, wide = (WIDE - (single ? 0 : (n - 1) * apart)) * share, high = wide / ratio;
    if (i && first) { y += cards[i - 1].high + under + apart; x = 0; }
    cards.push({ x, y, wide, high });
    x += wide + apart;
  });
  const of = (n, whole) => `${(n / whole) * 100}%`;
  return <span className={s.miniature} data-layout={layout} style={{ aspectRatio: WIDE / HIGH }} aria-hidden="true">{cards.map((c, i) => <i key={i} style={{ left: of(c.x, WIDE), top: of(c.y, HIGH), width: of(c.wide, WIDE), height: of(c.high, HIGH) }} />)}</span>;
}
