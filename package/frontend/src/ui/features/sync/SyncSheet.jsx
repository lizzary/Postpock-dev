import { useEffect, useMemo, useRef, useState } from 'react';
import { daysOf, isWithin, syncActions, useDatabases, usePostLists, useSyncScope, useTasks, useUpdates } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { errorText } from '../../../i18n/errors.js';
import { about } from '../../lib/about.js';
import { dayKey, useFormat } from '../../lib/format.js';
import { calm } from '../../lib/motion.js';
import { useSmall } from '../../lib/useNarrow.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, IconButton } from '../../components/controls.jsx';
import { Popover, Sheet } from '../../components/overlay.jsx';
import { Empty, ProgressBar, Spinner, StatusDot, toast } from '../../components/feedback.jsx';
import { Avatar } from '../../components/media.jsx';
import { ConnectBoard } from '../connections/ConnectBoard.jsx';
import { ConnectionsPanel } from '../connections/ConnectionsPanel.jsx';
import { isSigningIn } from '../connections/SignIn.jsx';
import { AuthorSelector } from '../../components/AuthorSelector.jsx';
import { DatabaseMark, DatabaseSelect } from '../../components/database.jsx';
import { useTaskText } from '../tasks/TasksPanel.jsx';
import { useUpdating } from '../updates/updateHooks.js';
import { AuthorMark, RefreshAuthors, useAuthorListNews } from './AuthorList.jsx';
import { PostList } from './PostList.jsx';
import { RangePicker } from './RangePicker.jsx';
import s from './SyncSheet.module.css';

const NONE = [];
const isNew = (a) => !a.inLibrary;
const isActive = (task) => task.state === 'running' || task.state === 'queued';

