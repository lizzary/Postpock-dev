import { useEffect, useRef, useState } from 'react';
import { backupActions } from '../../../bridge/index.js';
import { errorText } from '../../../i18n/errors.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { useKept } from '../../lib/useKept.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, Checkbox, Field, TextInput } from '../../components/controls.jsx';
import { Dialog } from '../../components/overlay.jsx';
import { ProgressBar, Spinner } from '../../components/feedback.jsx';
import { FolderPicker } from '../folders/FolderPicker.jsx';
import { snapshotTitle } from './Timeline.jsx';
import { AuthorSelector } from '../../components/AuthorSelector.jsx';
import s from './BackupSheet.module.css';

/** A tiny framed collage of a snapshot, for dialogs and lists. */
export function Thumb({ snap, size = 'md' }) {
  return (
    <span className={`${s.thumb} ${s[`thumb_${size}`]}`}>
      <span className={s.collage} data-n={Math.min(4, snap.previews.length)}>
        {snap.previews.slice(0, 4).map((url, k) => <img key={k} src={url} alt="" draggable={false} loading="lazy" />)}
      </span>
    </span>
  );
}

/** The snapshot a dialog is about. */
function SnapCard({ snap }) {
  const t = useT();
  const fmt = useFormat();
  return (
    <div className={s.snapCard}>
      <Thumb snap={snap} size="lg" />
      <div className={s.snapCardText}>
        <div className={s.snapCardTitle}>{snapshotTitle(t, fmt, snap)}</div>
        <div className={`${s.snapCardMeta} num`}>{fmt.dateTime(snap.createdAt)}</div>
        <div className={`${s.snapCardMeta} num`}>{t('backup.contains', { authors: fmt.number(snap.totals.authors), posts: fmt.number(snap.totals.posts) })}</div>
      </div>
    </div>
  );
}

// ------------------------------------------------------------------ create
/**
 * Name the snapshot and choose whose changes it saves. Authors with unsaved changes start chosen; the count below
 * follows the choice (platforms, page settings and deleted authors belong to the whole database and always go in). When
 * nothing else has changed, nobody has to be chosen.
 */
export function CreateDialog({ open, onClose, pending, directory, onCreate }) {
  const t = useT();
  const fmt = useFormat();
  const [name, setName] = useState('');
  const [ids, setIds] = useState([]);
  const [tried, setTried] = useState(false);
  const [busy, setBusy] = useState(false);
  const changes = new Map((pending?.authors ?? []).map((a) => [a.id, a.changes]));
  const changed = [...changes.keys()];
  useEffect(() => { if (open) { setName(''); setIds(changed); setTried(false); } }, [open]); // eslint-disable-line react-hooks/exhaustive-deps
  const shared = pending?.shared ?? 0, needed = changed.length > 0 || !shared;
  const total = ids.reduce((n, id) => n + (changes.get(id) ?? 0), 0) + (ids.length || !needed ? shared : 0);
  const problem = needed && !ids.length ? t('backup.needAuthors') : !total ? t('backup.nothingForAuthors') : null;
  const submit = async () => {
    setTried(true);
    if (problem || busy) return;
    setBusy(true);
    const accepted = await onCreate(name.trim() || t('backup.untitled', { date: fmt.dateTime(new Date().toISOString()) }), ids);
    setBusy(false);
    if (accepted) onClose();
  };
  // authors with something to save come first in every platform
  const authors = [...(directory?.authors ?? [])].sort((a, b) => (changes.get(b.id) ?? 0) - (changes.get(a.id) ?? 0));
  return (
    <Dialog open={open} onClose={onClose} size="lg" title={t('backup.create')}
      footer={<>
        <span className={`${s.willSave} num`} data-problem={tried && !!problem}>
          {tried && problem ? <><Icon name="alert" size={14} />{problem}</> : <><i />{t('backup.willSave', { n: fmt.number(total) })}</>}
        </span>
        <Button variant="ghost" onClick={onClose}>{t('common.cancel')}</Button>
        <Button variant="primary" icon="snapshot" loading={busy} disabled={busy || (tried && !!problem)} onClick={submit}>{t('backup.create')}</Button>
      </>}>
      <div className={s.dialogBody}>
        <Field label={t('backup.name')}>
          <TextInput value={name} onChange={(e) => setName(e.target.value)} placeholder={t('backup.namePlaceholder')} maxLength={80} data-autofocus
            onKeyDown={(e) => { if (e.key === 'Enter') submit(); }} />
        </Field>
        <Field label={t('backup.authors')} aside={(
          <span className={s.miniActions}>
            <button type="button" disabled={!changed.length} onClick={() => { setIds(changed); setTried(false); }}>
              {t('backup.onlyChanged')} <span className="num">{changed.length}</span>
            </button>
          </span>
        )}>
          <div className={s.authorBox}>
            <AuthorSelector authors={authors} platforms={directory?.platforms ?? []} value={ids} className={s.authorPicker}
              onChange={(next) => { setIds(next); setTried(false); }}
              authorMeta={(a) => (changes.get(a.id)
                ? <span className={s.authorChanges}>{t('backup.authorChanges', { n: fmt.number(changes.get(a.id)) })}</span>
                : <span className={s.authorQuiet}>{t('backup.noChanges')}</span>)} />
          </div>
        </Field>
      </div>
    </Dialog>
  );
}

