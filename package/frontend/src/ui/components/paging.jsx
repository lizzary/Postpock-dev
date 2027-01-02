import { useLayoutEffect, useRef, useState } from 'react';
import { useT } from '../../i18n/index.jsx';
import { Icon } from '../icons/Icon.jsx';
import { useFormat } from '../lib/format.js';
import { isPaged, numbersOf, rangeOf, sizesFor } from '../lib/pages.js';
import { useNarrow } from '../lib/useNarrow.js';
import { Setting } from './arrangement.jsx';
import { Segmented, Select } from './controls.jsx';
import { Popover } from './overlay.jsx';
import s from './paging.module.css';

// A long list is turned over from both of its ends: with Pages in the bar over it, and with PageFoot under it. Both take
//
//   page, pageCount, total · pageSize, one of `sizes`, in which the last can be 'all' · onPage(page), onPageSize(size) ·
//   texts: where the dictionary has its words: { per, nPer, range }, and where 'all' is a size { all, whole (in place of the page) }

const ACROSS = 7;                // numbers in a row

/** Which page this is. The ones beside it are a press away; behind the number are all others, and how much there is on each. */
export function Pages({ page, pageCount, pageSize, sizes, total, onPage, onPageSize, texts }) {
  const t = useT();
  const fmt = useFormat();
  const [open, setOpen] = useState(false);
  const anchor = useRef(null);
  if (!isPaged(total, sizes)) return null;
  const whole = pageSize === 'all', at = { 'aria-haspopup': 'dialog', 'aria-expanded': open, onClick: () => setOpen((v) => !v) };
  return (
    <>
      <span ref={anchor} className={s.pages} role="group" aria-label={t('common.pages')}>
        {whole ? <button type="button" data-at="" {...at}>{t(`${texts}.whole`)}</button> : (
          <>
            <button type="button" disabled={page <= 1} aria-label={t('common.prev')} onClick={() => onPage(page - 1)}><Icon name="chevron-left" size={16} /></button>
            <button type="button" data-at="" className="num" aria-label={t('common.pageAt', { page, count: pageCount })} {...at}><b>{fmt.number(page)}</b><i>/</i>{fmt.number(pageCount)}</button>
            <button type="button" disabled={page >= pageCount} aria-label={t('common.next')} onClick={() => onPage(page + 1)}><Icon name="chevron-right" size={16} /></button>
          </>
        )}
      </span>
      <Popover open={open} onClose={() => setOpen(false)} anchor={anchor} placement="bottom" label={t('common.pages')}>
        <div className={s.paging}>
          {pageCount > 1 && <Numbers page={page} pageCount={pageCount} onPage={(p) => { setOpen(false); onPage(p); }} />}
          <div className={s.size}>
            <Setting label={t(`${texts}.per`)}>
              <Segmented size="sm" className="num" label={t(`${texts}.per`)} value={pageSize} onChange={onPageSize} options={sizesFor(sizes, total, pageSize).map((n) => ({ value: n, label: n === 'all' ? t(`${texts}.all`) : n }))} />
            </Setting>
          </div>
        </div>
      </Popover>
    </>
  );
}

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
        <button key={p} type="button" tabIndex={p === page ? 0 : -1} data-autofocus={p === page ? '' : undefined} aria-current={p === page ? 'page' : undefined} aria-label={t('common.pageGo', { page: p })} onClick={() => onPage(p)}>{p}</button>
      ))}
    </div>
  );
}

/** Which part of the list this was, the way on, and how much there is to a page. */
export function PageFoot({ page, pageCount, pageSize, sizes, total, onPage, onPageSize, texts }) {
  const t = useT();
  const fmt = useFormat();
  if (!isPaged(total, sizes)) return null;
  const [from, to] = rangeOf(page, pageSize, total);
  return (
    <footer className={s.foot}>
      <span className={`${s.range} num`}>{t(`${texts}.range`, { from: fmt.number(from), to: fmt.number(to), total: fmt.number(total) })}</span>
      <Pagination page={page} pageCount={pageCount} onPage={onPage} />
      <Select size="sm" className={`${s.per} num`} value={pageSize} label={t(`${texts}.per`)} onChange={onPageSize}
        options={sizesFor(sizes, total, pageSize).map((n) => ({ value: n, label: n === 'all' ? t(`${texts}.all`) : t(`${texts}.nPer`, { n }) }))} />
    </footer>
  );
}

function Pagination({ page, pageCount, onPage }) {
  const t = useT();
  const narrow = useNarrow();
  if (pageCount <= 1) return null;
  return (
    <nav className={s.pager} aria-label={t('common.pages')}>
      <button type="button" className={s.arrow} disabled={page <= 1} onClick={() => onPage(page - 1)} aria-label={t('common.prev')}><Icon name="chevron-left" size={17} /></button>
      {numbersOf(page, pageCount, narrow).map((p) => (typeof p === 'string'
        ? <span key={p} className={s.gap}>…</span>
        : <button key={p} type="button" className={`${s.page} num`} aria-current={p === page ? 'page' : undefined} onClick={() => onPage(p)}>{p}</button>))}
      <button type="button" className={s.arrow} disabled={page >= pageCount} onClick={() => onPage(page + 1)} aria-label={t('common.next')}><Icon name="chevron-right" size={17} /></button>
    </nav>
  );
}
