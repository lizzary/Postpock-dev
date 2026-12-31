import { useState } from 'react';
import { useAccess, useConnections, useDatabases, useIndexing, useTasks } from '../../bridge/index.js';
import { usePageMetaValue } from '../../app/shell.jsx';
import { Link, paths } from '../../app/router.jsx';
import { useT } from '../../i18n/index.jsx';
import { useFormat } from '../lib/format.js';
import { useWayDown } from '../lib/useWayDown.js';
import { Icon } from '../icons/Icon.jsx';
import { Drawer } from '../components/overlay.jsx';
import { ConnectionsPanel } from '../features/connections/ConnectionsPanel.jsx';
import { goneText } from '../features/databases/words.js';
import { IndexReminder } from '../features/indexing/IndexReminder.jsx';
import { ServerPanel } from '../features/server/ServerPanel.jsx';
import { TasksPanel } from '../features/tasks/TasksPanel.jsx';
import { useEntries } from './entries.js';
import s from './BottomBar.module.css';

/** Whose place a page has on the bar: authors and posts are part of the library, favorites and statistics are among the rest. */
const PLACE = { home: 0, author: 0, post: 0, multimedia: 1, favorites: 4, stats: 4 };

/**
 * The way around on a phone, where the thumb is: the two places that are gone to most, searching in the middle, and
 * everything else behind the last one. It steps aside on the way down a page.
 */
export function BottomBar({ route }) {
  const t = useT();
  const meta = usePageMetaValue();
  const entries = useEntries(meta, route);
  const [shown, setShown] = useState(null);               // the drawer that is open: 'more' | 'tasks' | 'connections' | 'server'
  const tasks = useTasks().filter((x) => x.state === 'running' || x.state === 'queued').length;
  useWayDown(route.key);
  const close = () => setShown(null);
  const here = (name) => (route.name === name ? 'page' : undefined);
  return (
    <>
      <nav className={s.bar} style={{ viewTransitionName: 'bottombar', '--at': PLACE[route.name] }} data-vt-name="" aria-label={t('bar.main')}>
        <i className={s.star} aria-hidden="true" />
        <Link to={paths.home()} className={s.item} aria-current={here('home')}><Icon name="home" size={23} /><span>{t('bar.home')}</span></Link>
        <button type="button" className={s.item} aria-current={here('multimedia')} onClick={entries.multimedia}><Icon name="multimedia" size={23} /><span>{t('multimedia.title')}</span></button>
        <button type="button" className={`${s.item} ${s.search}`} onClick={entries.search}><Pocket /><span>{t('bar.search')}</span></button>
        <button type="button" className={s.item} onClick={entries.sync}><Icon name="sync" size={23} /><span>{t('bar.sync')}</span></button>
        <button type="button" className={s.item} aria-current={here('stats') ?? here('favorites')} aria-haspopup="dialog" aria-expanded={shown === 'more'} onClick={() => setShown('more')}>
          <Icon name="more" size={23} /><span>{t('common.more')}</span>{tasks > 0 && <b className={`${s.count} num`}>{tasks}</b>}
        </button>
      </nav>
      <Drawer open={shown === 'more'} onClose={close} label={t('common.more')} headed><More entries={entries} tasks={tasks} onShow={setShown} onClose={close} current={route.name} /></Drawer>
      <Drawer open={shown === 'tasks'} onClose={close} label={t('tasks.title')} headed><TasksPanel onLeave={close} /></Drawer>
      <Drawer open={shown === 'connections'} onClose={close} label={t('connections.title')} headed><ConnectionsPanel /></Drawer>
      <Drawer open={shown === 'server'} onClose={close} label={t('server.title')} headed><ServerPanel onSettings={() => { close(); entries.settings('access'); }} /></Drawer>
      <IndexReminder docked />
    </>
  );
}

/** The pocket of the mark, sewn on the bar: what is looked for is in it. Its moon looks out while it is pressed. */
const Pocket = () => (
  <svg className={s.pocket} viewBox="0 0 56 58" aria-hidden="true">
    <path className={s.moon} d="M39.6 1.6a9.6 9.6 0 1 0 7.8 15.3 7.8 7.8 0 1 1-7.8-15.3Z" />
    <path className={s.cloth} d="M2 13a4 4 0 0 1 4-4h44a4 4 0 0 1 4 4v18a25 25 0 0 1-25 25h-2A25 25 0 0 1 2 31Z" />
    <path className={s.stitch} d="M8.5 15.5h39" />
    <g className={s.glass}><circle cx="26.8" cy="32.6" r="7.4" /><path d="m32.4 38.2 5.2 5.2" /></g>
  </svg>
);

/** What is needed less often, each with a word about how it stands when there is something to say. */
function More({ entries, tasks, onShow, onClose, current }) {
  const t = useT();
  const fmt = useFormat();
  const { unindexed } = useIndexing();
  const { server } = useAccess();
  const { list: databases, several } = useDatabases(), gone = databases.find((d) => !d.available);
  const connections = useConnections(), expired = connections.filter((c) => c.status === 'expired' || c.status === 'blocked');
  const go = (act) => () => { onClose(); act(); };
  const tile = ({ id, icon, label, says, tone, onClick }) => (
    <li key={id}>
      <button type="button" className={s.tile} aria-current={current === id ? 'page' : undefined} onClick={onClick}>
        <Icon name={icon} size={22} />
        <span><b>{label}</b>{says && <small className="num" data-tone={tone}>{says}</small>}</span>
      </button>
    </li>
  );
  const state = server.enabled ? (server.running ? 'running' : 'pendingOn') : server.running ? 'pendingOff' : null;
  return (
    <ul className={s.more}>
      {[
        { id: 'favorites', icon: 'favorites', label: t('favorites.title'), onClick: go(entries.favorites) },
        { id: 'stats', icon: 'stats', label: t('stats.title'), onClick: go(entries.stats) },
        { id: 'export', icon: 'export', label: t('bar.export'), onClick: go(entries.export) },
        { id: 'index', icon: 'index', label: t('indexing.title'), says: unindexed > 0 && t('author.unindexed', { n: fmt.number(unindexed) }), tone: 'star', onClick: go(entries.index) },
        { id: 'tasks', icon: 'tasks', label: t('bar.tasks'), says: tasks > 0 && t('bar.running', { n: tasks }), tone: 'star', onClick: () => onShow('tasks') },
        { id: 'connections', icon: 'plug', label: t('bar.connections'), says: expired.length > 0 && `${expired[0].name} · ${t(`status.${expired[0].status}`)}`, tone: 'warn', onClick: () => onShow('connections') },
        { id: 'databases', icon: 'database', label: t('databases.title'), says: gone ? goneText(t, gone) : several && t('databases.count', { n: databases.length }), tone: gone && 'warn', onClick: go(entries.databases) },
        state && { id: 'server', icon: 'broadcast', label: t('server.title'), says: t(`server.${state}`), tone: state === 'running' ? 'ok' : 'warn', onClick: () => onShow('server') },
        { id: 'settings', icon: 'settings', label: t('bar.settings'), onClick: go(entries.settings) },
      ].filter(Boolean).map(tile)}
    </ul>
  );
}
