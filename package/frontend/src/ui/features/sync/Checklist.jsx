import { useMemo, useRef, useState } from 'react';
import { useOverlays } from '../../../app/shell.jsx';
import { useT } from '../../../i18n/index.jsx';
import { about } from '../../lib/about.js';
import { useFormat } from '../../lib/format.js';
import { scrollsUnlessHeld } from '../../lib/hold.js';
import { useSmall } from '../../lib/useNarrow.js';
import { useRowPicking } from '../../lib/useRowPicking.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, Chip, Tick } from '../../components/controls.jsx';
import { Avatar } from '../../components/media.jsx';
import { Popover, Tooltip } from '../../components/overlay.jsx';
import { AuthorSelector } from '../../components/AuthorSelector.jsx';
import { PostStrip } from '../../components/PostStrip.jsx';
import { AddOptionsButton } from '../indexing/AddOptions.jsx';
import { OverwriteDialog } from './OverwriteDialog.jsx';
import { STATUSES, belongsTo, modifiedOf, useChanged, useStatusCounts, useStatusName, useSyncSubmit } from './syncHooks.js';
import s from './SyncSheet.module.css';

const tickState = (n, total) => (n === 0 ? 'off' : n === total ? 'on' : 'mixed');

/**
 * The checklist of a status check: pick posts to sync or to check for updates.
 * A post that was modified here has a status like any other, and a mark of its own with it: the colour of the status, but
 * hatched. Syncing one is asked about first.
 * Built for many authors: groups fold away (their header still shows counts and the timeline), an author filter narrows
 * the list, and bulk tools work at every level — author ticks, shift-click ranges, press-and-drag, timeline drags.
 */
