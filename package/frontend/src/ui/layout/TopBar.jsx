import { useLayoutEffect, useRef, useState } from 'react';
import { useAccess, useConnections, useTasks } from '../../bridge/index.js';
import { useOverlays, usePageMetaValue } from '../../app/shell.jsx';
import { Link, navigate, paths } from '../../app/router.jsx';
import { useT } from '../../i18n/index.jsx';
import { shortcut } from '../lib/keys.js';
import { Icon } from '../icons/Icon.jsx';
import { LogoMark } from '../icons/Logo.jsx';
import { IconButton } from '../components/controls.jsx';
import { Popover, Tooltip } from '../components/overlay.jsx';
import { StatusDot } from '../components/feedback.jsx';
import { TasksPanel } from '../features/tasks/TasksPanel.jsx';
import { ConnectionsPanel } from '../features/connections/ConnectionsPanel.jsx';
import { useConnectionNews } from '../features/connections/useConnectionNews.js';
import { ServerPanel } from '../features/server/ServerPanel.jsx';
import { IndexReminder } from '../features/indexing/IndexReminder.jsx';
import s from './TopBar.module.css';

/** Pages that open under artwork (the bar sits on it until scrolled past). */
const OVER_ART = { home: true, author: true, post: false, stats: true, multimedia: true };
const metaKey = (m) => m.page ?? (m.scope === 'home' ? 'home' : m.postId ? `post:${m.postId}` : `author:${m.authorId}`);

export function TopBar({ route }) {
  const t = useT();
  const live = usePageMetaValue();
  // The page reports itself (art height…) only after it has rendered. In the render that switches pages the bar
  // goes by the route instead — kind of page, and the scroll it will land on — plus what the page said last time.
  const seen = useRef(new Map());
  if (metaKey(live) === route.key) seen.current.set(route.key, live);
  const meta = metaKey(live) === route.key ? live
    : seen.current.get(route.key) ?? { scope: route.name === 'author' || route.name === 'post' ? 'author' : 'home', overArt: OVER_ART[route.name], artHeight: 600 };
  const predicted = metaKey(live) !== route.key;
  const { open } = useOverlays();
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

  const art = !solid;
  // the multimedia page opens with what this page is about
  const toMultimedia = () => navigate(paths.multimedia(route.name === 'multimedia' ? {} : meta.scope === 'home' ? { platformId: meta.platformId } : { authorId: meta.authorId }), { to: 'top' });
  const scope = meta.scope === 'home' ? { scope: 'home' } : { scope: 'author', authorId: meta.authorId, postId: meta.postId, postDay: meta.postDay };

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

        <button type="button" className={s.search} onClick={() => open('search', { authorId: meta.scope === 'home' ? null : meta.authorId })}>
          <Icon name="search" size={17} />
          <span className={s.searchText}>{t('bar.searchHint')}</span>
          <kbd className={s.kbd}>{shortcut('K')}</kbd>
        </button>

        <div className={s.right}>
          <button type="button" className={s.action} onClick={() => open('sync', scope)}>
            <Icon name="sync" size={18} /><span>{t('bar.sync')}</span>
          </button>
          <button type="button" className={s.action} onClick={() => open('export', scope)}>
            <Icon name="export" size={18} /><span>{t('bar.export')}</span>
          </button>
          <span className={s.divider} />
          <IconButton icon="multimedia" label={t('multimedia.title')} tone={art ? 'art' : undefined} className={s.page} aria-current={route.name === 'multimedia' ? 'page' : undefined} onClick={toMultimedia} />
          <IndexButton art={art} />
          <IconButton icon="stats" label={t('stats.title')} tone={art ? 'art' : undefined} className={s.page} aria-current={route.name === 'stats' ? 'page' : undefined} onClick={() => navigate(paths.stats(), { to: 'top' })} />
          <ServerButton art={art} />
          <TasksButton art={art} />
          <ConnectionButton art={art} platformId={meta.scope === 'home' ? null : meta.platformId} />
          <IconButton icon="settings" label={t('bar.settings')} tone={art ? 'art' : undefined} onClick={() => open('settings')} />
        </div>
      </div>
    </header>
  );
}

/** The way to the index page. Reminders about posts that are not indexed hang from it. */
function IndexButton({ art }) {
  const t = useT();
  const { open } = useOverlays();
  const ref = useRef(null);
  return (
    <>
      <IconButton ref={ref} icon="index" label={t('indexing.title')} tone={art ? 'art' : undefined} onClick={() => open('index')} />
      <IndexReminder anchor={ref} />
    </>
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
      <Popover open={open} onClose={() => setOpen(false)} anchor={ref} placement="bottom-end" label={t('server.title')}>
        <ServerPanel onSettings={() => { setOpen(false); openOverlay('settings', { section: 'access' }); }} />
      </Popover>
    </>
  );
}

function TasksButton({ art }) {
  const t = useT();
  const tasks = useTasks();
  const [open, setOpen] = useState(false);
  const ref = useRef(null);
  const running = tasks.filter((x) => x.state === 'running');
  const active = running.length + tasks.filter((x) => x.state === 'queued').length;
  const cur = running[0];
  const p = cur ? (cur.total ? cur.processed / cur.total : 0) : 0;
  const figure = !cur ? '' : cur.unit === 'bytes' ? `${Math.floor(p * 100)}%` : `${cur.processed}/${cur.total}`;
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
      <Popover open={open} onClose={() => setOpen(false)} anchor={ref} placement="bottom-end" label={t('tasks.title')} className={s.panel}>
        <TasksPanel />
      </Popover>
    </>
  );
}

/** Home: one dot per supported platform. Author / post pages: that platform, with its name. */
function ConnectionButton({ art, platformId }) {
  const t = useT();
  const list = useConnections();
  const [open, setOpen] = useState(false);
  const [shown, setShown] = useState(null);               // the platform that there was news of
  const ref = useRef(null);
  useConnectionNews((id) => { setShown(id); setOpen(true); });
  const one = platformId ? list.find((c) => c.platformId === platformId) : null;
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
      <Popover open={open} onClose={() => setOpen(false)} anchor={ref} placement="bottom-end" label={t('connections.title')} className={s.panel}>
        <ConnectionsPanel focus={shown ?? platformId} />
      </Popover>
    </>
  );
}
