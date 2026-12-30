import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useAccess, useConnections, useLibraries, useSettings, useTasks, useDataEvent } from '../../bridge/index.js';
import { useOverlays, usePageMetaValue } from '../../app/shell.jsx';
import { Link, leave, paths } from '../../app/router.jsx';
import { useT } from '../../i18n/index.jsx';
import { shortcut } from '../lib/keys.js';
import { useNarrow } from '../lib/useNarrow.js';
import { Icon } from '../icons/Icon.jsx';
import { LogoMark } from '../icons/Logo.jsx';
import { IconButton } from '../components/controls.jsx';
import { Popover, Tooltip } from '../components/overlay.jsx';
import { StatusDot } from '../components/feedback.jsx';
import { TasksPanel } from '../features/tasks/TasksPanel.jsx';
import { ConnectionsPanel } from '../features/connections/ConnectionsPanel.jsx';
import { mostTelling } from '../features/connections/SignIn.jsx';
import { useConnectionNews } from '../features/connections/useConnectionNews.js';
import { useImportNews } from '../features/importing/useImportNews.js';
import { ServerPanel } from '../features/server/ServerPanel.jsx';
import { IndexReminder } from '../features/indexing/IndexReminder.jsx';
import { useEntries } from './entries.js';
import s from './TopBar.module.css';

/** Pages that open under artwork (the bar sits on it until scrolled past). On a phone all of them do. */
const OVER_ART = { home: true, author: true, post: false, stats: true, multimedia: true, favorites: true };
const metaKey = (m) => m.page ?? (m.scope === 'home' ? 'home' : m.postId ? `post:${m.postId}` : `author:${m.authorId}`);
/** What a page is a part of, or null for the places the bottom bar of a phone leads to. */
const above = (route, meta) => ({
  author: paths.home(), post: meta.authorId ? paths.author(meta.authorId) : paths.home(),
  stats: route.platformId || route.authorId ? paths.stats() : null, multimedia: route.platformId || route.authorId ? paths.multimedia() : null,
})[route.name] ?? null;

export function TopBar({ route }) {
  const t = useT();
  const live = usePageMetaValue();
  // The page reports itself (art height…) only after it has rendered. In the render that switches pages the bar
  // goes by the route instead — kind of page, and the scroll it will land on — plus what the page said last time.
  const seen = useRef(new Map());
  const narrow = useNarrow();
  if (metaKey(live) === route.key) seen.current.set(route.key, live);
  const meta = metaKey(live) === route.key ? live
    : seen.current.get(route.key) ?? { scope: route.name === 'author' || route.name === 'post' ? 'author' : 'home', overArt: OVER_ART[route.name] || narrow, artHeight: 600 };
  const predicted = metaKey(live) !== route.key;
  const entries = useEntries(meta, route);
  const solidAt = (y) => !meta.overArt || y > Math.max(40, meta.artHeight - 120);
  const [solidLive, setSolid] = useState(false);
  const solid = predicted ? !!route.to || solidAt(route.scroll ?? 0) : solidLive;
  // A new page sets the bar at once: the page transition already cross-fades it, and the bar's own fade would be
  // caught half-way in the transition's picture of the new page. Scrolling within a page keeps the fade.
  const [instant, setInstant] = useState(false);
  const page = useRef(null);

  useLayoutEffect(() => {
    const key = route.key;
    const fresh = page.current !== null && page.current !== key;
    page.current = key;
    const on = () => setSolid(solidAt(window.scrollY));
    let r1 = 0, r2 = 0;
    if (fresh) { setInstant(true); r1 = requestAnimationFrame(() => { r2 = requestAnimationFrame(() => setInstant(false)); }); }
    on();
    window.addEventListener('scroll', on, { passive: true });
    return () => { window.removeEventListener('scroll', on); cancelAnimationFrame(r1); cancelAnimationFrame(r2); };
  }, [meta.overArt, meta.artHeight, route.key]); // eslint-disable-line react-hooks/exhaustive-deps

  useBrowserColour(!solid);
  if (narrow) return <PhoneBar route={route} meta={meta} />;

  const art = !solid;
  return (
    <header className={`${s.bar} ${solid ? s.solid : s.onArt}`} style={{ viewTransitionName: 'topbar' }} data-vt-name="" data-instant={instant || predicted || undefined}>
      <div className={s.inner}>
        <div className={s.left}>
          <Link to={paths.home()} className={s.brand} aria-label="PostPock">
            <LogoMark size={28} className={s.mark} />
            <span className={s.word}>PostPock</span>
          </Link>
          {meta.crumbs?.length > 0 && (
            <nav className={s.crumbs} aria-label="breadcrumb">
              {meta.crumbs.map((c) => (
                <span key={c.label} className={s.crumb}>
                  <Icon name="chevron-right" size={14} className={s.crumbSep} />
                  {c.to ? <Link to={c.to} className={s.crumbLink}>{c.label}</Link> : <span className={s.crumbText}>{c.label}</span>}
                </span>
              ))}
            </nav>
          )}
        </div>

        <button type="button" className={s.search} aria-label={t('bar.search')} onClick={entries.search}>
          <Icon name="search" size={17} />
          <span className={s.searchText}>{t('bar.searchHint')}</span>
          <kbd className={s.kbd}>{shortcut('K')}</kbd>
        </button>

        <div className={s.right}>
          <button type="button" className={s.action} aria-label={t('bar.sync')} onClick={entries.sync}>
            <Icon name="sync" size={18} /><span>{t('bar.sync')}</span>
          </button>
          <button type="button" className={s.action} aria-label={t('bar.export')} onClick={entries.export}>
            <Icon name="export" size={18} /><span>{t('bar.export')}</span>
          </button>
          <span className={s.divider} />
          <IconButton icon="multimedia" label={t('multimedia.title')} tone={art ? 'art' : undefined} className={s.page} aria-current={route.name === 'multimedia' ? 'page' : undefined} onClick={entries.multimedia} />
          {/* what becomes a favorite goes in here (see features/favorites/toss.js) */}
          <IconButton icon="favorites" label={t('favorites.title')} tone={art ? 'art' : undefined} className={s.page} data-pocket="" aria-current={route.name === 'favorites' ? 'page' : undefined} onClick={entries.favorites} />
          <IndexButton art={art} onClick={entries.index} />
          <IconButton icon="stats" label={t('stats.title')} tone={art ? 'art' : undefined} className={s.page} aria-current={route.name === 'stats' ? 'page' : undefined} onClick={entries.stats} />
          <LibrariesButton art={art} onClick={entries.libraries} />
          <ServerButton art={art} />
          <TasksButton art={art} />
          <ConnectionButton art={art} platformId={meta.scope === 'home' ? null : meta.platformId} databaseId={meta.databaseId} />
          <IconButton icon="settings" label={t('bar.settings')} tone={art ? 'art' : undefined} onClick={entries.settings} />
        </div>
      </div>
    </header>
  );
}