export default function SyncSheet({ open, onClose, scope, authorId, nonce }) {
  const t = useT();
  const { data: scopeData, error, refetch } = useSyncScope(open);
  const [chosen, setChosen] = useState(new Set());
  const [range, setRange] = useState('last');
  const [taskIds, setTaskIds] = useState([]);
  const [asked, setAsked] = useState(null);           // what these tasks are to fetch, and how it was before them, see fetchLists
  const [busy, setBusy] = useState(false);
  const tasks = useTasks();
  const fetching = tasks.filter((task) => taskIds.includes(task.id));
  const running = fetching.some(isActive);
  const narrow = useSmall();
  const [step, setStep] = useState('scope');           // on a phone the two parts are not beside each other: 'scope' | 'list'
  const inited = useRef(null);

  useEffect(() => { if (open) setStep('scope'); }, [open, nonce]);
  // each opening starts from its page: the author's own list, or everybody whose list was fetched before
  useEffect(() => {
    if (!open || !scopeData || inited.current === nonce) return;
    inited.current = nonce;
    const initial = scopeData.authors.filter((a) => scope === 'author' ? a.id === authorId : a.fetchedAt);
    setChosen(new Set(initial.map((a) => a.id)));
    setRange('last');
    setTaskIds([]);
    // from an author's page to the list of their posts, if there is one
    if (scope === 'author' && initial[0]?.fetchedAt) setStep('list');
  }, [open, scopeData, scope, authorId, nonce]);

  const platforms = scopeData?.platforms ?? NONE;
  const connected = (a) => platforms.find((p) => p.id === a.platformId)?.connection === 'connected';
  const { to, setTo, addLabel } = useDestination();
  const selected = useMemo(() => (scopeData?.authors ?? []).filter((a) => chosen.has(a.id)), [scopeData, chosen]);
  const pending = selected.filter(isNew);
  const due = selected.filter((a) => a.inLibrary && connected(a)), reachable = due.map((a) => a.id);
  const lists = usePostLists(selected.filter((a) => a.inLibrary).map((a) => a.id));
  const complete = !running && fetching.length === taskIds.length && fetching.some((task) => task.state === 'done');
  useEffect(() => { if (complete && open) setStep('list'); }, [complete]); // eslint-disable-line react-hooks/exhaustive-deps

  const add = async (people = pending) => {
    if (busy || !people.length) return;
    setBusy(true);
    try {
      const added = await syncActions.addAuthors(people, to?.id);
      if (!added.size) return;
      setChosen((ids) => new Set([...ids, ...added.keys()].map((id) => added.get(id) ?? id)));
      toast(t('sync.addedAuthors', { n: added.size }), { tone: 'ok', icon: 'users' });
      refetch();
    } finally { setBusy(false); }
  };

  /** Without ids those that are chosen; whoever else is asked for is chosen with that, or nothing of it would be seen. */
  const fetchLists = async (ids = reachable) => {
    if (busy || running || !ids.length) return;
    if (ids.some((id) => !chosen.has(id))) setChosen(new Set([...chosen, ...ids]));
    const days = daysOf(range, dayKey(new Date()));
    setBusy(true);
    setTaskIds([]);
    setAsked({ range, days, before: new Map(scopeData.authors.filter((a) => ids.includes(a.id)).map((a) => [a.id, a])) });
    try { setTaskIds((await syncActions.fetchLists(ids, range === 'last' ? { sinceLastSync: true } : days ?? {})).taskIds); }
    catch { /* The shared client announces failures. */ }
    finally { setBusy(false); }
  };

  return (
    <Sheet open={open} onClose={onClose} label={t('sync.title')}>
      <div className={s.sheet}>
        <header className={s.head}>
          <span className={s.mark}><Icon name="sync" size={20} /></span>
          <h2 className={s.title}>{t('sync.title')}</h2>
          <IconButton icon="close" label={t('common.close')} onClick={onClose} className={s.close} />
        </header>
        {narrow && (
          <nav className={s.steps}>
            {[['scope', 'sync.scope'], ['list', 'sync.list']].map(([id, name], i) => (
              <button key={id} type="button" data-on={step === id} aria-current={step === id ? 'step' : undefined} onClick={() => setStep(id)}><span className={s.step}>{i + 1}</span>{t(name)}</button>
            ))}
          </nav>
        )}
        <WaitingUpdates open={open} />
        <div className={s.main} data-step={step}>
          {!scopeData && error ? <aside className={s.scope}><Retry error={error} onRetry={refetch} /></aside> :
            <ScopePane data={scopeData} chosen={chosen} setChosen={setChosen} onFetch={fetchLists} due={due} fetching={fetching} onClose={onClose}
              range={range} setRange={setRange} lists={lists.data} busy={busy || running} pending={pending.length} onAdd={add} addLabel={addLabel} to={to} setTo={setTo} />}
          {!scopeData ? (
            <section className={s.listPane}>
              {narrow && (error ? <Retry error={error} onRetry={refetch} /> : <Loading />)}
            </section>
          ) : (
            <PostListPane query={lists} selected={selected} nobody={scopeData.authors.length === 0} onFetch={fetchLists} reachable={reachable.length} platforms={platforms}
              busy={busy || running} pending={pending.length} onAdd={add} addLabel={addLabel} completed={complete ? fetching : null} asked={asked} />
          )}
        </div>
      </div>
    </Sheet>
  );
}

/** New versions that were fetched and not decided on yet, whoever's they are. */
function WaitingUpdates({ open }) {
  const t = useT();
  const { data } = useUpdates(open);
  const { review } = useUpdating();
  if (!data?.length) return null;
  return <div className={s.waiting}><Icon name="changes" size={16} /><span>{t('updates.waiting', { n: data.length })}</span><Button size="sm" onClick={() => review()}>{t('updates.review')}</Button></div>;
}

/** Where new authors go, which is only a question while several databases are open: the primary one, until another one is chosen. */
function useDestination() {
  const t = useT();
  const { list, primary, several } = useDatabases();
  const [chosen, setTo] = useState(null);
  const to = several ? list.find((d) => d.id === chosen && d.available) ?? primary : null;
  return { to, setTo, addLabel: (n) => (to ? t('sync.addTo', { name: to.name, n }) : t('sync.addAuthors', { n })) };
}

function Loading() {
  const t = useT();
  return <div className={s.center} role="status" aria-label={t('common.loading')}><Spinner size={22} /></div>;
}

function Retry({ error, onRetry }) {
  const t = useT();
  return <div className={s.center}><Empty title={errorText(t, error)} action={<Button icon="refresh" onClick={onRetry}>{t('common.retry')}</Button>} /></div>;
}

