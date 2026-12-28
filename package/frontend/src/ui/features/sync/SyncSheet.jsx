import { useEffect, useRef, useState } from 'react';
import { syncActions, useChecklists, useSyncScope, useTasks } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { about } from '../../lib/about.js';
import { useFormat } from '../../lib/format.js';
import { calm } from '../../lib/motion.js';
import { useSmall } from '../../lib/useNarrow.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, IconButton } from '../../components/controls.jsx';
import { Popover, Sheet } from '../../components/overlay.jsx';
import { Empty, ProgressBar, StatusDot, toast } from '../../components/feedback.jsx';
import { Avatar } from '../../components/media.jsx';
import { ConnectBoard } from '../connections/ConnectBoard.jsx';
import { ConnectionsPanel } from '../connections/ConnectionsPanel.jsx';
import { isSigningIn } from '../connections/SignIn.jsx';
import { AuthorSelector } from '../../components/AuthorSelector.jsx';
import { AuthorMark, RefreshAuthors, isMarked, useAuthorListNews } from './AuthorList.jsx';
import { Checklist } from './Checklist.jsx';
import s from './SyncSheet.module.css';

const isNew = (a) => !a.inLibrary;

export default function SyncSheet({ open, onClose, scope, authorId, nonce }) {
  const t = useT();
  const { data: scopeData } = useSyncScope();
  const [chosen, setChosen] = useState(new Set());
  const [checkId, setCheckId] = useState(null);
  const [show, setShow] = useState(null);              // what the checklist is to list: { filter, n }
  const narrow = useSmall();
  const [step, setStep] = useState('scope');           // on a phone the two parts are not beside each other: 'scope' | 'list'
  const inited = useRef(null);

  useEffect(() => { if (open) setStep('scope'); }, [open, nonce]);
  // each opening starts from its page: the author's own list, or everything that was checked before
  useEffect(() => {
    if (!open || !scopeData || inited.current === nonce) return;
    inited.current = nonce;
    const usable = (a) => scopeData.platforms.find((p) => p.id === a.platformId)?.syncable;
    setChosen(new Set(scope === 'author' && authorId ? [authorId] : scopeData.authors.filter((a) => usable(a) && a.checkedAt).map((a) => a.id)));
    setCheckId(null);
    // from an author's page to the list of their posts, if there is one
    if (scope === 'author' && scopeData.authors.find((a) => a.id === authorId)?.checkedAt) setStep('list');
  }, [open, scopeData, scope, authorId, nonce]);

  const platforms = scopeData?.platforms ?? [];
  const connected = (pid) => platforms.find((p) => p.id === pid)?.connection === 'connected';
  const chosenList = [...chosen];
  const checkable = (scopeData?.authors ?? []).filter((a) => chosen.has(a.id) && connected(a.platformId)).map((a) => a.id);

  /** Without ids those that are chosen; whoever else is asked for is chosen with that, or nothing of it would be seen. */
  const runCheck = async (ids = checkable) => {
    if (!ids.length) return;
    if (ids.some((id) => !chosen.has(id))) setChosen(new Set([...chosen, ...ids]));
    const { taskId } = await syncActions.checkStatus(ids);
    setCheckId(taskId);
  };
  const onChecked = ({ removed }) => {
    setStep('list');
    if (removed) toast(t('sync.removed', { n: removed }), { icon: 'cloud-off', duration: 9000, action: { label: t('connections.show'), onClick: () => setShow({ filter: 'only', n: Date.now() }) } });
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
        <div className={s.main} data-step={step}>
          <ScopePane data={scopeData} chosen={chosen} setChosen={setChosen} onCheck={runCheck} checkable={checkable.length} checkId={checkId} onChecked={onChecked} onClose={onClose} />
          <ChecklistPane authorIds={chosenList} nobody={scopeData?.authors.length === 0} show={show} onCheck={runCheck} checkable={checkable.length} platforms={platforms}
            blocked={[...new Set((scopeData?.authors ?? []).filter((a) => chosen.has(a.id) && !connected(a.platformId)).map((a) => a.platformId))]
              .map((pid) => platforms.find((p) => p.id === pid)).filter((p) => p?.syncable)} />
        </div>
      </div>
    </Sheet>
  );
}

