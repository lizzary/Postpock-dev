import { useEffect, useRef, useState } from 'react';
import { backupActions, useBackup, useBackupChanges, useDatabases, useTasks } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { useKept } from '../../lib/useKept.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, IconButton } from '../../components/controls.jsx';
import { DatabaseSelect } from '../../components/database.jsx';
import { Sheet } from '../../components/overlay.jsx';
import { Spinner, toast, undoToast } from '../../components/feedback.jsx';
import { Timeline, snapshotTitle } from './Timeline.jsx';
import { Changes } from './Changes.jsx';
import { CreateDialog, ExportDialog, ImportFlow, LastDialog, LoadDialog } from './BackupDialogs.jsx';
import { Unreadable } from './Unreadable.jsx';
import s from './BackupSheet.module.css';

/** Data security. Every database has a history of its own: databaseId is the one that is shown first, and that is the primary one if nothing else is asked for. */
export default function BackupSheet({ open, onClose, databaseId, nonce }) {
  const t = useT();
  const { list, primary, several } = useDatabases();
  const [chosen, setChosen] = useState(databaseId);
  const [held, setHeld] = useState(false);            // a dialog lies over it
  useEffect(() => { if (open) setChosen(databaseId); }, [open, nonce]); // eslint-disable-line react-hooks/exhaustive-deps
  const database = several ? list.find((l) => l.id === chosen && l.available) ?? primary : undefined;
  return (
    <Sheet open={open} onClose={held ? undefined : onClose} label={t('backup.title')}>
      <Backup key={`${nonce} ${database?.id}`} open={open} database={database} onDatabase={setChosen} onHold={setHeld} onClose={onClose} />
    </Sheet>
  );
}

