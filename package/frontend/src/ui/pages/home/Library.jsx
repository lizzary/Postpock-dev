import { ViewTransition, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { useOverlays } from '../../../app/shell.jsx';
import { libraryActions, useDatabases, usePageOrder } from '../../../bridge/index.js';
import { Link, cameBack, navigate, paths } from '../../../app/router.jsx';
import { useT } from '../../../i18n/index.jsx';
import { about } from '../../lib/about.js';
import { useFormat } from '../../lib/format.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, IconButton, Select } from '../../components/controls.jsx';
import { DatabaseMark, DatabaseSelect } from '../../components/database.jsx';
import { Menu } from '../../components/Menu.jsx';
import { Popover, Portal } from '../../components/overlay.jsx';
import { Empty, StatusDot, toast } from '../../components/feedback.jsx';
import { stickTop } from '../../lib/stick.js';
import { isTouch, useNarrow } from '../../lib/useNarrow.js';
import { inOrder, moveAmong, useReorder } from '../../lib/useReorder.js';
import { Avatar, Picture } from '../../components/media.jsx';
import { PlatformMark } from '../../components/platform.jsx';
import { FirstSteps } from './FirstSteps.jsx';
import s from './Library.module.css';

const CARD_MIN = 190, GAP = 20; // compact overview cards
const SWIPED = 8;               // authors of a platform in the overview on a phone, where its row is swiped along
const norm = (x) => (x || '').normalize('NFKC').toLowerCase();
// the open tab and the chosen database survive a trip to an author page and back
const kept = (key, first) => ({ get: () => { try { return sessionStorage.getItem(key) || first; } catch { return first; } },
  set: (v) => { try { sessionStorage.setItem(key, v ?? ''); } catch { /* per-visit only */ } } });
const remembered = kept('postpock.ui.homeTab', 'all'), rememberedDatabase = kept('postpock.ui.homeDatabase', null);
let atHome = null;               // shows a platform on the home page while that is open
/** One platform on its own with its authors in view, on the home page. */
export function showPlatform(id) {
  if (atHome) { atHome(id); return; }
  remembered.set(id);
  rememberedDatabase.set(null);
  navigate(paths.home(), { to: '[data-library]' });
}
/** What the menu of a platform is about. g: a group of the library · here: it is open on its own · open(): show only it */
const platformOf = (g, open, here) => about({ type: 'platform', platform: g.platform, databaseId: g.databaseId, files: g.own.some((a) => a.postCount), here, open });
const TABS = 54, FIND = 54;     // px: the platform bar while the page is scrolled, and the row over it that goes with the page on a phone

/** The insertion line shown while dragging (in a portal: the sticky bars' backdrop filters would trap it). */
export function DropMarker({ marker }) {
  if (!marker) return null;
  return <Portal><span className={s.marker} style={{ left: marker.left, top: marker.top, width: marker.width, height: marker.height }} /></Portal>;
}

/** How many cards fit on one row of the library grid (`shown` re-attaches once the grid exists, e.g. after the empty state). */
function useColumns(ref, shown) {
  const [cols, setCols] = useState(4);
  useLayoutEffect(() => {
    if (!ref.current) return undefined;
    const ro = new ResizeObserver(([e]) => setCols(Math.max(1, Math.floor((e.contentRect.width + GAP) / (CARD_MIN + GAP)))));
    ro.observe(ref.current);
    return () => ro.disconnect();
  }, [ref, shown]);
  return cols;
}

/** onPlatform(id | null): one platform was opened on its own, or all of them again */
export function Library({ home, onPlatform }) {
  const t = useT();
  const { open } = useOverlays();
  const [tab, setTabState] = useState(remembered.get);
  const [query, setQuery] = useState('');
  const [wanted, setWanted] = useState(rememberedDatabase.get);
  const { list, several } = useDatabases();
  const database = several ? list.find((l) => l.id === wanted && l.available) : undefined, databaseId = database?.id;
  const setDatabase = (id) => { setWanted(id); rememberedDatabase.set(id); setQuiet(false); };
  // sort + custom author order, and the platform order: both change at once and save in the background
  const [view, setViewLocal] = usePageOrder(home.orderVersion, home.view);
  const setView = (patch) => {
    const active = new Set(home.authors.map((a) => a.id));
    const next = { ...view, ...patch };
    next.authorOrder = (next.authorOrder ?? []).filter((id) => active.has(id));
    setViewLocal(next);
    libraryActions.saveHomeView(next);
  };
  const [orderLocal, setOrderLocal] = usePageOrder(home.orderVersion);
  const platforms = useMemo(() => inOrder(home.platforms, orderLocal), [home.platforms, orderLocal]);
  const narrow = useNarrow();
  const covered = () => stickTop() + TABS;          // at the top of the window, by the bars
  const top = useRef(null);
  const body = useRef(null);
  const cols = useColumns(body, home.authors.length > 0 || home.platforms.some((p) => p.kind === 'custom'));

  const byPlatform = useMemo(() => {
    const ids = view.sort === 'custom' ? [...(view.authorOrder ?? []), ...home.authorOrders.recent] : home.authorOrders[view.sort];
    const groups = new Map();
    for (const author of inOrder(home.authors, ids)) {
      if (!groups.has(author.platformId)) groups.set(author.platformId, []);
      groups.get(author.platformId).push(author);
    }
    return groups;
  }, [home.authors, home.authorOrders, view.sort, view.authorOrder]);
  // all: everybody on it, which is what an order is kept for · own: those in the chosen database · shown: those of them that are looked for
  const groups = useMemo(() => {
    const q = norm(query.trim());
    return platforms.map((p) => {
      const all = byPlatform.get(p.id) ?? [], own = databaseId ? all.filter((a) => a.databaseId === databaseId) : all;
      const shown = q && !norm(p.name).includes(q) ? own.filter((a) => norm(a.name).includes(q) || norm(a.handle).includes(q)) : own;
      return { platform: p, databaseId, all, own, shown };
    }).filter((g) => g.own.length || (g.platform.kind === 'custom' && (!databaseId || g.platform.sources?.some((x) => x.databaseId === databaseId))));
  }, [byPlatform, platforms, query, databaseId]);

  const reorderPlatforms = (id, index) => {
    const full = moveAmong(platforms.map((p) => p.id), groups.map((g) => g.platform.id), id, index);
    setOrderLocal(full);
    libraryActions.setPlatformOrder(full);
  };
  const reorderAuthors = (platformId, ids) => {
    if (view.sort !== 'custom') toast(t('home.customOrder'), { icon: 'sort' });
    setView({ sort: 'custom', authorOrder: platforms.flatMap((p) => p.id === platformId ? ids : (byPlatform.get(p.id) ?? []).map((a) => a.id)) });
  };

  const current = groups.find((g) => g.platform.id === tab);
  useEffect(() => { if (tab !== 'all' && !current) setTabState('all'); }, [tab, current]);
  const alone = current?.platform.id ?? null;
  useEffect(() => { onPlatform(alone); }, [alone, onPlatform]);
  // where to land when going back to the overview: the platform you were on, at the height you left it
  const returnTo = useRef(null);
  const placing = useRef(false);                    // a tab was switched: place the page once the new content is in
  const [flash, setFlash] = useState(null);
  // back in the overview it is simply there again: its entrance stays off until you leave it (switching an
  // animation back on would replay it)
  const [quiet, setQuiet] = useState(cameBack);
  const setTab = (id) => {
    if (id === tab) return;
    if (id === 'all') returnTo.current = { id: tab, offset: returnTo.current?.id === tab ? returnTo.current.offset : covered() + 8 };
    else if (tab === 'all') returnTo.current = null;
    setTabState(id); remembered.set(id);
    setQuiet(id === 'all');
    placing.current = true;
  };
  const show = useRef(null);
  show.current = (id) => {
    if (!groups.some((g) => g.platform.id === id)) { setQuery(''); setDatabase(null); }
    setTab(id);
    window.scrollTo({ top: top.current.getBoundingClientRect().top + window.scrollY - stickTop() + (narrow ? FIND : 0) });
  };
  useEffect(() => { atHome = (id) => show.current(id); return () => { atHome = null; }; }, []);
  /** "See all" from the overview: remember where that platform sat on screen, so coming back puts it there again. */
  const seeAll = (id, el) => {
    const offset = Math.max(covered() + 8, el.getBoundingClientRect().top);
    setTab(id);
    returnTo.current = { id, offset };
  };
  useLayoutEffect(() => {
    if (!placing.current) return undefined;          // only after a switch — never on mount, so page restores win
    placing.current = false;
    const back = returnTo.current;
    if (tab !== 'all' || !back) {
      // another view of the library: start it right under the bars, if the page was further down
      const y = top.current.getBoundingClientRect().top + window.scrollY - stickTop() + (narrow ? FIND : 0);
      if (window.scrollY > y) window.scrollTo({ top: y });
      return undefined;
    }
    returnTo.current = null;
    const el = body.current?.querySelector(`[data-wing="${CSS.escape(back.id)}"]`);
    if (!el) return undefined;
    window.scrollTo({ top: el.getBoundingClientRect().top + window.scrollY - back.offset });
    setFlash(back.id);
    const id = setTimeout(() => setFlash(null), 1400);
    return () => clearTimeout(id);
  }, [tab]); // eslint-disable-line react-hooks/exhaustive-deps

  if (!home.authors.length && !groups.length) return <section className={s.library}><FirstSteps home={home} /></section>;

  const searching = !!query.trim();
  const visible = (current ? [current] : groups).filter((g) => g.shown.length || (!searching && (current || g.platform.kind === 'custom')));
  const total = groups.reduce((n, g) => n + g.shown.length, 0);
  const addAuthor = () => open('newAuthor', { platformId: alone ?? undefined, databaseId }), addPlatform = () => open('newPlatform', { databaseId });
  const page = about({ type: 'page', also: [[{ icon: 'user-plus', label: t('home.addAuthor'), onClick: addAuthor }, { icon: 'plus', label: t('home.addPlatform'), onClick: addPlatform }]] });
  return (
    <section className={s.library} {...page}>
      <div ref={top} data-library="" />
      <Navigator groups={groups} tab={tab} setTab={setTab} total={groups.reduce((n, g) => n + g.own.length, 0)} matched={searching ? total : null}
        database={several ? databaseId ?? null : undefined} setDatabase={setDatabase} onAdd={addPlatform}
        query={query} setQuery={setQuery} sort={view.sort} setSort={(sort) => setView({ sort })} onReorder={reorderPlatforms} />
      <div ref={body} className={s.wings} data-quiet={quiet}>
        {current
          ? <Wing group={current} full onReorder={reorderAuthors} onBack={() => setTab('all')} />
          : visible.map((g, gi) => <Wing key={g.platform.id} group={g} index={gi} limit={searching ? null : narrow ? SWIPED : cols} flash={flash === g.platform.id}
              onMore={(el) => seeAll(g.platform.id, el)} onReorder={reorderAuthors} />)}
        {!visible.length && (searching || !database ? <Empty compact title={t('picker.none')} />
          : <Empty compact title={t('home.emptyDatabase', { name: database.name })} action={<Button icon="user-plus" onClick={addAuthor}>{t('home.addAuthor')}</Button>} />)}
      </div>
    </section>
  );
}

/** Sticky platform tabs + the jump index, search, sort and "new platform". database: the chosen one, null for all of them, undefined when there is only one */
function Navigator({ groups, tab, setTab, total, matched, database, setDatabase, onAdd, query, setQuery, sort, setSort, onReorder }) {
  const t = useT();
  const strip = useRef(null);
  const indexBtn = useRef(null);
  const [edges, setEdges] = useState({ left: false, right: false });
  const [index, setIndex] = useState(false);
  const measure = () => { const el = strip.current; if (el) setEdges({ left: el.scrollLeft > 4, right: el.scrollLeft + el.clientWidth < el.scrollWidth - 4 }); };
  useLayoutEffect(() => {
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(strip.current);
    return () => ro.disconnect();
  }, [groups.length]);
  // bring the chosen tab into view by scrolling the strip only (scrollIntoView would move the page too)
  useEffect(() => {
    const el = strip.current, on = el?.querySelector('[data-on="true"]');
    if (!on) return;
    const pad = 40, left = on.offsetLeft - el.offsetLeft, right = left + on.offsetWidth;
    if (left < el.scrollLeft + pad) el.scrollTo({ left: left - pad, behavior: 'smooth' });
    else if (right > el.scrollLeft + el.clientWidth - pad) el.scrollTo({ left: right - el.clientWidth + pad, behavior: 'smooth' });
  }, [tab]);
  const nudge = (d) => strip.current.scrollBy({ left: d * strip.current.clientWidth * 0.7, behavior: 'smooth' });
  const drag = useReorder({ listRef: strip, scrollRef: strip, mode: 'row', axis: 'x', onDrop: onReorder });

  return (
    <div className={s.nav}>
      {/* "All" stays put while the platforms scroll beside it: the way back is always one click */}
      <button type="button" role="tab" aria-selected={tab === 'all'} data-on={tab === 'all'} className={`${s.tab} ${s.allTab}`} onClick={() => setTab('all')}>
        <span className={s.allMark}><Icon name="layers" size={12} /></span>{t('home.allPlatforms')}<span className={`${s.tabCount} num`}>{matched ?? total}</span>
      </button>
      <span className={s.tabSep} />
      <div className={s.tabsWrap} data-left={edges.left} data-right={edges.right}>
        {edges.left && <button type="button" className={`${s.edge} ${s.edgeL}`} onClick={() => nudge(-1)} aria-label={t('common.prev')}><Icon name="chevron-left" size={16} /></button>}
        <div ref={strip} className={s.tabs} role="tablist" onScroll={measure}>
          {groups.map((g) => (
            <button key={g.platform.id} type="button" role="tab" aria-selected={tab === g.platform.id} data-on={tab === g.platform.id} data-empty={matched != null && !g.shown.length}
              className={s.tab} onClick={() => setTab(g.platform.id)} {...drag.handle(g.platform.id)} {...platformOf(g, () => setTab(g.platform.id), tab === g.platform.id)}>
              <PlatformMark platform={g.platform} size={16} />{g.platform.name}
              <span className={`${s.tabCount} num`}>{matched != null ? g.shown.length : g.own.length}</span>
            </button>
          ))}
        </div>
        {edges.right && <button type="button" className={`${s.edge} ${s.edgeR}`} onClick={() => nudge(1)} aria-label={t('common.next')}><Icon name="chevron-right" size={16} /></button>}
      </div>
      <IconButton ref={indexBtn} icon="layers" label={t('home.platformIndex')} className={s.indexBtn} active={index} onClick={() => setIndex((v) => !v)} />
      <Popover open={index} onClose={() => setIndex(false)} anchor={indexBtn} placement="bottom-end" label={t('home.platformIndex')} trapFocus={false}>
        <PlatformIndex groups={groups} tab={tab} onPick={(id) => { setTab(id); setIndex(false); }} onReorder={onReorder} />
      </Popover>
      <DropMarker marker={drag.marker} />
      <span className={s.navSep} />
      <label className={s.find}>
        <Icon name="search" size={15} />
        <input value={query} onChange={(e) => setQuery(e.target.value)} placeholder={t('home.findAuthor')} spellCheck={false} />
        {query && <button type="button" onClick={() => setQuery('')} aria-label={t('common.clear')}><Icon name="close" size={12} /></button>}
      </label>
      {database !== undefined && <DatabaseSelect all size="sm" className={s.databases} value={database} onChange={setDatabase} />}
      <Select size="sm" icon="sort" className={s.sort} value={sort} onChange={setSort} label={t('author.sort.label')}
        options={['recent', 'name', 'posts', 'custom'].map((v) => ({ value: v, label: t(`home.sort.${v}`) }))} />
      <IconButton icon="plus" label={t('home.addPlatform')} className={s.addPlatform} onClick={onAdd} />
    </div>
  );
}

/** Every platform at a glance, searchable: the quickest way to one of dozens. */
function PlatformIndex({ groups, tab, onPick, onReorder }) {
  const t = useT();
  const [q, setQ] = useState('');
  const grid = useRef(null);
  const shown = groups.filter((g) => !q || norm(g.platform.name).includes(norm(q)));
  // reordering needs the whole list in view, so it pauses while a search narrows it
  const drag = useReorder({ listRef: grid, scrollRef: grid, mode: 'grid', axis: 'y', onDrop: onReorder, disabled: !!q });
  return (
    <div className={s.index}>
      <label className={s.indexSearch}>
        <Icon name="search" size={14} />
        <input value={q} onChange={(e) => setQ(e.target.value)} placeholder={t('home.findPlatform')} autoFocus={!isTouch()} />
      </label>
      <div ref={grid} className={s.indexGrid}>
        {shown.map((g) => (
          <button key={g.platform.id} type="button" className={s.indexItem} data-on={tab === g.platform.id} onClick={() => onPick(g.platform.id)} {...drag.handle(g.platform.id)} {...platformOf(g, () => onPick(g.platform.id), tab === g.platform.id)}>
            <PlatformMark platform={g.platform} size={22} />
            <span className={s.indexText}>
              <span className={s.indexName}>{g.platform.name}</span>
              <span className={s.indexMeta}>
                {t('home.authors', { n: g.own.length })}
                {g.platform.kind === 'builtin' && <StatusDot status={g.platform.connection} />}
              </span>
            </span>
          </button>
        ))}
      </div>
      {!q && <div className={s.indexHint}><Icon name="grip" size={13} />{t('home.dragHint')}</div>}
      <DropMarker marker={drag.marker} />
    </div>
  );
}

/** One platform: a header, then its authors (one row in the overview, which is swiped along on a phone; all of them on its own tab). */
function Wing({ group, full, limit, onMore, onBack, onReorder, flash, index = 0 }) {
  const t = useT();
  const { open } = useOverlays();
  const narrow = useNarrow(), swiped = narrow && !full;
  const gridRef = useRef(null);
  const { platform: p, databaseId, shown, own, all } = group;
  const cards = limit ? shown.slice(0, limit) : shown;
  const hidden = shown.length - cards.length;
  const files = own.some((a) => a.postCount);
  const toStats = () => navigate(paths.stats({ platformId: p.id })), toMultimedia = paths.multimedia({ platformId: p.id });
  const edit = () => open('editPlatform', { platform: p }), remove = () => open('delete', { platform: p, databaseId }), addAuthor = () => open('newAuthor', { platformId: p.id, databaseId });
  // a drop among the visible cards places the author next to the same neighbour in the full list
  const drag = useReorder({
    listRef: gridRef, scrollRef: swiped ? gridRef : undefined, mode: swiped ? 'row' : 'grid', axis: swiped ? 'x' : 'y', inset: { top: () => stickTop() + TABS },
    onDrop: (id, at) => onReorder(p.id, moveAmong(all.map((a) => a.id), cards.map((a) => a.id), id, at)),
  });
  return (
    <div className={`${s.wing} ${full ? s.full : ''}`} style={{ '--delay': `${Math.min(index, 8) * 50}ms` }} data-wing={p.id} data-flash={!!flash}>
      {full && onBack && (
        <button type="button" className={s.back} onClick={onBack}><Icon name="arrow-left" size={15} />{t('home.backToAll')}</button>
      )}
      <div className={s.wingHead} {...platformOf(group, onMore && (() => onMore(gridRef.current.closest('[data-wing]'))), full)}>
        <PlatformMark platform={p} size={full ? 30 : 24} />
        <h2 className={s.wingName}>{swiped && onMore && shown.length > 0 ? <button type="button" onClick={(e) => onMore(e.currentTarget.closest('[data-wing]'))}>{p.name}<Icon name="chevron-right" size={16} /></button> : p.name}</h2>
        <span className={`${s.wingMeta} num`}>{t('home.authors', { n: own.length })}</span>
        {p.kind === 'builtin'
          ? <span className={s.conn} data-status={p.connection}><StatusDot status={p.connection} /><span>{t(`status.${p.connection}`)}</span></span>
          : <span className={`${s.wingMeta} ${s.custom}`}>{t('status.custom')}</span>}
        {narrow ? (
          <Menu label={p.name} className={s.wingMenu} items={[
            { icon: 'user-plus', label: t('home.addAuthor'), onClick: addAuthor },
            files && { icon: 'multimedia', label: t('multimedia.title'), onClick: () => navigate(toMultimedia) },
            own.length > 0 && { icon: 'stats', label: t('stats.open'), onClick: toStats },
            { icon: 'edit', label: t('editor.editPlatform'), onClick: edit },
            { icon: 'trash', label: t('deletion.platform'), danger: true, onClick: remove },
          ]} />
        ) : (
          <span className={s.wingActions}>
            {own.length > 0 && <IconButton icon="stats" size="sm" label={t('stats.open')} className={s.editPlatform} onClick={toStats} />}
            <IconButton icon="edit" size="sm" label={t('editor.editPlatform')} className={s.editPlatform} onClick={edit} />
            <IconButton icon="trash" size="sm" label={t('deletion.platform')} className={`${s.editPlatform} ${s.deletePlatform}`} onClick={remove} />
            {files && <Link to={toMultimedia} className={full ? s.toMultimedia : s.textBtn}><Icon name="multimedia" size={full ? 17 : 15} /><span>{t('multimedia.title')}</span></Link>}
            <button type="button" className={s.textBtn} onClick={addAuthor}><Icon name="plus" size={14} /><span>{t('home.addAuthor')}</span></button>
            {hidden > 0 && <button type="button" className={s.more} onClick={(e) => onMore(e.currentTarget.closest('[data-wing]'))}>{t('home.seeAll', { n: shown.length })}<Icon name="arrow-right" size={14} /></button>}
          </span>
        )}
      </div>
      <div ref={gridRef} className={s.grid} data-swiped={swiped}>
        {cards.map((a, i) => <AuthorCard key={a.id} author={a} platform={p} index={i} compact={!full || narrow} drag={drag.handle(a.id)} />)}
        {swiped && hidden > 0 && <button type="button" className={s.allTile} onClick={(e) => onMore(e.currentTarget.closest('[data-wing]'))}><Icon name="arrow-right" size={20} /><span>{t('home.seeAll', { n: shown.length })}</span></button>}
        {(full || !shown.length) && (
          <button type="button" className={s.addTile} onClick={addAuthor}>
            <span className={s.addPlus}><Icon name="plus" size={22} /></span>
            <span>{t('home.addAuthor')}</span>
          </button>
        )}
      </div>
      <DropMarker marker={drag.marker} />
    </div>
  );
}

function AuthorCard({ author, platform, index, compact, drag }) {
  const t = useT();
  const fmt = useFormat();
  const narrow = useNarrow();
  return (
    <Link to={paths.author(author.id)} className={`${s.card} ${compact ? s.compact : ''}`} style={{ '--i': Math.min(index, 12) }} draggable={false} {...drag} {...about({ type: 'author', author, platform })}>
      <div className={s.coverWrap}>
        <ViewTransition name={`author-art-${author.id}`} share="morph">
          <Picture src={author.cover ?? author.banner} focus={author.cover ? null : author.coverFocus ?? { x: 0.5, y: 0.5 }} className={s.cover} />
        </ViewTransition>
      </div>
      <div className={s.body}>
        <Avatar src={author.avatar} name={author.name} size={compact ? 38 : 48} ring className={s.avatar} />
        <h3 className={s.name}>{author.name}</h3>
        <div className={s.foot}>
          <span className="num"><DatabaseMark id={author.databaseId} size={13} className={s.inDatabase} />{t('home.posts', { n: author.postCount })}</span>
          {author.lastPostAt && <span>{narrow ? fmt.relative(author.lastPostAt) : t('home.updated', { date: fmt.relative(author.lastPostAt) })}</span>}
        </div>
        {!compact && <p className={`${s.bio} clamp-2`}>{author.bio}</p>}
      </div>
    </Link>
  );
}
