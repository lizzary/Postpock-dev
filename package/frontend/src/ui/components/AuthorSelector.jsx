// Picking authors out of dozens of platforms with dozens of authors each.
//   layout 'split'   — platform column + author column + tray of the chosen ones (popovers, dialogs)
//   layout 'stacked' — collapsible platform sections in one column (narrow side panes, and everywhere on a phone)
// Search matches author names, IDs and platform names. Shift-click picks a range.
import { Fragment, useEffect, useMemo, useRef, useState } from 'react';
import { useT } from '../../i18n/index.jsx';
import { Icon } from '../icons/Icon.jsx';
import { isTouch, useNarrow } from '../lib/useNarrow.js';
import { Tick } from './controls.jsx';
import { LibraryMark, LibraryTag } from './library.jsx';
import { Avatar } from './media.jsx';
import { PlatformMark } from './platform.jsx';
import s from './AuthorSelector.module.css';

const norm = (x) => (x || '').normalize('NFKC').toLowerCase();
const tickState = (n, total) => (!n ? 'off' : n === total ? 'on' : 'mixed');

/** → [{ p, all, shown, usable, others: { all, shown, usable } | null }]: the authors of every platform, and of those the ones that are set apart */
function useGroups(authors, platforms, query, isDisabled, apart, showEmpty, byAccount) {
  return useMemo(() => {
    const q = norm(query.trim());
    return platforms.map((p) => {
      const own = authors.filter((a) => (byAccount ? a.account : a.platformId) === p.id), platformHit = q && norm(p.name).includes(q);
      const found = !q || platformHit ? own : own.filter((a) => norm(a.name).includes(q) || norm(a.handle).includes(q));
      const those = (is) => ({ all: own.filter(is), shown: found.filter(is), usable: own.filter((a) => is(a) && !isDisabled?.(a)) });
      const both = !!apart && own.some(apart.is) && !own.every(apart.is);
      return { p, ...those(both ? (a) => !apart.is(a) : () => true), others: both ? those(apart.is) : null, listed: own.length ? found.length > 0 : showEmpty && (!q || platformHit) };
    }).filter((g) => g.listed);
  }, [authors, platforms, query, isDisabled, apart, showEmpty, byAccount]);
}

/**
 * For the stacked layout: showEmpty: platforms without anybody are there as well · apart: { is(author), label }: those come after the others of
 * their platform, under a line that unfolds, and the tick of the platform is not about them. Where there is nobody else they are simply listed ·
 * reveal: { ids: of platforms, others: unfold those that are set apart too, n }: opened whenever n is another
 * byAccount: the platforms are accounts (see api.sync.scope): each belongs to one library, and stands under its name
 * authorMark(author): what stands after a name · authorProps(author), platformProps(platform): for a row, or the head of a section
 */
export function AuthorSelector({ authors, platforms, value, onChange, layout = 'split', isDisabled, platformAside, platformProps, authorMeta, authorMark, authorProps, apart, showEmpty, reveal, byAccount, autoFocus, className }) {
  const t = useT();
  const narrow = useNarrow();
  const [query, setQuery] = useState('');
  const groups = useGroups(authors, platforms, query, isDisabled, apart, showEmpty, byAccount);
  const chosen = useMemo(() => new Set(value), [value]);
  const mixed = useMemo(() => !byAccount && new Set(authors.map((a) => a.databaseId)).size > 1, [authors, byAccount]);
  const last = useRef(null);

  const setMany = (ids, on) => {
    const next = new Set(chosen);
    for (const id of ids) (on ? next.add(id) : next.delete(id));
    onChange([...next]);
  };
  // a click toggles one author; shift extends from the last one within the visible order
  const clickAuthor = (e, a, order) => {
    if (isDisabled?.(a)) return;
    if (e.shiftKey && last.current) {
      const i = order.indexOf(last.current), j = order.indexOf(a.id);
      if (i >= 0 && j >= 0) {
        setMany(order.slice(Math.min(i, j), Math.max(i, j) + 1).filter((id) => !isDisabled?.(authors.find((x) => x.id === id))), true);
        last.current = a.id;
        return;
      }
    }
    setMany([a.id], !chosen.has(a.id));
    last.current = a.id;
  };

  const search = (
    <label className={s.search}>
      <Icon name="search" size={15} />
      <input value={query} onChange={(e) => setQuery(e.target.value)} placeholder={t('picker.search')} autoFocus={autoFocus && !isTouch()} spellCheck={false} enterKeyHint="search" />
      {query && <button type="button" onClick={() => setQuery('')} aria-label={t('common.clear')}><Icon name="close" size={13} /></button>}
    </label>
  );
  const row = (a, order) => {
    const off = isDisabled?.(a), mark = authorMark?.(a);
    const name = <><span className={s.authorName}>{a.name}</span>{mixed && <LibraryMark id={a.databaseId} size={12} />}{mark}</>;
    return (
      <button key={a.id} type="button" role="checkbox" aria-checked={chosen.has(a.id)} disabled={off} className={s.author} data-on={chosen.has(a.id)}
        onClick={(e) => clickAuthor(e, a, order)} {...authorProps?.(a)}>
        <Tick state={chosen.has(a.id) ? 'on' : 'off'} size={16} />
        <Avatar src={a.avatar} name={a.name} size={26} />
        <span className={s.authorText}>
          <span className={s.marked}>{name}</span>
          {authorMeta ? authorMeta(a) : a.postCount != null && <span className={s.authorMeta}>{t('home.posts', { n: a.postCount })}</span>}
        </span>
      </button>
    );
  };
  const groupTick = (g) => {
    const n = g.usable.filter((a) => chosen.has(a.id)).length;
    return (
      <span role="checkbox" aria-checked={n === g.usable.length && n > 0} tabIndex={g.usable.length ? 0 : -1} className={s.groupTick} data-off={!g.usable.length}
        onClick={(e) => { e.stopPropagation(); if (g.usable.length) setMany(g.usable.map((a) => a.id), n !== g.usable.length); }}
        onKeyDown={(e) => { if ((e.key === ' ' || e.key === 'Enter') && g.usable.length) { e.preventDefault(); e.stopPropagation(); setMany(g.usable.map((a) => a.id), n !== g.usable.length); } }}>
        <Tick state={tickState(n, g.usable.length)} size={16} />
      </span>
    );
  };

  if (layout === 'stacked' || narrow) return <Stacked {...{ t, groups, chosen, query, search, row, groupTick, platformAside, platformProps, apart, reveal, byAccount, className, alone: layout !== 'stacked', onClear: () => onChange([]) }} />;
  return <Split {...{ t, groups, chosen, query, search, row, groupTick, platformAside, className, authors, onChange, setMany, isDisabled }} />;
}