export function Checklist({ lists, platforms }) {
  const t = useT();
  const fmt = useFormat();
  const narrow = useSmall();
  const submit = useSyncSubmit();
  const { close } = useOverlays();
  const counts = useStatusCounts(lists);
  const statusName = useStatusName(), changed = useChanged();
  const [picked, setFilter] = useState(counts.unsynced ? 'unsynced' : 'all');
  // the last modified post was synced: what is left is the status it was part of
  const filter = picked.endsWith('+') && !counts[picked] ? picked.slice(0, -1) : picked;
  const [query, setQuery] = useState('');
  const [focus, setFocus] = useState([]);
  const [selected, setSelected] = useState(() => new Set());
  const [open, setOpen] = useState(() => new Set(lists.length <= 3 ? lists.map((l) => l.author.id) : []));
  const [picking, setPicking] = useState(false);
  const [asking, setAsking] = useState(false);            // may modified posts be overwritten?
  const focusBtn = useRef(null);

  const byKey = useMemo(() => new Map(lists.flatMap((l) => l.items.map((i) => [i.key, i]))), [lists]);
  const q = query.trim().toLowerCase();
  const narrowed = q || focus.length > 0;
  const groups = lists
    .filter((l) => !focus.length || focus.includes(l.author.id))
    .map((l) => ({ ...l, shown: l.items.filter((i) => belongsTo(filter)(i) && (!q || i.title.toLowerCase().includes(q))) }))
    .filter((g) => g.shown.length || (filter === 'all' && !q));
  const isOpen = (id) => open.has(id) || (narrowed && groups.length <= 6);
  const allOpen = groups.length > 0 && groups.every((g) => isOpen(g.author.id));

  const setMany = (keys, on) => setSelected((cur) => { const n = new Set(cur); for (const k of keys) (on ? n.add(k) : n.delete(k)); return n; });
  const toggleOpen = (id) => setOpen((cur) => { const n = new Set(cur); if (n.has(id)) n.delete(id); else n.add(id); return n; });
  const row = useRowPicking({ order: groups.filter((g) => isOpen(g.author.id)).flatMap((g) => g.shown.map((i) => i.key)), isOn: (key) => selected.has(key), set: setMany });

  const chosen = [...selected].map((k) => byKey.get(k)).filter(Boolean);
  const forSync = chosen.filter((i) => i.status === 'unsynced' || i.status === 'updated' || i.modified);
  const forUpdate = chosen.filter((i) => i.status === 'synced' || i.status === 'updated');
  const modified = forSync.filter((i) => i.modified);
  const run = async (type, items, overwrite) => {
    if (await submit(type, items.map((i) => ({ authorId: i.authorId, remoteId: i.remoteId, overwrite: !!overwrite?.has(i.key) })))) setSelected(new Set());
  };
  const syncOver = async (keys) => {
    await run('sync', forSync.filter((i) => !i.modified || keys.has(i.key)), keys);
    setAsking(false);
  };
  const listAuthors = lists.map((l) => ({ ...l.author, postCount: l.items.length }));
  const focusLabel = !focus.length ? t('picker.allAuthors')
    : focus.length === 1 ? lists.find((l) => l.author.id === focus[0])?.author.name : t('picker.authorsCount', { n: focus.length });

  return (
    <section className={s.listPane}>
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
            <button type="button" className={s.textBtn} onClick={() => setOpen(allOpen ? new Set() : new Set(groups.map((g) => g.author.id)))}>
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
          {['all', ...STATUSES].map((st) => {
            const part = modifiedOf(st);
            return (
              <span key={st} className={s.chips}>
                <Chip selected={filter === st} onClick={() => setFilter(st)} count={counts[st]}>
                  {st !== 'all' && <span className={s.legend} data-status={st} />}{t(`sync.statuses.${st}`)}
                </Chip>
                {counts[part] > 0 && (
                  <Tooltip label={t(`sync.substatuses.${st}`)}>
                    <Chip selected={filter === part} onClick={() => setFilter(part)} count={counts[part]}>
                      <span className={s.legend} data-status={st} data-modified="true" />{t('sync.modified')}
                    </Chip>
                  </Tooltip>
                )}
              </span>
            );
          })}
        </div>
      </div>
      <Popover open={picking} onClose={() => setPicking(false)} anchor={focusBtn} placement="bottom-end" trapFocus={false} label={t('picker.authors')}>
        <AuthorSelector authors={listAuthors} platforms={platforms} value={focus} onChange={setFocus} autoFocus />
      </Popover>

      <div ref={scrollsUnlessHeld} className={s.listBody}>
        {!groups.length && <div className={s.noneHere}>{t('sync.noneInFilter')}</div>}
        {groups.map((g) => {
          const keys = g.shown.map((i) => i.key);
          const n = keys.filter((k) => selected.has(k)).length;
          const opened = isOpen(g.author.id);
          const un = g.items.filter((i) => i.status === 'unsynced').length;
          return (
            <section key={g.author.id} className={s.group} data-open={opened}>
              <header className={s.groupHead} onClick={() => toggleOpen(g.author.id)}>
                <Icon name="chevron-right" size={14} className={s.groupChev} />
                <button type="button" className={s.groupTick} onClick={(e) => { e.stopPropagation(); setMany(keys, n !== keys.length); }} disabled={!keys.length} aria-label={t('common.selectAll')}>
                  <Tick state={tickState(n, keys.length)} size={16} />
                </button>
                <Avatar src={g.author.avatar} name={g.author.name} size={24} />
                <div className={s.groupName}>
                  <span>{g.author.name}</span>
                  <span className={s.groupMeta}>{t('sync.checkedAt', { date: fmt.relative(g.checkedAt) })}</span>
                </div>
                <span className={`${s.groupCounts} num`}>
                  {n > 0 && <span className={s.groupSel}>{t('sync.selected', { n })}</span>}
                  {un > 0 && <span className={s.badge}>{t('sync.unsyncedN', { n: un })}</span>}
                  <span>{filter === 'all' && !q ? g.items.length : `${g.shown.length}/${g.items.length}`}</span>
                </span>
                <PostStrip items={g.items} isOn={(key) => selected.has(key)} onRange={setMany} label={statusName} />
              </header>
              {opened && (
                <div role="list" className={s.rows}>
                  {g.shown.map((i) => (
                    <div key={i.key} role="checkbox" aria-checked={selected.has(i.key)} tabIndex={0} className={s.row} data-on={selected.has(i.key)} data-status={i.status} {...row(i.key)} {...about(i.postId && { type: 'post', post: { id: i.postId, title: i.title }, leave: () => close('sync') })}>
                      <Tick state={selected.has(i.key) ? 'on' : 'off'} size={16} />
                      <span className={s.status} data-status={i.status}><i />{t(`sync.statuses.${i.status}`)}</span>
                      <span className={s.rowMain}>
                        <span className={s.rowTitle}>{i.title}</span>
                        {i.modified && (
                          <Tooltip label={<>{statusName(i)}<br />{changed(i.modified)}</>} placement="top">
                            <span className={s.modified} data-status={i.status}><Icon name="edit" size={12} />{t('sync.modifiedHere')}</span>
                          </Tooltip>
                        )}
                      </span>
                      {i.plan && <span className={s.plan}>{i.plan}</span>}
                      <time className={`${s.rowDate} num`}>{fmt.dateNum(i.publishedAt)}</time>
                    </div>
                  ))}
                </div>
              )}
            </section>
          );
        })}
      </div>

      <footer className={s.actions} data-active={chosen.length > 0}>
        <div className={s.selInfo}>
          <span className={`${s.selCount} num`}>{t('sync.selected', { n: chosen.length })}</span>
          {counts.unsynced > 0 && (
            <Button variant="ghost" size="sm" onClick={() => setMany(groups.flatMap((g) => g.items.filter((i) => i.status === 'unsynced').map((i) => i.key)), true)}>
              {t('sync.selectStatus', { status: t('sync.statuses.unsynced') })}
            </Button>
          )}
          {chosen.length > 0 && <Button variant="quiet" size="sm" onClick={() => setSelected(new Set())}>{t('common.clear')}</Button>}
        </div>
        <div className={s.go}>
          <AddOptionsButton where="onSync" short={narrow} />
          <Button icon={narrow ? undefined : 'layers'} disabled={!forUpdate.length} onClick={() => run('update-check', forUpdate)}>{t('sync.updateN', { n: forUpdate.length })}</Button>
          <Button variant="primary" icon={narrow ? undefined : 'sync'} disabled={!forSync.length} onClick={() => (modified.length ? setAsking(true) : run('sync', forSync))}>{t('sync.syncN', { n: forSync.length })}</Button>
        </div>
      </footer>
      <OverwriteDialog open={asking} items={modified} rest={forSync.length - modified.length} authorOf={(i) => lists.find((l) => l.author.id === i.authorId).author} onClose={() => setAsking(false)} onConfirm={syncOver} />
    </section>
  );
}