/**
 * On a phone the way around is in the bottom bar. At the top there is only where this is a part of, and what is going on; it
 * belongs to the page and is scrolled away with it.
 */
function PhoneBar({ route, meta }) {
  const t = useT();
  const up = above(route, meta), art = meta.overArt;
  return (
    <header className={`${s.bar} ${s.phone} ${art ? s.onArt : s.solid}`} style={{ viewTransitionName: 'topbar' }} data-vt-name="">
      <div className={s.inner}>
        {up ? <IconButton icon="arrow-left" label={t('common.back')} tone={art ? 'art' : undefined} className={s.back} onClick={() => leave(up, () => true)} />
          : <Link to={paths.home()} className={s.brand} aria-label="PostPock"><LogoMark size={28} className={s.mark} /><span className={s.word}>PostPock</span></Link>}
        <div className={s.right}>
          <TasksButton art={art} onlyActive />
          <ConnectionButton art={art} platformId={meta.scope === 'home' ? null : meta.platformId} databaseId={meta.databaseId} />
        </div>
      </div>
    </header>
  );
}

const NIGHT = '#0f1733', ROOM = '#0b0f1a';
/** The bars of a phone's browser take the colour of what is at the top of the window: the painting, the page, or the dark room of the lightbox. */
function useBrowserColour(art) {
  const { theme } = useSettings();
  const dark = !!useOverlays().stack.lightbox?.open;
  useEffect(() => {
    document.querySelector('meta[name="theme-color"]').content = dark ? ROOM : art ? NIGHT : getComputedStyle(document.documentElement).getPropertyValue('--bg').trim();
  }, [dark, art, theme]);
}

/** The way to the index page. Reminders about posts that are not indexed hang from it. */
function IndexButton({ art, onClick }) {
  const t = useT();
  const ref = useRef(null);
  return (
    <>
      <IconButton ref={ref} icon="index" label={t('indexing.title')} tone={art ? 'art' : undefined} onClick={onClick} />
      <IndexReminder anchor={ref} />
    </>
  );
}

/** Silent while there is only one library; otherwise the way to those that are open together, and a sign when one of them is gone. */
function LibrariesButton({ art, onClick }) {
  const t = useT();
  const { list, several } = useLibraries();
  if (!several) return null;
  const gone = list.find((l) => !l.available);
  return (
    <Tooltip label={gone ? t('libraries.missing', { name: gone.name }) : `${t('libraries.title')} · ${list.map((l) => l.name).join(t('common.and'))}`}>
      <button type="button" aria-label={t('libraries.title')} className={`${s.iconBtn} ${art ? s.iconArt : ''}`} onClick={onClick}>
        <Icon name="libraries" size={19} />
        {gone && <span className={s.serverDot} data-state="gone" />}
      </button>
    </Tooltip>
  );
}