function Split({ t, groups, chosen, query, search, row, groupTick, platformAside, className, authors, onChange, setMany, isDisabled }) {
  const [focus, setFocus] = useState('all');
  const list = useRef(null);
  useEffect(() => { list.current?.scrollTo(0, 0); }, [focus, query]);
  const focused = focus === 'all' ? groups : groups.filter((g) => g.p.id === focus);
  const visible = focused.flatMap((g) => g.shown);
  const order = visible.map((a) => a.id);
  const total = groups.reduce((n, g) => n + g.shown.length, 0);
  const picked = authors.filter((a) => chosen.has(a.id));
  const visibleUsable = visible.filter((a) => !isDisabled?.(a));
  const nVis = visibleUsable.filter((a) => chosen.has(a.id)).length;
  useEffect(() => { if (focus !== 'all' && !groups.some((g) => g.p.id === focus)) setFocus('all'); }, [groups, focus]);

  return (
    <div className={`${s.split} ${className ?? ''}`}>
      <div className={s.top}>{search}</div>
      <div className={s.cols}>
        <ul className={s.platforms} role="listbox" aria-label={t('picker.platforms')}>
          <li>
            <button type="button" className={s.platform} data-on={focus === 'all'} onClick={() => setFocus('all')}>
              <span className={s.allMark}><Icon name="layers" size={13} /></span>
              <span className={s.platformName}>{t('picker.all')}</span>
              <span className={`${s.count} num`}>{chosen.size ? `${chosen.size}/` : ''}{total}</span>
            </button>
          </li>
          {groups.map((g) => {
            const n = g.all.filter((a) => chosen.has(a.id)).length;
            return (
              <li key={g.p.id} className={s.platformItem}>
                <button type="button" className={s.platform} data-on={focus === g.p.id} onClick={() => setFocus(g.p.id)}>
                  {groupTick(g)}
                  <PlatformMark platform={g.p} size={16} />
                  <span className={s.platformName}>{g.p.name}</span>
                  <span className={`${s.count} num`} data-some={n > 0}>{n ? `${n}/` : ''}{query ? g.shown.length : g.all.length}</span>
                </button>
              </li>
            );
          })}
          {!groups.length && <li className={s.none}>{t('picker.none')}</li>}
        </ul>
        <div ref={list} className={s.authors}>
          <div className={s.listHead}>
            <span className={s.listTitle}>{focus === 'all' ? t('picker.all') : groups.find((g) => g.p.id === focus)?.p.name}</span>
            {platformAside && focus !== 'all' && platformAside(groups.find((g) => g.p.id === focus)?.p)}
            <span className={s.listActions}>
              <button type="button" disabled={!visibleUsable.length || nVis === visibleUsable.length} onClick={() => setMany(visibleUsable.map((a) => a.id), true)}>{t('common.selectAll')}</button>
              <button type="button" disabled={!nVis} onClick={() => setMany(visibleUsable.map((a) => a.id), false)}>{t('common.selectNone')}</button>
            </span>
          </div>
          {focused.map((g) => (
            <section key={g.p.id}>
              {focus === 'all' && (
                <div className={s.subhead}>
                  <PlatformMark platform={g.p} size={14} />
                  <span>{g.p.name}</span>
                  {platformAside?.(g.p)}
                </div>
              )}
              <div className={s.grid}>{g.shown.map((a) => row(a, order))}</div>
            </section>
          ))}
          {!visible.length && <div className={s.none}>{t('picker.none')}</div>}
        </div>
      </div>
      <div className={s.tray} data-empty={!picked.length}>
        <span className={`${s.trayCount} num`}>{t('picker.selected', { n: picked.length })}</span>
        <div className={s.trayChips}>
          {picked.map((a) => (
            <button key={a.id} type="button" className={s.chip} onClick={() => setMany([a.id], false)} title={t('common.remove')}>
              <Avatar src={a.avatar} name={a.name} size={16} />{a.name}<Icon name="close" size={11} />
            </button>
          ))}
        </div>
        {picked.length > 0 && <button type="button" className={s.clear} onClick={() => onChange([])}>{t('common.clear')}</button>}
      </div>
    </div>
  );
}

