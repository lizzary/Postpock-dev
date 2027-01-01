import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { isWithin } from '../../../bridge/index.js';
import { useOverlays } from '../../../app/shell.jsx';
import { useT } from '../../../i18n/index.jsx';
import { about } from '../../lib/about.js';
import { useFormat } from '../../lib/format.js';
import { scrollsUnlessHeld } from '../../lib/hold.js';
import { fadeAway } from '../../lib/motion.js';
import { useGlide } from '../../lib/useGlide.js';
import { isTouch, useSlim, useSmall } from '../../lib/useNarrow.js';
import { useRowPicking } from '../../lib/useRowPicking.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, Chip, Tick } from '../../components/controls.jsx';
import { useToastsAbove } from '../../components/feedback.jsx';
import { DatabaseMark } from '../../components/database.jsx';
import { Avatar } from '../../components/media.jsx';
import { Popover, Tooltip } from '../../components/overlay.jsx';
import { AuthorSelector } from '../../components/AuthorSelector.jsx';
import { PostStrip } from '../../components/PostStrip.jsx';
import { AddOptionsButton } from '../indexing/AddOptions.jsx';
import { useUpdating } from '../updates/updateHooks.js';
import { useRangeName } from './RangePicker.jsx';
import { NOW_AND_THEN, STATUSES, belongsTo, canIgnore, canRestore, canSync, canUpdate, modifiedOf, useChanged, useIgnoring, useSaving, useStatusCounts, useStatusName } from './syncHooks.js';
import s from './SyncSheet.module.css';

const tickState = (n, total) => (n === 0 ? 'off' : n === total ? 'on' : 'mixed');
const FEW = 400;                 // rows that can still be measured one by one when the others close a gap
const FEW_ENOUGH = 100;          // posts of a period that are shown without unfolding their authors first
const BATCH = 32;

// The scrolling ancestor changes between desktop, tablet and phone. Observe
// through all of them, keeping a little extra room for drag selection.
function watchBatches() {
  const listeners = new Map();
  const observer = new IntersectionObserver((entries) => {
    for (const entry of entries) listeners.get(entry.target)?.(entry.isIntersecting);
  }, { scrollMargin: '600px 0px' });
  return (box, setNear) => {
    listeners.set(box, setNear);
    observer.observe(box);
    return () => { observer.unobserve(box); listeners.delete(box); };
  };
}

function Batch({ watch, items, start, children }) {
  const box = useRef(null);
  const [near, setNear] = useState(false);
  const [focused, setFocused] = useState(false);
  useEffect(() => watch(box.current, setNear), [watch]);
  const end = Math.min(items.length, start + BATCH);
  return (
    <div ref={box} className={s.batch} style={{ '--count': end - start }}
      onFocus={() => setFocused(true)} onBlur={() => setFocused(false)}>
      {(near || focused) && items.slice(start, end).map(children)}
    </div>
  );
}

function Rows({ watch, items, children }) {
  if (!watch) return items.map(children);
  return Array.from({ length: Math.ceil(items.length / BATCH) }, (_, i) => (
    <Batch key={i} watch={watch} items={items} start={i * BATCH}>{children}</Batch>
  ));
}

/**
 * What the chosen authors have posted, as it was last fetched: pick posts to sync, to update, or to ignore. Nothing that is
 * saved changes from here: an update is fetched first and then shown in a window of its own, where it is confirmed.
 * A post that was modified here has a status like any other, and a mark of its own with it: the colour of the status, but
 * hatched.
 * Built for many authors: groups fold away (their header still shows counts and the timeline), an author filter narrows
 * the list, and bulk tools work at every level — author ticks, shift-click ranges, press-and-drag, timeline drags. What can be done with
 * a post, with all that are picked and with an author is in the menu of the right mouse button too.
 * period: { range, days }, when the last fetch was about certain days: then their posts are listed and nothing else, until the others are wanted as well
 * onFetch(author ids): fetch the lists of these authors again, canFetch(author)
 */