/** One history: the snapshot timeline, what changed, and taking, loading, exporting and importing snapshots. database: whose it is, while there are several */
function Backup({ open, database, onDatabase, onHold, onClose }) {
  const t = useT();
  const fmt = useFormat();
  const databaseId = database?.id;
  const { data: fetched, error, trouble, loading, refetch } = useBackup(open, databaseId);
  // with trouble nothing can be done here, whatever was shown before. It stays on the page while it is looked at again
  const unread = useKept(error && (trouble || !fetched) ? { trouble, error } : null, loading);
  const { primary } = useDatabases(), folder = (database ?? primary)?.path;
  const tasks = useTasks();
  const [selected, setSelected] = useState('now');
  const [dialog, setDialog] = useState(null);         // { kind: 'load' | 'last' | 'export' | 'import', snap? }
  const [naming, setNaming] = useState(false);
  const [leaving, setLeaving] = useState(null);
  const data = useKept(fetched, !open || !!leaving);
  const [fresh, setFresh] = useState(() => new Set());
  const known = useRef(null);
  const [backupDir, setBackupDir] = useState('');
  const timeline = useRef(null);
  const returning = useRef(null);                     // a deleted snapshot that is on its way back

  useEffect(() => { onHold(!!dialog); return () => onHold(false); }, [dialog, onHold]);
  const shut = !!unread;
  useEffect(() => { if (shut) { setDialog(null); setNaming(false); } }, [shut]);
  useEffect(() => {
    if (open && !backupDir) backupActions.defaultDirectory().then((dir) => setBackupDir((current) => current || dir), () => {});
  }, [open, backupDir]);

  // frames that were not on the wall a moment ago (just created or imported) are hung with a little swing
  useEffect(() => {
    if (!data) return undefined;
    const ids = data.snapshots.map((x) => x.id);
    const before = known.current;
    known.current = new Set(ids);
    if (!before) return undefined;
    const added = ids.filter((id) => !before.has(id));
    if (!added.length) return undefined;
    if (added.includes(returning.current)) { setSelected(returning.current); returning.current = null; }
    setFresh(new Set(added));
    const id = setTimeout(() => setFresh(new Set()), 1600);
    return () => clearTimeout(id);
  }, [data]);

  const developing = tasks.find((x) => x.type === 'snapshot-create' && (!databaseId || x.databaseId === databaseId) && (x.state === 'running' || x.state === 'queued'));

  const snaps = data?.snapshots ?? [];
  const snap = snaps.find((x) => x.id === selected) ?? null;
  useEffect(() => { if (data && selected !== 'now' && !snap && !leaving) setSelected('now'); }, [data, snap, selected, leaving]);
  const history = useBackupChanges(open && snap ? snap.id : null, databaseId);
  const broken = !!snap && history.trouble?.snapshot?.id === snap.id;
  const head = snaps.find((x) => x.id === data?.head) ?? null;
  const pending = data?.pending.total ?? 0;
  const busy = !!developing;

  const create = async (name, authorIds) => {
    const res = await backupActions.create(name, authorIds, databaseId);
    if (res.ok) res.done.then((result) => {
      if (result.ok) toast(t('backup.created'), { tone: 'ok', icon: 'snapshot' });
    });
    return res.ok;
  };
  /** Only the service can tell whether this would erase the entire history. */
  const remove = async (target) => {
    if (leaving) return;
    const i = snaps.indexOf(target), next = snaps[i + 1] ?? snaps[i - 1];
    setLeaving(target.id);
    if (next) {
      setSelected(next.id);
      timeline.current.hold();
      timeline.current.focus(next.id);
    }
    const { ok, error } = await backupActions.remove(target.id, { databaseId });
    if (!ok) {
      setLeaving(null);
      setSelected(target.id);
      if (error === 'last') setDialog({ kind: 'last', snap: target });
      return;
    }
    if (!next) setSelected('now');
    setTimeout(() => setLeaving(null), 420); // keep the old cards until the fold animation ends
    offerBack(target);
  };
  const offerBack = (target) => {
    const takeBack = async () => {
      returning.current = target.id;
      timeline.current?.hold();
      const result = await backupActions.restore(target.id, databaseId);
      if (!result.ok) {
        returning.current = null;
        if (['notFound', 'conflict'].includes(result.error)) toast(t('common.undoLate'), { tone: 'warn' });
      }
    };
    undoToast(t('deletion.done', { name: snapshotTitle(t, fmt, target) }), { icon: 'trash', label: t('common.undo'), onUndo: takeBack });
  };
  /** → are other snapshots in the way right now? */
  const removeLast = async (target) => {
    const { ok, erased, error } = await backupActions.remove(target.id, { databaseId, last: true });
    if (error === 'busy') return true;
    setDialog(null);
    setSelected('now');
    // it is no longer the last one when another device has created one in the meantime
    if (erased) toast(t('backup.last.done'), { icon: 'trash' }); else if (ok) offerBack(target);
    return false;
  };

  const header = (
    <header className={s.head}>
      <span className={s.mark}><Icon name="snapshot" size={19} /></span>
      <h2 className={s.title}>{t('backup.title')}</h2>
      {database && <DatabaseSelect size="sm" className={s.database} value={databaseId} onChange={onDatabase} />}
      {!unread && (
        <>
          <Button variant="ghost" size="sm" icon="import" onClick={() => setDialog({ kind: 'import' })}>{t('backup.import')}</Button>
          <Button variant="ghost" size="sm" icon="export" disabled={!snaps.length} onClick={() => setDialog({ kind: 'export' })}>{t('backup.export')}</Button>
          <span className={s.headSep} />
        </>
      )}
      <IconButton icon="close" label={t('common.close')} onClick={onClose} />
    </header>
  );
  if (unread) return <div className={s.sheet} data-unread>{header}<Unreadable {...unread} folder={folder && folder.replace(/\\$/, '') + '\\history'} checking={loading} onCheck={refetch} /></div>;

  const index = snap ? snaps.indexOf(snap) : -1;
  return (
    <>
      <div className={s.sheet}>
        {header}

        <div className={s.wall}>
          {data ? (
            <Timeline ref={timeline} snapshots={snaps} head={data.head} pending={pending} selected={selected} onSelect={setSelected} onDelete={remove}
              developing={developing} fresh={fresh} leaving={snaps.length > 1 ? leaving : null} />
          ) : <div className={s.wallWait}><Spinner size={20} /></div>}
          {data && !snaps.length && !developing && (
            <div className={s.firstTime}>
              <h3>{t('backup.emptyTitle')}</h3>
              <p>{t('backup.emptyBody')}{data.estimatedBytes > 0 && t('backup.estimate', { size: fmt.bytes(data.estimatedBytes) })}</p>
            </div>
          )}
        </div>

        <div className={s.detail}>
          <aside className={s.about} key={selected}>
            {selected === 'now' || !snap ? (
              <>
                <span className={s.kicker}>{developing ? t('backup.creating') : t('backup.current')}</span>
                {data && <h3 className={`${s.aboutTitle} num`}>{pending ? t('backup.changesN', { n: fmt.number(pending) }) : t('backup.allSaved')}</h3>}
                {head && <p className={s.aboutMeta}>{t('backup.comparedTo', { name: snapshotTitle(t, fmt, head) })}</p>}
                {data && <p className={`${s.aboutMeta} num`}>{t('backup.contains', { authors: fmt.number(data.current.authors), posts: fmt.number(data.current.posts) })}</p>}
              </>
            ) : (
              <>
                <span className={`${s.kicker} num`}>
                  {fmt.dateTime(snap.createdAt)}
                  {snap.source === 'imported' && <i className={s.importTag}>{t('backup.imported')}</i>}
                </span>
                <h3 className={s.aboutTitle}>{snapshotTitle(t, fmt, snap)}</h3>
                <p className={`${s.aboutMeta} num`}>{t('backup.contains', { authors: fmt.number(snap.totals.authors), posts: fmt.number(snap.totals.posts) })}</p>
                <p className={s.aboutSub}>{index > 0 ? t('backup.sincePrev') : t('backup.first')}</p>
                {snap.id === data.head && <p className={s.headNote}><span className={s.headDot} />{t('backup.basedOn')}</p>}
                <div className={s.aboutActions}>
                  <Button icon="history" disabled={busy || broken} onClick={() => setDialog({ kind: 'load', snap })}>{t('backup.load')}</Button>
                  <Button variant="ghost" icon="export" disabled={broken} onClick={() => setDialog({ kind: 'export', snap })}>{t('backup.exportOne')}</Button>
                  <Button variant="ghost" icon="trash" className={s.deleteBtn} disabled={!!leaving} onClick={() => remove(snap)}>{t('backup.delete')}</Button>
                </div>
              </>
            )}
          </aside>
          <Changes data={snap ? (history.settled ? history.data : null) : data?.working} directory={data?.directory} loading={history.loading} error={snap ? history.error : null} onRetry={history.refetch}
            baseName={selected === 'now' ? (head ? snapshotTitle(t, fmt, head) : null) : (index > 0 ? snapshotTitle(t, fmt, snaps[index - 1]) : null)}
            onNavigate={onClose} />
        </div>

        <footer className={s.foot}>
          <span className={s.storage}>
            <Icon name="database" size={16} />
            <span className="num">{data ? t('backup.storage', { size: fmt.bytes(data.storage) }) : ' '}</span>
            {data && <span className={`${s.count} num`}>{t('backup.count', { n: snaps.length })}</span>}
          </span>
          <span className={s.dbPath} title={data?.dbPath}>{data?.dbPath}</span>
          <Button variant="primary" icon="snapshot" loading={busy} disabled={!data || busy || !pending} onClick={() => setNaming(true)}>
            {busy ? t('backup.creating') : t('backup.create')}
          </Button>
        </footer>
      </div>

      <CreateDialog open={naming} onClose={() => setNaming(false)} pending={data?.pending} directory={data?.directory} onCreate={create} />
      <LoadDialog snap={dialog?.kind === 'load' ? dialog.snap : null} database={database} pending={pending} onClose={() => setDialog(null)}
        onLoaded={(x) => { setDialog(null); setSelected(x.id); toast(t('backup.loaded', { name: snapshotTitle(t, fmt, x) }), { tone: 'ok', icon: 'history' }); }} />
      <LastDialog snap={dialog?.kind === 'last' ? dialog.snap : null} storage={data?.storage} onClose={() => setDialog(null)} onConfirm={removeLast} />
      <ExportDialog open={dialog?.kind === 'export'} initial={dialog?.snap?.id} snapshots={snaps} database={database} backupDir={backupDir} onClose={() => setDialog(null)}
        onStarted={(n, dir) => { setBackupDir(dir); toast(t('backup.exportStarted', { n }), { tone: 'ok', icon: 'export' }); }} />
      <ImportFlow open={dialog?.kind === 'import'} database={database} backupDir={backupDir} onClose={() => setDialog(null)} onStarted={() => toast(t('backup.importStarted'), { tone: 'ok', icon: 'import' })} />
    </>
  );
}