/** The same picker presents local authors and the connected account's directory. addLabel, to, setTo: see useDestination */
function ScopePane({ data, chosen, setChosen, onFetch, due, fetching, onClose, range, setRange, lists, busy, pending, onAdd, addLabel, to, setTo }) {
  const t = useT();
  const reachable = due.length;
  const fmt = useFormat();
  const text = useTaskText();
  const [connectFor, setConnectFor] = useState(null);
  const connectAnchor = useRef(null), pane = useRef(null);

  const platforms = data?.platforms ?? NONE;
  const live = (p) => p?.connection === 'connected';
  // whose section is opened: that of a platform that has just been connected, and as long as nobody is chosen those of all that are
  const [reveal, setReveal] = useState(null);
  const wasLive = useRef(null), liveIds = platforms.filter(live).map((p) => p.id);
  useEffect(() => {
    if (!data) return;
    const fresh = liveIds.filter((id) => !(wasLive.current ?? (chosen.size || data.authors.some((a) => a.fetchedAt) ? liveIds : [])).includes(id));
    wasLive.current = liveIds;
    if (fresh.length) setReveal({ ids: fresh, others: true, n: Date.now() });
  }, [liveIds.join()]); // eslint-disable-line react-hooks/exhaustive-deps
  // somebody new on a list is brought into view, once the list that has them is here
  const wanted = useRef(false);
  const [recent, setRecent] = useState({});
  useAuthorListNews(platforms, (platformId, added) => {
    setRecent((cur) => ({ ...cur, [platformId]: added }));
    if (!added.size) return;
    wanted.current = true;
    setReveal({ ids: [platformId], others: true, n: Date.now() });
  });
  useEffect(() => {
    if (!wanted.current) return undefined;
    const id = setTimeout(() => { const first = pane.current?.querySelector('[data-mark="new"]'); if (first) { wanted.current = false; first.closest('button').scrollIntoView({ block: 'center', behavior: calm() ? 'auto' : 'smooth' }); } }, 60);
    return () => clearTimeout(id);
  }, [data, reveal]);
  if (!data) return <aside className={s.scope}><Loading /></aside>;

  const connect = ({ id }) => { connectAnchor.current = pane.current.querySelector(`[data-connect="${id}"]`); setConnectFor(id); };
  const fetch = { icon: 'fetch-list', label: t('sync.fetch') };
  const authorMenu = (a) => {
    const platform = platforms.find((p) => p.id === a.platformId);
    const action = isNew(a) ? { icon: 'user-plus', label: addLabel(1), onClick: () => onAdd([a]) }
      : live(platform) && { ...fetch, onClick: () => onFetch([a.id]) };
    const also = [[!busy && action, { icon: 'select', label: t('sync.onlyAuthor'), onClick: () => setChosen(new Set([a.id])) }]];
    return a.inLibrary ? { type: 'author', author: a, platform, at: 'sync', leave: onClose, also }
      : { type: 'listed', look: <Avatar src={a.avatar} name={a.name} size={40} />, title: a.name, sub: platform.name, also: [...also, [a.url && { icon: 'arrow-up-right', label: t('author.openOn', { platform: platform.name }), onClick: () => window.open(a.url, '_blank', 'noreferrer') }]] };
  };
  const platformMenu = (p) => ({
    type: 'platform', platform: p, files: data.authors.some((a) => a.platformId === p.id && a.postCount), leave: onClose,
    also: [[live(p) ? !p.progress && { icon: 'users', label: t('sync.refresh'), onClick: () => syncActions.refreshAuthors(p.id) } : { icon: 'plug', label: t(p.connection === 'expired' ? 'connections.signInAgain' : 'sync.connect'), onClick: () => connect(p) }]],
  });
  const paneMenu = () => (reachable || chosen.size ? { type: 'listed', here: true, also: [[reachable > 0 && { ...fetch, onClick: () => onFetch() }, chosen.size > 0 && { icon: 'close', label: t('common.selectNone'), onClick: () => setChosen(new Set()) }]] } : null);

  return (
    <aside ref={pane} className={s.scope} {...about(paneMenu)}>
      <div className={s.paneTitle}><span className={s.step}>1</span>{t('sync.scope')}</div>
      <AuthorSelector layout="stacked" className={s.scopeList} showEmpty reveal={reveal}
        authors={data.authors} platforms={platforms} value={[...chosen]} onChange={(ids) => setChosen(new Set(ids))}
        apart={{ is: isNew, label: t('sync.notSaved') }}
        platformProps={(p) => about(() => platformMenu(p))} authorProps={(a) => about(() => authorMenu(a))}
        platformAside={(p) => (live(p) && !isSigningIn(p.status)
          ? <><RefreshAuthors platform={p} /><StatusDot status="connected" /></>
          : <button type="button" className={s.connect} data-status={p.status} data-connect={p.id} onClick={(e) => { e.stopPropagation(); connect(p); }}>
              <StatusDot status={p.status} />{t(isSigningIn(p.status) ? 'connections.signingIn' : 'sync.connect')}
            </button>)}
        authorMark={(a) => recent[a.platformId]?.has(a.remoteId) && <AuthorMark />}
        authorMeta={(a) => (
          <span className={s.authorMeta}>
            {isNew(a) ? `${a.handle} · ${t('sync.notSaved')}` : a.fetchedAt ? t('sync.fetchedAt', { date: fmt.relative(a.fetchedAt) }) : t('sync.neverFetched')}
            {a.counts?.unsynced > 0 && <span className={`${s.badge} num`}>{t('sync.unsyncedN', { n: a.counts.unsynced })}</span>}
          </span>
        )} />
      <div className={s.scopeFoot}>
        {data.authors.some((a) => a.inLibrary) && <RangePicker value={range} onChange={setRange} authors={due} lists={lists} disabled={busy && !pending} reading={fetching.some(isActive)} />}
        {fetching.map((task) => isActive(task) ? (
          <div className={s.fetching} key={task.id}>
            <div className={s.fetchingHead}>
              <span>{fetching.length > 1 && <><DatabaseMark id={task.databaseId} size={12} className={s.inDatabase} />{platforms.find((p) => p.id === task.platformId)?.name ?? task.platformId} · </>}{text.stage(task)}</span>
              <span className="num">{t('sync.authorProgress', { done: task.processed, total: task.total })}</span>
            </div>
            <ProgressBar value={task.processed} max={task.total} indeterminate={task.stage === 'connecting' || task.state === 'queued'} />
          </div>
        ) : task.state === 'failed' ? (
          <div key={task.id} className={s.failed}><Icon name="alert" size={15} />{text.error(task)}</div>
        ) : null)}
        {pending > 0 && to && <div className={s.destination}><span>{t('fields.database')}</span><DatabaseSelect value={to.id} onChange={setTo} /></div>}
        <Button variant="primary" size="lg" icon={pending ? 'user-plus' : 'fetch-list'} className={s.fetchBtn} disabled={busy || (!pending && !reachable)} loading={busy} onClick={() => pending ? onAdd() : onFetch()}>
          {pending ? addLabel(pending) : <>{t('sync.fetch')}{reachable > 0 && <span className={s.btnCount}>{reachable}</span>}</>}
        </Button>
      </div>
      <Popover open={!!connectFor} onClose={() => setConnectFor(null)} anchor={connectAnchor} placement="right-start" label={t('connections.title')} className={s.connPop} headed>
        <ConnectionsPanel focus={connectFor} />
      </Popover>
    </aside>
  );
}