export function PostList({ lists: read, platforms, show, period, onFetch, canFetch }) {
  const t = useT();
  const fmt = useFormat();
  const narrow = useSmall(), tight = useSlim() || narrow;
  const save = useSaving();
  const { fetch, review } = useUpdating();
  const { close } = useOverlays();
  const body = useRef(null), bar = useRef(null);
  useToastsAbove(bar);
  const [selected, setSelected] = useState(() => new Set());
  const setMany = (keys, on) => setSelected((cur) => { const n = new Set(cur); for (const k of keys) (on ? n.add(k) : n.delete(k)); return n; });
  const leaving = useRef(null);
  const { lists: every, ignore } = useIgnoring(read, (items, on) => { leaving.current(items, on); setMany(items.map((i) => i.key), false); });
  const [mixed, setMixed] = useState(null);               // the period for which the other posts are listed as well
  const days = period && period !== mixed ? period.days : null;
  const lists = useMemo(() => (days ? every.map((l) => ({ ...l, items: l.items.filter((i) => isWithin(days, i.publishedAt)), all: l.items })) : every), [every, days]);
  const nameOf = useRangeName();
  const counts = useStatusCounts(lists);
  const statusName = useStatusName(), changed = useChanged();
  const [picked, setFilter] = useState(counts.unsynced ? 'unsynced' : 'all');
  // there is none left of what was picked: of modified posts the status they were part of remains, of the others the whole list
  const filter = counts[picked] || !(picked.endsWith('+') || NOW_AND_THEN.has(picked)) ? picked : picked.endsWith('+') ? picked.slice(0, -1) : counts.unsynced ? 'unsynced' : 'all';
  useEffect(() => { if (show) setFilter(show.filter); }, [show]);
  const [query, setQuery] = useState('');
  const [focus, setFocus] = useState([]);
  const [open, setOpen] = useState(() => new Set(lists.length <= 3 ? lists.map((l) => l.author.id) : []));
  // of a new period what is still to be synced is listed, and as long as that is little nobody has to be unfolded for it
  useLayoutEffect(() => {
    if (!period) return;
    const posts = every.flatMap((l) => l.items.filter((i) => isWithin(period.days, i.publishedAt)));
    setFilter(posts.some((i) => i.status === 'unsynced') ? 'unsynced' : 'all');
    if (posts.length <= FEW_ENOUGH) setOpen((cur) => new Set([...cur, ...posts.map((i) => i.authorId)]));
  }, [period]); // eslint-disable-line react-hooks/exhaustive-deps
  const [picking, setPicking] = useState(false);
  const focusBtn = useRef(null);

  const byKey = useMemo(() => new Map(lists.flatMap((l) => l.items.map((i) => [i.key, i]))), [lists]);
  const q = query.trim().toLowerCase();
  const narrowed = !!q || focus.length > 0;
  const groups = useMemo(() => {
    const matches = belongsTo(filter);
    return lists.filter((l) => !focus.length || focus.includes(l.author.id)).map((l) => {
      const shown = l.items.filter((i) => matches(i) && (!q || i.title.toLowerCase().includes(q)));
      return { ...l, shown, keys: shown.map((i) => i.key), unsynced: l.items.filter((i) => i.status === 'unsynced') };
    }).filter((g) => g.shown.length || (filter === 'all' && !q && !days));
  }, [lists, focus, filter, q, days]);
  const reveal = narrowed && groups.length <= 6;
  const isOpen = (id) => open.has(id) || reveal;
  const allOpen = groups.length > 0 && groups.every((g) => isOpen(g.author.id));
  const unfoldAll = () => setOpen(allOpen ? new Set() : new Set(groups.map((g) => g.author.id)));

  const toggleOpen = (id) => setOpen((cur) => { const n = new Set(cur); if (n.has(id)) n.delete(id); else n.add(id); return n; });
  // Selection and range gestures always use the complete order, including offscreen rows.
  const order = useMemo(() => groups.flatMap((g) => reveal || open.has(g.author.id) ? g.keys : []), [groups, reveal, open]);
  const long = order.length > FEW;
  const watch = useMemo(() => long ? watchBatches() : null, [long]);
  const row = useRowPicking({ order, isOn: (key) => selected.has(key), set: setMany });
  // what is ignored leaves this list, unless everything is listed
  const holdPlaces = useGlide(body, '[data-pick]', order);
  leaving.current = (items, on) => {
    if (!body.current || long || items.length > FEW) return;      // a batch can include folded groups
    if (filter !== 'all' && on !== (filter === 'ignored')) for (const { key } of items) fadeAway(body.current.querySelector(`[data-pick="${CSS.escape(key)}"]`), body.current.closest('[role="dialog"]'));
    holdPlaces();
  };

  const chosen = [...selected].map((k) => byKey.get(k)).filter(Boolean);
  const live = new Set(lists.filter((l) => canFetch(l.author)).map((l) => l.author.id));
  const syncable = (i) => live.has(i.authorId) && canSync(i);
  const updatable = (i) => live.has(i.authorId) && canUpdate(i);
  const restorable = (i) => live.has(i.authorId) && canRestore(i);
  const forSync = chosen.filter(syncable), forUpdate = chosen.filter(updatable), forRestoring = chosen.filter(restorable), forIgnoring = chosen.filter(canIgnore), ignored = chosen.filter((i) => i.ignored);
  /** Afterwards nothing is picked any more, unless it was done with a post that was not. */
  const run = async (send, posts) => { if (await send(posts) && posts.some((i) => selected.has(i.key))) setSelected(new Set()); };
  const sync = (posts) => run(save, posts), update = (posts) => run(fetch, posts), restore = (posts) => run((some) => fetch(some, { restore: true }), posts);
  const unsyncedIn = (some) => some.flatMap((g) => g.unsynced);
  const listAuthors = lists.map((l) => ({ ...l.author, postCount: l.items.length }));
  const authorOf = (i) => lists.find((l) => l.author.id === i.authorId)?.author;
  const platformOf = (author) => platforms.find((p) => p.id === author.platformId);
  const focusLabel = !focus.length ? t('picker.allAuthors')
    : focus.length === 1 ? lists.find((l) => l.author.id === focus[0])?.author.name : t('picker.authorsCount', { n: focus.length });

  // ---------------------------------------------------------------- what the menus are about
  const leave = () => close('sync');
  const ignoring = (items) => [
    items.some(canIgnore) && { icon: 'eye-off', label: items.length > 1 ? t('sync.ignoreN', { n: items.filter(canIgnore).length }) : t('sync.ignoreThis'), onClick: () => ignore(items.filter(canIgnore), true) },
    items.some((i) => i.ignored) && { icon: 'eye', label: items.length > 1 ? t('sync.heedN', { n: items.filter((i) => i.ignored).length }) : t('sync.heed'), onClick: () => ignore(items.filter((i) => i.ignored), false) },
  ];
  /** One post, or with several picked all of those. What is in the library has the menu of a post, and this with it. */
  const postMenu = (i) => {
    if (selected.size > 1 && selected.has(i.key)) {
      const parts = STATUSES.map((st) => [st, chosen.filter((x) => x.status === st).length]).filter(([, n]) => n);
      return {
        type: 'listed', look: <Icon name="select" size={24} />, title: t('sync.selected', { n: chosen.length }), sub: parts.map(([st, n]) => t('sync.mixed', { n, status: t(`sync.statuses.${st}`).toLowerCase() })).join(' · '),
        also: [
          [forSync.length > 0 && { icon: 'sync', label: t('sync.syncN', { n: forSync.length }), onClick: () => sync(forSync) }, forUpdate.length > 0 && { icon: 'changes', label: t('sync.updateN', { n: forUpdate.length }), onClick: () => update(forUpdate) }, forRestoring.length > 0 && { icon: 'history', label: t('sync.restoreN', { n: forRestoring.length }), onClick: () => restore(forRestoring) }],
          ignoring(chosen), [{ icon: 'close', label: t('common.selectNone'), onClick: () => setSelected(new Set()) }],
        ],
      };
    }
    const author = authorOf(i), platform = platformOf(author);
    const also = [
      [
        i.status === 'updated' && { icon: 'changes', label: t('updates.reviewThis'), onClick: () => review(i) },
        syncable(i) && { icon: 'sync', label: t('sync.syncThis'), onClick: () => sync([i]) },
        updatable(i) && { icon: i.status === 'updated' ? 'refresh' : 'changes', label: t(i.status === 'updated' ? 'updates.again' : 'sync.updateThis'), onClick: () => update([i]) },
        restorable(i) && { icon: 'history', label: t('sync.restoreThis'), onClick: () => restore([i]) },
      ],
      ignoring([i]),
      [!selected.has(i.key) && { icon: 'select', label: t('multimedia.select'), onClick: () => setMany([i.key], true) }, i.url && { icon: 'arrow-up-right', label: t('author.openOn', { platform: platform.name }), onClick: () => window.open(i.url, '_blank', 'noreferrer') }],
    ];
    return i.postId ? { type: 'post', post: { id: i.postId, title: i.title }, leave, also } : { type: 'listed', platform, title: i.title, sub: `${author.name} · ${statusName(i)}`, also };
  };
  const authorMenu = (g) => {
    const { author } = g, platform = platformOf(author), open = unsyncedIn([g]), n = open.length;
    const also = [
      [canFetch(author) && { icon: 'fetch-list', label: t('sync.fetch'), onClick: () => onFetch([author.id]) }],
      [
        n > 0 && { icon: 'select', label: t('sync.selectNotSynced', { n }), onClick: () => { setMany(open.map((i) => i.key), true); setOpen((cur) => new Set([...cur, author.id])); } },
        n > 0 && { icon: 'eye-off', label: t('sync.ignoreAll', { n }), onClick: () => ignore(open, true) },
      ],
    ];
    return author.inLibrary ? { type: 'author', author, platform, at: 'sync', leave, also } : { type: 'listed', look: <Avatar src={author.avatar} name={author.name} size={40} />, title: author.name, sub: platform.name, also };
  };
  const listMenu = () => ({
    type: 'listed', here: true,
    also: [
      [counts.unsynced > 0 && { icon: 'select', label: t('sync.selectNotSynced', { n: unsyncedIn(groups).length }), onClick: () => setMany(unsyncedIn(groups).map((i) => i.key), true) }, chosen.length > 0 && { icon: 'close', label: t('common.selectNone'), onClick: () => setSelected(new Set()) }],
      [groups.length > 0 && { icon: allOpen ? 'chevron-up' : 'chevron-down', label: t(allOpen ? 'sync.collapseAll' : 'sync.expandAll'), onClick: unfoldAll }, lists.some((l) => canFetch(l.author)) && { icon: 'fetch-list', label: t('sync.fetch'), onClick: () => onFetch() }],
    ],
  });

  const chip = (st) => {
    const part = modifiedOf(st);
    return (
      <span key={st} className={s.chips} data-of={st}>
        <Tooltip label={st === 'all' ? null : t(`sync.means.${st}`)}>
          <Chip selected={filter === st} onClick={() => setFilter(st)} count={counts[st]}>
            {st !== 'all' && <span className={s.legend} data-status={st} />}{t(`sync.statuses.${st}`)}
          </Chip>
        </Tooltip>
        {counts[part] > 0 && (
          <Tooltip label={t(`sync.substatuses.${st}`)}>
            <Chip selected={filter === part} onClick={() => setFilter(part)} count={counts[part]}>
              <span className={s.legend} data-status={st} data-modified="true" />{t('sync.modified')}
            </Chip>
          </Tooltip>
        )}
      </span>
    );
  };
  const aside = (
    <>
      {forIgnoring.length > 0 && <Button variant="ghost" size={narrow ? 'sm' : 'md'} icon="eye-off" onClick={() => ignore(forIgnoring, true)}>{t('sync.ignoreN', { n: forIgnoring.length })}</Button>}
      {ignored.length > 0 && <Button variant="ghost" size={narrow ? 'sm' : 'md'} icon="eye" onClick={() => ignore(ignored, false)}>{t('sync.heedN', { n: ignored.length })}</Button>}
      {forRestoring.length > 0 && <Button variant="ghost" size={narrow ? 'sm' : 'md'} icon="history" onClick={() => restore(forRestoring)}>{t('sync.restoreN', { n: forRestoring.length })}</Button>}
    </>
  );
  return (
    <section className={s.listPane} {...about(listMenu)}>
      <div className={s.listHead}>
        <div className={s.headRow}>
          <div className={s.paneTitle}><span className={s.step}>2</span>{t('sync.list')}</div>
          <span className={`${s.headMeta} num`}>{t('picker.authorsCount', { n: lists.length })} · {t('home.posts', { n: counts.all })}</span>
          <span className={s.headTools}>
            <label className={s.search}>
              <Icon name="search" size={14} />
              <input value={query} onChange={(e) => setQuery(e.target.value)} placeholder={t('sync.filter')} />
            </label>
            <button ref={focusBtn} type="button" className={s.focusBtn} data-on={focus.length > 0} onClick={() => setPicking((v) => !v)} aria-expanded={picking}>
              <Icon name="user" size={14} /><span>{focusLabel}</span><Icon name="chevron-down" size={13} />
            </button>
            {focus.length > 0 && <button type="button" className={s.textBtn} onClick={() => setFocus([])}>{t('common.clear')}</button>}
            <button type="button" className={s.textBtn} onClick={unfoldAll}>
              <Icon name={allOpen ? 'chevron-up' : 'chevron-down'} size={13} />{allOpen ? t('sync.collapseAll') : t('sync.expandAll')}
            </button>
          </span>
        </div>
        <div className={s.statusBar} role="group">
          {STATUSES.flatMap((st) => {
            const part = modifiedOf(st), hatched = counts[part];
            return [
              counts[st] > hatched && <button key={st} type="button" className={s.seg} data-status={st} data-on={filter === st} style={{ flexGrow: counts[st] - hatched }}
                onClick={() => setFilter(filter === st ? 'all' : st)} aria-label={`${t(`sync.statuses.${st}`)} ${counts[st]}`} />,
              hatched > 0 && <button key={part} type="button" className={s.seg} data-status={st} data-modified="true" data-on={filter === st || filter === part} style={{ flexGrow: hatched }}
                onClick={() => setFilter(filter === part ? 'all' : part)} aria-label={`${t(`sync.substatuses.${st}`)} ${hatched}`} />,
            ];
          })}
        </div>
        <div className={s.filters}>
          {period && (
            <Tooltip label={t('sync.range.only')}>
              <Chip icon="calendar" selected={!!days} className={s.period} onClick={() => setMixed(days ? period : null)}>{nameOf(period.range)}</Chip>
            </Tooltip>
          )}
          {['all', 'unsynced', 'synced', 'updated'].map(chip)}
          {/* what is not on both sides any more, or not wanted: where there is no room beside the others they go on a line of their own together */}
          <span className={s.rest}>{['only', 'expired', 'ignored'].filter((st) => counts[st] > 0 || !NOW_AND_THEN.has(st)).map(chip)}</span>
        </div>
      </div>
      <Popover open={picking} onClose={() => setPicking(false)} anchor={focusBtn} placement="bottom-end" trapFocus={false} label={t('picker.authors')}>
        <AuthorSelector authors={listAuthors} platforms={platforms} value={focus} onChange={setFocus} autoFocus />
      </Popover>

      <div ref={(el) => { body.current = el; return scrollsUnlessHeld(el); }} className={s.listBody}>
        {/* a finger can't point at a status to be told what it means */}
        {isTouch() && filter !== 'all' && <p className={s.meaning}>{t(filter.endsWith('+') ? `sync.substatuses.${filter.slice(0, -1)}` : `sync.means.${filter}`)}</p>}
        {counts.all > 0 && !groups.length && <div className={s.noneHere}>{t('sync.noneInFilter')}</div>}
        {groups.map((g) => {
          const { keys } = g;
          const n = selected.size ? keys.reduce((count, k) => count + Number(selected.has(k)), 0) : 0;
          const opened = isOpen(g.author.id);
          const un = g.unsynced.length;
          return (
            <section key={g.author.id} className={s.group} data-open={opened}>
              <header className={s.groupHead} onClick={() => toggleOpen(g.author.id)} {...about(() => authorMenu(g))}>
                <Icon name="chevron-right" size={14} className={s.groupChev} />
                <button type="button" className={s.groupTick} onClick={(e) => { e.stopPropagation(); setMany(keys, n !== keys.length); }} disabled={!keys.length} aria-label={t('common.selectAll')}>
                  <Tick state={tickState(n, keys.length)} size={16} />
                </button>
                <Avatar src={g.author.avatar} name={g.author.name} size={24} />
                <div className={s.groupName}>
                  <span className={s.groupTitle}><span>{g.author.name}</span><DatabaseMark id={g.author.databaseId} size={12} /></span>
                  <span className={s.groupMeta}>{t('sync.fetchedAt', { date: fmt.relative(g.fetchedAt) })}</span>
                </div>
                <span className={`${s.groupCounts} num`}>
                  {n > 0 && <span className={s.groupSel}>{t('sync.selected', { n })}</span>}
                  {un > 0 && <span className={s.badge}>{t('sync.unsyncedN', { n: un })}</span>}
                  <span>{filter === 'all' && !q ? g.items.length : `${g.shown.length}/${g.items.length}`}</span>
                </span>
                <PostStrip items={g.all ?? g.items} isOn={(key) => selected.has(key) && byKey.has(key)} isOff={days ? (i) => !isWithin(days, i.publishedAt) : undefined} onRange={(keys, on) => setMany(keys.filter((k) => byKey.has(k)), on)} label={statusName} />
              </header>
              {opened && (
                <div className={s.rows}>
                  <Rows watch={watch} items={g.shown}>{(i) => {
                    const { onKeyDown, ...pointer } = row(i.key);
                    return (
                      <div key={i.key} className={s.row} data-on={selected.has(i.key)} data-status={i.status} {...pointer} {...about(() => postMenu(i))}>
                        <button type="button" role="checkbox" aria-checked={selected.has(i.key)} aria-label={i.title} className={s.rowTick} onKeyDown={onKeyDown}><Tick state={selected.has(i.key) ? 'on' : 'off'} size={16} /></button>
                        <span className={s.status} data-status={i.status} title={statusName(i)}><i />{t(`sync.statuses.${i.status}`)}</span>
                        <span className={s.rowMain}>
                          {i.reason && <span className={s.authorMeta}>{t(`sync.reasons.${i.reason}`)}</span>}
                          <span className={s.rowTitle}>{i.title}</span>
                          {i.modified && (
                            <Tooltip label={<>{statusName(i)}<br />{changed(i.modified)}</>} placement="top">
                              <span className={s.modified} data-status={i.status}><Icon name="edit" size={12} />{t('sync.modifiedHere')}</span>
                            </Tooltip>
                          )}
                          {i.status === 'updated' && <button type="button" className={s.inline} data-stays="" aria-label={`${t('updates.review')}: ${i.title}`} onPointerDown={(e) => e.stopPropagation()} onClick={(e) => { e.stopPropagation(); review(i); }}>{t('updates.review')}</button>}
                          {/* with a finger they are picked first, and the bar below has it */}
                          {(canIgnore(i) || i.ignored) && <button type="button" className={s.inline} aria-label={`${t(i.ignored ? 'sync.heed' : 'sync.ignore')}: ${i.title}`} onPointerDown={(e) => e.stopPropagation()} onClick={(e) => { e.stopPropagation(); ignore([i], !i.ignored); }}>{t(i.ignored ? 'sync.heed' : 'sync.ignore')}</button>}
                        </span>
                        {i.plan && <span className={s.plan} title={i.plan}>{i.plan}</span>}
                        <time className={`${s.rowDate} num`}>{fmt.dateNum(i.publishedAt)}</time>
                      </div>
                    );
                  }}</Rows>
                </div>
              )}
            </section>
          );
        })}
        {!counts.all && <div className={s.noneHere}>{t(days ? 'sync.range.none' : 'sync.noPosts')}</div>}
      </div>

      <footer ref={bar} className={s.actions} data-active={chosen.length > 0}>
        <div className={s.selInfo}>
          <span className={`${s.selCount} num`}>{t('sync.selected', { n: chosen.length })}</span>
          {counts.unsynced > 0 && !chosen.length && (
            <Button variant="ghost" size="sm" onClick={() => setMany(unsyncedIn(groups).map((i) => i.key), true)}>
              {t('sync.selectStatus', { status: t('sync.statuses.unsynced') })}
            </Button>
          )}
          {narrow && aside}
          {chosen.length > 0 && <Button variant="quiet" size="sm" onClick={() => setSelected(new Set())}>{t('common.clear')}</Button>}
        </div>
        <div className={s.go}>
          {!narrow && aside}
          <AddOptionsButton where="onSync" short={tight} />
          <Button icon={tight ? undefined : 'changes'} disabled={!forUpdate.length} onClick={() => update(forUpdate)}>{t('sync.updateN', { n: forUpdate.length })}</Button>
          <Button variant="primary" icon={tight ? undefined : 'sync'} disabled={!forSync.length} onClick={() => sync(forSync)}>{t('sync.syncN', { n: forSync.length })}</Button>
        </div>
      </footer>
    </section>
  );
}