// ------------------------------------------------------------------ load
/** database: the one it is loaded in, while there are several */
export function LoadDialog({ snap, database, pending, onClose, onLoaded }) {
  const t = useT();
  const fmt = useFormat();
  const [saveFirst, setSaveFirst] = useState(false);
  const [progress, setProgress] = useState(null);
  const [problem, setProblem] = useState(null);       // why it could not be loaded
  const loading = !!progress;
  const [shown, setShown] = useState(snap);
  useEffect(() => { if (snap) { setShown(snap); setSaveFirst(false); setProgress(null); setProblem(null); } }, [snap]);
  const load = async () => {
    setProblem(null);
    setProgress({ stage: 'queued' });
    const res = await backupActions.load(shown.id, { databaseId: database?.id, saveFirst, onProgress: setProgress });
    setProgress(null);
    if (res.ok) onLoaded(shown); else if (res.error !== 'AbortError') setProblem(res.problem);
  };
  return (
    <Dialog open={!!snap} onClose={loading ? () => {} : onClose} dismissible={!loading} size="md" title={t('backup.loadTitle')}
      footer={<>
        <Button variant="ghost" disabled={loading} onClick={onClose}>{t('common.cancel')}</Button>
        <Button variant="danger" icon="history" loading={loading} disabled={loading} onClick={load} data-autofocus>{t('backup.loadAction')}</Button>
      </>}>
      {shown && (
        <div className={s.dialogBody}>
          <SnapCard snap={shown} />
          {loading ? (
            <div className={s.loadingBox}>
              <span><Spinner size={15} />{t(`tasks.stages.${progress.stage || 'queued'}`)}{progress.total > 0 && ' · ' + fmt.percent(progress.done / progress.total)}</span>
              <ProgressBar value={progress.done} max={progress.total || 1} indeterminate={!progress.total} />
            </div>
          ) : (
            <>
              {problem ? (
                <div className={s.warn} data-tone="danger" role="alert">
                  <Icon name="x-circle" size={18} />
                  <div>
                    <p className={s.warnTitle}>{t('backup.loadFailed')}</p>
                    <p className={s.warnBody}>{errorText(t, problem)}</p>
                  </div>
                </div>
              ) : (
                <div className={s.warn}>
                  <Icon name="alert" size={18} />
                  <div>
                    <p className={s.warnTitle}>{t('backup.loadWarn')}</p>
                    <p className={`${s.warnBody} num`}>{pending > 0 ? t('backup.loadPending', { n: fmt.number(pending) }) : t('backup.loadClean')}</p>
                    {database && <p className={s.warnBody}>{t('backup.onlyDatabase', { name: database.name })}</p>}
                  </div>
                </div>
              )}
              {pending > 0 && <Checkbox checked={saveFirst} onChange={setSaveFirst} label={t('backup.saveFirst')} className={s.saveFirst} />}
            </>
          )}
        </div>
      )}
    </Dialog>
  );
}