/** nobody: there is no author at all, neither saved nor on a list: no platform was connected yet */
function PostListPane({ query, selected, nobody, onFetch, reachable, platforms, busy, pending, onAdd, addLabel, completed, asked }) {
  const t = useT();
  const { data: lists, loading, settled, error, refetch } = query;
  const [connect, setConnect] = useState(null);
  const anchor = useRef(null);
  const [show, setShow] = useState(null);
  const [period, setPeriod] = useState(null);          // what was fetched last, if it was about certain days
  const last = useRef(null);                           // the last time that is over: { asked, lists: as they were then, told }
  const text = useTaskText();
  const fetched = useMemo(() => {
    const authors = new Map(selected.map((a) => [a.id, a]));
    return (lists ?? []).filter((l) => l.fetchedAt && authors.has(l.authorId))
      .map((l) => ({ ...l, author: authors.get(l.authorId) }));
  }, [lists, selected]);
  // What came of it is told once the lists have been read again afterwards, whatever they said while it was running.
  useEffect(() => {
    if (!completed) return;
    if (last.current?.asked !== asked) { last.current = { asked, lists }; refetch(); return; }
    if (last.current.told || loading || !settled || error || lists === last.current.lists) return;
    last.current.told = true;
    const ids = new Set();
    let failed = false;
    for (const task of completed) {
      if (task.state === 'failed') toast(text.error(task), { tone: 'warn' });
      if (task.state !== 'done') { failed = true; continue; }
      if (task.result?.failed) { failed = true; toast(text.result(task), { tone: 'warn' }); }
      for (const author of task.authors) ids.add(author.id);
    }
    const read = fetched.filter((l) => ids.has(l.authorId));
    const { range, days, before } = asked;
    setPeriod(days ? asked : null);
    if (range === 'last') {
      // Older posts were not read again, so only additions are news.
      const known = (l) => Object.values(before.get(l.authorId)?.counts ?? {}).reduce((sum, n) => sum + n, 0);
      const n = read.reduce((sum, l) => sum + Math.max(0, l.items.length - known(l)), 0);
      if (n) setShow({ filter: 'unsynced', n: Date.now() });
      if (n || (read.length && !failed)) toast(n ? t('sync.range.found', { n }) : t('sync.range.foundNone'), { tone: 'ok', icon: 'fetch-list' });
      return;
    }
    // The task counts hidden posts as synced. Read the flag from the lists
    // of the completed authors so that a retained copy isn't called deleted.
    const n = read.reduce((sum, l) => sum + l.items.filter((i) => i.hidden && (!days || isWithin(days, i.publishedAt))).length, 0);
    if (n) toast(t('sync.removed', { n }), { icon: 'cloud-off', duration: 9000, action: { label: t('connections.show'), onClick: () => setShow({ filter: 'only', n: Date.now() }) } });
  });

  if (nobody) return <section className={s.listPane}><div className={s.first}><h3>{t('sync.connectFirst')}</h3><ConnectBoard /></div></section>;
  if (!selected.length) return <section className={s.listPane}><div className={s.center}><Empty title={t('sync.pickHint')} /></div></section>;
  if (error) return <section className={s.listPane}><Retry error={error} onRetry={refetch} /></section>;
  if (selected.some((a) => a.inLibrary) && !settled && !fetched.length) return <section className={s.listPane}><Loading /></section>;
  if (!fetched.length && pending) return (
    <section className={s.listPane}><div className={s.center}>
      <Empty title={t('sync.notSaved')} action={<Button variant="primary" icon="user-plus" disabled={busy} onClick={() => onAdd()}>{addLabel(pending)}</Button>} />
    </div></section>
  );
  if (!fetched.length) {
    // nothing to show yet: either fetch the lists now, or connect the platform first
    const first = !reachable && platforms.find((p) => p.id === selected[0].platformId);
    return (
      <section className={s.listPane}>
        <div className={s.center}>
          {first ? (
            <Empty title={t('sync.notConnected', { platform: first.name })} action={
              <Button ref={anchor} variant="primary" icon="plug" onClick={() => setConnect(first.id)}>{t('sync.connect')}</Button>
            } />
          ) : (
            <Empty title={t('sync.emptyList')} action={<Button variant="primary" icon="fetch-list" disabled={busy || !reachable} onClick={() => onFetch()}>{t('sync.fetch')}</Button>} />
          )}
        </div>
        <Popover open={!!connect} onClose={() => setConnect(null)} anchor={anchor} placement="bottom-center" label={t('connections.title')} className={s.connPop} headed>
          <ConnectionsPanel focus={connect} />
        </Popover>
      </section>
    );
  }
  return <PostList lists={fetched} platforms={platforms} show={show} period={period} onFetch={onFetch} canFetch={(a) => platforms.find((p) => p.id === a.platformId)?.connection === 'connected'} />;
}