/** onCheck(author ids), without any those that are chosen · onChecked(result): the check that was asked for is done, and what it found is in the list */
function ScopePane({ data, chosen, setChosen, onCheck, checkable, checkId, onChecked, onClose }) {
  const t = useT();
  const fmt = useFormat();
  const tasks = useTasks();
  const task = checkId ? tasks.find((x) => x.id === checkId) : null;
  const running = task && (task.state === 'running' || task.state === 'queued');
  const [connectFor, setConnectFor] = useState(null);
  const connectAnchor = useRef(null), pane = useRef(null);
  useEffect(() => { if (task?.state === 'done') onChecked(task.result); }, [task?.state]); // eslint-disable-line react-hooks/exhaustive-deps

  const platforms = data?.platforms ?? [];
  const live = (pid) => platforms.find((p) => p.id === pid)?.connection === 'connected';
  // whose section is opened: that of a platform that has just been connected, and as long as nobody is chosen those of all that are
  const [reveal, setReveal] = useState(null);
  const wasLive = useRef(null), liveIds = platforms.filter((p) => p.syncable && live(p.id)).map((p) => p.id);
  useEffect(() => {
    if (!data) return;
    const fresh = liveIds.filter((id) => !(wasLive.current ?? (chosen.size || data.authors.some((a) => a.checkedAt) ? liveIds : [])).includes(id));
    wasLive.current = liveIds;
    if (fresh.length) setReveal({ ids: fresh, n: Date.now() });
  }, [liveIds.join()]); // eslint-disable-line react-hooks/exhaustive-deps
  // somebody new on a list is brought into view, once the list that has them is here
  const wanted = useRef(false);
  useAuthorListNews(platforms, (platformId, { added }) => {
    if (!added) return;
    wanted.current = true;
    setReveal({ ids: [platformId], others: true, n: Date.now() });
  });
  useEffect(() => {
    if (!wanted.current) return undefined;
    const id = setTimeout(() => { const first = pane.current?.querySelector('[data-mark="new"]'); if (first) { wanted.current = false; first.closest('button').scrollIntoView({ block: 'center', behavior: calm() ? 'auto' : 'smooth' }); } }, 60);
    return () => clearTimeout(id);
  }, [data, reveal]);
  if (!data) return <aside className={s.scope} />;

  const syncable = platforms.filter((p) => p.syncable);
  const connect = (platformId) => { connectAnchor.current = pane.current.querySelector(`[data-connect="${platformId}"]`); setConnectFor(platformId); };
  const check = { icon: 'refresh', label: t('sync.check') };
  const authorMenu = (a) => {
    const platform = platforms.find((p) => p.id === a.platformId);
    const also = [[live(a.platformId) && { ...check, onClick: () => onCheck([a.id]) }, { icon: 'select', label: t('sync.onlyAuthor'), onClick: () => setChosen(new Set([a.id])) }]];
    return a.inLibrary ? { type: 'author', author: a, platform, at: 'sync', leave: onClose, also }
      : { type: 'listed', look: <Avatar src={a.avatar} name={a.name} size={40} />, title: a.name, sub: platform.name, also: [...also, [a.url && { icon: 'arrow-up-right', label: t('author.openOn', { platform: platform.name }), onClick: () => window.open(a.url, '_blank', 'noreferrer') }]] };
  };
  const platformMenu = (p) => ({
    type: 'platform', platform: p, files: data.authors.some((a) => a.platformId === p.id && a.postCount), leave: onClose,
    also: [[live(p.id) ? { icon: 'users', label: t('sync.refresh'), onClick: () => syncActions.refreshAuthors(p.id) } : { icon: 'plug', label: t(p.connection === 'expired' ? 'connections.signInAgain' : 'sync.connect'), onClick: () => connect(p.id) }]],
  });
  const paneMenu = () => (checkable || chosen.size ? { type: 'listed', here: true, also: [[checkable > 0 && { ...check, onClick: () => onCheck() }, chosen.size > 0 && { icon: 'close', label: t('common.selectNone'), onClick: () => setChosen(new Set()) }]] } : null);

  return (
    <aside ref={pane} className={s.scope} {...about(paneMenu)}>
      <div className={s.paneTitle}><span className={s.step}>1</span>{t('sync.scope')}</div>
      <AuthorSelector layout="stacked" className={s.scopeList} showEmpty reveal={reveal}
        authors={data.authors} platforms={syncable} value={[...chosen]} onChange={(ids) => setChosen(new Set(ids))}
        apart={{ is: isNew, label: t('sync.notSaved') }}
        isDisabled={(a) => !live(a.platformId) && !chosen.has(a.id)}
        platformProps={(p) => about(() => platformMenu(p))} authorProps={(a) => about(() => authorMenu(a))}
        platformAside={(p) => (live(p.id)
          ? <><RefreshAuthors platform={p} /><StatusDot status="connected" /></>
          : <button type="button" className={s.connect} data-status={p.connection} data-connect={p.id} onClick={(e) => { e.stopPropagation(); connect(p.id); }}>
              <StatusDot status={p.connection} />{t(isSigningIn(p.connection) ? 'connections.signingIn' : 'sync.connect')}
            </button>)}
        authorMark={(a) => isMarked(a) && <AuthorMark author={a} platform={platforms.find((p) => p.id === a.platformId).name} />}
        authorMeta={(a) => (
          <span className={s.authorMeta}>
            {a.checkedAt ? t('sync.checkedAt', { date: fmt.relative(a.checkedAt) }) : t('sync.neverChecked')}
            {a.counts?.unsynced > 0 && <span className={`${s.badge} num`}>{t('sync.unsyncedN', { n: a.counts.unsynced })}</span>}
          </span>
        )} />
      <div className={s.scopeFoot}>
        {running ? (
          <div className={s.checking}>
            <div className={s.checkingHead}>
              <span>{t(`tasks.stages.${task.stage}`)}</span>
              <span className="num">{t('sync.authorProgress', { done: task.processed, total: task.total })}</span>
            </div>
            <ProgressBar value={task.processed} max={task.total} indeterminate={task.stage === 'connecting' || task.state === 'queued'} />
          </div>
        ) : task?.state === 'failed' ? (
          <div className={s.failed}><Icon name="alert" size={15} />{t(`tasks.errors.${task.error?.code}`, { platform: platforms.find((p) => p.id === task.error?.platformId)?.name })}</div>
        ) : null}
        <Button variant="primary" size="lg" icon="refresh" className={s.checkBtn} disabled={!checkable || running} loading={running} onClick={() => onCheck()}>
          {t('sync.check')}{checkable > 0 && <span className={s.btnCount}>{checkable}</span>}
        </Button>
      </div>
      <Popover open={!!connectFor} onClose={() => setConnectFor(null)} anchor={connectAnchor} placement="right-start" label={t('connections.title')} className={s.connPop} headed>
        <ConnectionsPanel focus={connectFor} />
      </Popover>
    </aside>
  );
}