// ------------------------------------------------------------------ deleting the last one
/** The one deletion that can't be undone. storage: what all snapshots take up · onConfirm(snap) → does it have to wait for other work on snapshots? */
export function LastDialog({ snap, storage, onClose, onConfirm }) {
  const t = useT();
  const fmt = useFormat();
  const shown = useKept(snap, !snap), size = useKept(storage, !snap);
  const [busy, setBusy] = useState(false);
  const [waits, setWaits] = useState(false);
  useEffect(() => { if (snap) { setBusy(false); setWaits(false); } }, [snap]);
  const run = async () => {
    setBusy(true);
    try { setWaits(await onConfirm(shown)); } finally { setBusy(false); }
  };
  return (
    <Dialog open={!!snap} onClose={busy ? undefined : onClose} dismissible={!busy} title={t('backup.last.title')}
      footer={<>
        <Button variant="ghost" disabled={busy} onClick={onClose} data-autofocus>{t('common.cancel')}</Button>
        <Button variant="danger" icon="trash" loading={busy} disabled={busy} onClick={run}>{t('backup.last.confirm')}</Button>
      </>}>
      {shown && (
        <div className={s.dialogBody}>
          <SnapCard snap={shown} />
          <div className={s.warn} role="alert">
            <Icon name="alert" size={18} />
            <div>
              <p className={s.warnTitle}>{waits ? t('backup.last.busy') : t('backup.last.body', { name: snapshotTitle(t, fmt, shown) })}</p>
              {!waits && <p className={`${s.warnBody} num`}>{t('backup.last.stays', { size: fmt.bytes(size) })}</p>}
            </div>
          </div>
        </div>
      )}
    </Dialog>
  );
}

// ------------------------------------------------------------------ export
export function ExportDialog({ open, onClose, snapshots, database, initial, backupDir, onStarted }) {
  const t = useT();
  const fmt = useFormat();
  const [ids, setIds] = useState([]);
  const [typed, setDir] = useState(null);
  const dir = typed ?? backupDir;
  const [browsing, setBrowsing] = useState(false);
  const [busy, setBusy] = useState(false);
  useEffect(() => { if (open) { setIds(initial ? [initial] : snapshots.map((x) => x.id)); setBusy(false); } }, [open]); // eslint-disable-line react-hooks/exhaustive-deps
  const toggle = (id, on) => setIds((cur) => (on ? [...cur, id] : cur.filter((x) => x !== id)));
  const start = async () => {
    setBusy(true);
    const res = await backupActions.exportTo({ ids, dir, databaseId: database?.id });
    setBusy(false);
    if (res.ok) { onStarted(ids.length, dir); onClose(); }
  };
  const all = ids.length === snapshots.length;
  return (
    <Dialog open={open} onClose={onClose} size="md" title={t('backup.export')}
      footer={<>
        <Button variant="ghost" onClick={onClose}>{t('common.cancel')}</Button>
        <Button variant="primary" icon="export" loading={busy} disabled={busy || !ids.length || !dir.trim()} onClick={start}>{t('backup.exportStart', { n: ids.length })}</Button>
      </>}>
      <div className={s.dialogBody}>
        <Field label={t('backup.exportPick')} aside={(
          <span className={s.miniActions}>
            <button type="button" disabled={all} onClick={() => setIds(snapshots.map((x) => x.id))}>{t('common.selectAll')}</button>
            <button type="button" disabled={!ids.length} onClick={() => setIds([])}>{t('common.selectNone')}</button>
          </span>
        )}>
          <ul className={s.pickList}>
            {[...snapshots].reverse().map((snap) => (
              <li key={snap.id}>
                <Checkbox className={s.pickRow} checked={ids.includes(snap.id)} onChange={(on) => toggle(snap.id, on)}
                  label={(
                    <span className={s.pickItem}>
                      <Thumb snap={snap} size="sm" />
                      <span className={s.pickText}>
                        <span className={s.pickTitle}>{snapshotTitle(t, fmt, snap)}</span>
                        <span className={`${s.pickMeta} num`}>{fmt.dateTime(snap.createdAt)}</span>
                      </span>
                    </span>
                  )} />
              </li>
            ))}
          </ul>
        </Field>
        <Field label={t('backup.exportTo')}>
          <div className={s.dirRow}>
            <TextInput icon="folder" value={dir} onChange={(e) => setDir(e.target.value)} spellCheck={false} className={s.dirInput} />
            <Button icon="folder-open" onClick={() => setBrowsing(true)}>{t('backup.chooseDir')}</Button>
          </div>
        </Field>
      </div>
      <FolderPicker open={browsing} onClose={() => setBrowsing(false)} onPick={setDir} initialPath={dir} kind="export" />
    </Dialog>
  );
}