/** What is open are sections, by the id of their platform, and those that are set apart in one of them. */
const othersOf = (id) => `${id}+`;

/** alone: it is not in a pane that gives it its height */
function Stacked({ t, groups, chosen, query, search, row, groupTick, platformAside, platformProps, apart, reveal, byAccount, className, alone, onClear }) {
  // sections open where something is chosen; searching opens every match
  const withChosen = () => {
    const has = (part) => !!part?.all.some((a) => chosen.has(a.id));
    return new Set(groups.flatMap((g) => [...(has(g) || has(g.others) ? [g.p.id] : []), ...(has(g.others) ? [othersOf(g.p.id)] : [])]));
  };
  const [open, setOpen] = useState(withChosen);
  // the first time something is chosen from outside (e.g. preselected by the page), reveal it
  const revealed = useRef(chosen.size > 0);
  useEffect(() => {
    if (revealed.current || !chosen.size) return;
    revealed.current = true;
    setOpen(withChosen());
  }, [chosen, groups]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { if (reveal) setOpen((cur) => new Set([...cur, ...reveal.ids, ...(reveal.others ? reveal.ids.map(othersOf) : [])])); }, [reveal?.n]); // eslint-disable-line react-hooks/exhaustive-deps
  const toggle = (id) => setOpen((cur) => { const n = new Set(cur); if (n.has(id)) n.delete(id); else n.add(id); return n; });
  const unfolds = (id, isOpen) => ({ role: 'button', tabIndex: 0, 'aria-expanded': isOpen, onClick: () => toggle(id), onKeyDown: (e) => { if (e.key === 'Enter' && e.target === e.currentTarget) toggle(id); } });
  const count = (part) => { const n = part.all.filter((a) => chosen.has(a.id)).length; return <span className={`${s.count} num`} data-some={n > 0}>{n ? `${n}/` : ''}{part.all.length}</span>; };
  const order = groups.flatMap((g) => [...g.shown, ...(g.others?.shown ?? [])].map((a) => a.id));
  return (
    <div className={`${s.stacked} ${className ?? ''}`} data-alone={alone}>
      <div className={s.top}>{search}</div>
      <div className={s.sections}>
        {groups.map((g, i) => {
          const { id, name, databaseId } = g.p, isOpen = !!query || open.has(id), othersOpen = !!query || open.has(othersOf(id)), nobody = !g.all.length;
          return (
            <Fragment key={id}>
            {byAccount && databaseId !== groups[i - 1]?.p.databaseId && <LibraryTag id={databaseId} className={s.library} />}
            <section className={s.section} data-open={isOpen && !nobody}>
              <div className={s.sectionHead} data-empty={nobody} {...(nobody ? null : unfolds(id, isOpen))} {...platformProps?.(g.p)}>
                {groupTick(g)}
                <PlatformMark platform={g.p} size={18} />
                <span className={s.platformName}>{name}</span>
                {!nobody && count(g)}
                {platformAside?.(g.p)}
                {!nobody && <Icon name="chevron-down" size={15} className={s.chev} />}
              </div>
              {isOpen && !nobody && (
                <div className={s.sectionBody}>
                  {g.shown.map((a) => row(a, order))}
                  {g.others?.shown.length > 0 && (
                    <>
                      <div className={s.apart} data-open={othersOpen} {...unfolds(othersOf(id), othersOpen)}>{groupTick(g.others)}<span>{apart.label}</span>{count(g.others)}<Icon name="chevron-down" size={14} className={s.chev} /></div>
                      {othersOpen && g.others.shown.map((a) => row(a, order))}
                    </>
                  )}
                </div>
              )}
            </section>
            </Fragment>
          );
        })}
        {!groups.length && <div className={s.none}>{t('picker.none')}</div>}
      </div>
      {chosen.size > 0 && (
        <div className={s.stackFoot}>
          <span className="num">{t('picker.selected', { n: chosen.size })}</span>
          <button type="button" className={s.clear} onClick={onClear}>{t('common.clear')}</button>
        </div>
      )}
    </div>
  );
}