/** Silent while server mode is off; when it is on (or waiting for a restart), the way to its addresses. */
function ServerButton({ art }) {
  const t = useT();
  const { server } = useAccess();
  const { open: openOverlay } = useOverlays();
  const [open, setOpen] = useState(false);
  const ref = useRef(null);
  if (!server.enabled && !server.running) return null;
  const state = server.enabled ? (server.running ? 'running' : 'pendingOn') : 'pendingOff';
  const tip = state === 'running' ? `${t('server.title')} · ${server.addresses[0]?.url.replace(/^http:\/\//, '')}` : `${t('server.title')} · ${t(`server.${state}`)}`;
  return (
    <>
      <Tooltip label={tip}>
        <button ref={ref} type="button" aria-label={t('server.title')} aria-expanded={open}
          className={`${s.iconBtn} ${art ? s.iconArt : ''} ${open ? s.iconOn : ''}`} onClick={() => setOpen((o) => !o)}>
          <Icon name="broadcast" size={19} />
          <span className={s.serverDot} data-state={state} />
        </button>
      </Tooltip>
      <Popover open={open} onClose={() => setOpen(false)} anchor={ref} placement="bottom-end" label={t('server.title')} headed>
        <ServerPanel onSettings={() => { setOpen(false); openOverlay('settings', { section: 'access' }); }} />
      </Popover>
    </>
  );
}

/** onlyActive: nothing is shown while there is nothing to do */
function TasksButton({ art, onlyActive }) {
  const t = useT();
  const tasks = useTasks();
  const [open, setOpen] = useState(false);
  const ref = useRef(null);
  useDataEvent('ingest', () => setOpen(true));
  useDataEvent('import', () => setOpen(true));
  useImportNews();
  const running = tasks.filter((x) => x.state === 'running');
  const active = running.length + tasks.filter((x) => x.state === 'queued').length;
  const cur = running[0];
  const p = cur ? (cur.total ? cur.processed / cur.total : 0) : 0;
  const figure = !cur ? '' : cur.unit === 'bytes' ? `${Math.floor(p * 100)}%` : `${cur.processed}/${cur.total}`;
  if (onlyActive && !active && !open) return null;
  return (
    <>
      <Tooltip label={active ? t('bar.running', { n: active }) : t('bar.tasks')}>
        {cur ? (
          // a running task turns the button into a small pill: the fill and the count both move with the work
          <button ref={ref} type="button" aria-label={t('bar.tasks')} aria-expanded={open} style={{ '--p': p }}
            className={`${s.taskPill} ${art ? s.taskPillArt : ''} ${open ? s.iconOn : ''}`} onClick={() => setOpen((o) => !o)}>
            <span className={s.taskFill} data-indeterminate={!cur.total} />
            <Icon name="tasks" size={16} className={s.taskSpin} />
            <span className={`${s.taskNum} num`}>{cur.total ? figure : t(`tasks.stages.${cur.stage}`)}</span>
            {active > 1 && <span className={`${s.taskMore} num`}>+{active - 1}</span>}
          </button>
        ) : (
          <button ref={ref} type="button" aria-label={t('bar.tasks')} aria-expanded={open} className={`${s.iconBtn} ${art ? s.iconArt : ''} ${open ? s.iconOn : ''}`} onClick={() => setOpen((o) => !o)}>
            <Icon name="tasks" size={19} />
            {active > 0 && <span className={s.count}>{active}</span>}
          </button>
        )}
      </Tooltip>
      <Popover open={open} onClose={() => setOpen(false)} anchor={ref} placement="bottom-end" label={t('tasks.title')} className={s.panel} headed>
        <TasksPanel onLeave={() => setOpen(false)} />
      </Popover>
    </>
  );
}

/** Home: one dot per supported platform. Author / post pages: that platform, with its name, as the library of the author is connected to it. */
function ConnectionButton({ art, platformId, databaseId }) {
  const t = useT();
  const all = useConnections(), list = mostTelling(all);
  const [open, setOpen] = useState(false);
  const [shown, setShown] = useState(null);               // the connection that there was news of
  const ref = useRef(null);
  useConnectionNews((key) => { setShown(key); setOpen(true); });
  const one = platformId ? all.find((c) => c.platformId === platformId && (!databaseId || c.databaseId === databaseId)) : null;
  const label = one ? `${one.name} · ${t(`status.${one.status}`)}` : list.map((c) => `${c.name} ${t(`status.${c.status}`)}`).join(' · ');
  return (
    <>
      <Tooltip label={label}>
        <button ref={ref} type="button" aria-label={t('bar.connections')} aria-expanded={open} className={`${s.conn} ${art ? s.connArt : ''} ${open ? s.iconOn : ''}`} onClick={() => { setShown(null); setOpen((o) => !o); }}>
          <Icon name="plug" size={17} />
          {one
            ? <><StatusDot status={one.status} /><span className={s.connName}>{one.name}</span></>
            : <span className={s.dots}>{list.map((c) => <StatusDot key={c.platformId} status={c.status} />)}</span>}
        </button>
      </Tooltip>
      <Popover open={open} onClose={() => setOpen(false)} anchor={ref} placement="bottom-end" label={t('connections.title')} className={s.panel} headed>
        <ConnectionsPanel focus={shown ?? one?.key} />
      </Popover>
    </>
  );
}