// ------------------------------------------------------------------ import
/** Choose an archive first (the folder picker opens straight away), then see what it holds before importing. */
export function ImportFlow({ open, onClose, database, backupDir, onStarted }) {
  const t = useT();
  const fmt = useFormat();
  const [picking, setPicking] = useState(false);
  const [name, setName] = useState('');               // of the archive that was chosen
  const [info, setInfo] = useState(null);
  const [bad, setBad] = useState(null);               // why it cannot be read
  const [busy, setBusy] = useState(false);
  const [reading, setReading] = useState(false);
  const last = useRef(null);
  const picked = useRef(false);
  const inspection = useRef(0);
  useEffect(() => {
    if (open) { setInfo(null); setBad(null); setReading(false); setPicking(true); }
    return () => { inspection.current++; };
  }, [open]);
  useEffect(() => { if (picking) picked.current = false; }, [picking]);
  const pick = async (path, file) => {
    const ticket = ++inspection.current;
    picked.current = true;
    last.current = path.slice(0, path.lastIndexOf('\\') + 1) || backupDir;
    setReading(true);
    setBad(null);
    setInfo(null);
    setName(path.slice(path.lastIndexOf('\\') + 1));
    const res = await backupActions.inspect(path, database?.id);
    if (ticket !== inspection.current) return;
    setReading(false);
    if (res.ok) setInfo({ ...res, size: file.size, modifiedAt: file.modifiedAt });
    else setBad(res.problem);
  };
  const fresh = info?.snapshots.filter((x) => !x.present) ?? [];
  const start = async () => {
    setBusy(true);
    const res = await backupActions.importFrom(info.path, fresh.map((x) => x.id), database?.id);
    setBusy(false);
    if (res.ok) { onStarted(); onClose(); }
  };
  return (
    <>
      <FolderPicker open={open && picking} onClose={() => { setPicking(false); if (!picked.current && !info && !bad) onClose(); }} onPick={pick} initialPath={last.current ?? backupDir} kind="archive" accept={['ppsnap']} />
      <Dialog open={open && !picking && (!!info || !!bad || reading)} onClose={busy ? undefined : onClose} dismissible={!busy} size="md" title={t('backup.import')}
        footer={<>
          <Button variant="ghost" disabled={busy} onClick={onClose}>{t('common.cancel')}</Button>
          <Button variant="primary" icon="import" loading={busy} disabled={busy || !fresh.length} onClick={start}>
            {fresh.length ? t('backup.importStart', { n: fresh.length }) : t('backup.import')}
          </Button>
        </>}>
        <div className={s.dialogBody}>
          <div className={s.archive}>
            <span className={s.archiveIcon}><Icon name="snapshot" size={20} /></span>
            <div className={s.archiveText}>
              <div className={s.archiveName}>{reading ? <Spinner /> : name}</div>
              {database && <div className={s.archiveMeta}>{t('backup.importTo', { name: database.name })}</div>}
              {info && <div className={`${s.archiveMeta} num`}>{fmt.dateSmart(info.modifiedAt)} · {fmt.bytes(info.size)} · {t('backup.importContains', { n: info.snapshots.length })}</div>}
              {bad && <div className={s.archiveBad} role="alert"><Icon name="alert" size={14} />{['invalid', 'notFound', 'checksum'].includes(bad.code) ? t('backup.notArchive') : errorText(t, bad)}</div>}
            </div>
            <Button size="sm" variant="ghost" disabled={reading || busy} onClick={() => setPicking(true)}>{t('backup.importChange')}</Button>
          </div>
          {info && (
            <ul className={s.importList}>
              {info.snapshots.map((x) => (
                <li key={x.id} data-present={x.present}>
                  <Icon name={x.present ? 'check' : 'snapshot'} size={15} />
                  <span className={s.importName}>{x.name || t('backup.untitled', { date: fmt.dateSmart(x.createdAt) })}</span>
                  <span className={`${s.importDate} num`}>{fmt.dateTime(x.createdAt)}</span>
                  {x.present && <span className={s.importPresent}>{t('backup.importPresent')}</span>}
                </li>
              ))}
            </ul>
          )}
          {info && !fresh.length && <p className={s.importNone}>{t('backup.importNone')}</p>}
        </div>
      </Dialog>
    </>
  );
}