/** nobody: there is no author at all, neither in the library nor on a list: no platform was connected yet */
function ChecklistPane({ authorIds, nobody, show, onCheck, checkable, blocked, platforms }) {
  const t = useT();
  const { data: lists, loading } = useChecklists(authorIds);
  const [connect, setConnect] = useState(null);
  const anchor = useRef(null);
  const checked = (lists ?? []).filter((l) => l.checkedAt);

  if (nobody) return <section className={s.listPane}><div className={s.first}><h3>{t('sync.connectFirst')}</h3><ConnectBoard /></div></section>;
  if (!authorIds.length) return <section className={s.listPane}><div className={s.center}><Empty title={t('sync.pickHint')} /></div></section>;
  if (!lists && loading) return <section className={s.listPane} />;
  if (!checked.length) {
    // nothing to show yet: either check now, or connect the platform first
    const first = !checkable && blocked[0];
    return (
      <section className={s.listPane}>
        <div className={s.center}>
          {first ? (
            <Empty title={t('sync.notConnected', { platform: first.name })} action={
              <Button ref={anchor} variant="primary" icon="plug" onClick={() => setConnect(first.id)}>{t('sync.connect')}</Button>
            } />
          ) : (
            <Empty title={t('sync.emptyList')} action={<Button variant="primary" icon="refresh" disabled={!checkable} onClick={() => onCheck()}>{t('sync.check')}</Button>} />
          )}
        </div>
        <Popover open={!!connect} onClose={() => setConnect(null)} anchor={anchor} placement="bottom-center" label={t('connections.title')} className={s.connPop} headed>
          <ConnectionsPanel focus={connect} />
        </Popover>
      </section>
    );
  }
  return <Checklist lists={checked} platforms={platforms} show={show} onCheck={onCheck} canCheck={(a) => platforms.find((p) => p.id === a.platformId)?.connection === 'connected'} />;
}
