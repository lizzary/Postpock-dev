import { useEffect, useState } from 'react';
import { storageActions, useDatabases, useTasks } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useKept } from '../../lib/useKept.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, Checkbox } from '../../components/controls.jsx';
import { Drum } from '../../components/database.jsx';
import { Dialog } from '../../components/overlay.jsx';
import { toast } from '../../components/feedback.jsx';
import { useReasons } from './words.js';
import s from './DatabaseDialogs.module.css';

const Problem = ({ children }) => (children ? <p className={s.problem} role="alert"><Icon name="alert" size={15} />{children}</p> : null);

/** What goes through a platform account, and is canceled when that is another one. */
const SYNCING = new Set(['sync', 'status-check', 'update-check']);

/**
 * Whose settings and accounts apply is about to change, and that can be seen all over the app: so it says what is going to, and offers
 * to take the settings along. database: the one that is to be the primary one · from: the one that is · onStart([IDs of both]): it is about to happen
 */
export function PromoteDialog({ database, from, onStart, onClose }) {
  const t = useT();
  const why = useReasons();
  const shown = useKept(database, !database), before = useKept(from, !database);
  const syncing = useTasks().filter((x) => SYNCING.has(x.type) && (x.state === 'running' || x.state === 'queued')).length, stopped = useKept(syncing, !database);
  const [take, setTake] = useState(false);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState(null);
  useEffect(() => { if (database) { setTake(false); setProblem(null); } }, [database]);
  const start = async () => {
    setBusy(true);
    setProblem(null);
    const copied = take ? await storageActions.copySettings([shown.id]) : { ok: true };
    if (copied.ok) onStart([before.id, shown.id]);
    const { ok, error } = copied.ok ? await storageActions.promote(shown.id) : copied;
    setBusy(false);
    if (!ok) { onStart([]); setProblem(why.refusal(error)); return; }
    onClose();
    toast(t('databases.promoted', { name: shown.name }), { tone: 'ok', icon: 'moon' });
  };
  return (
    <Dialog open={!!database} onClose={onClose} dismissible={!busy} title={t('databases.promoteTitle', { name: shown?.name })}
      footer={<>
        <Button variant="ghost" disabled={busy} onClick={onClose}>{t('common.cancel')}</Button>
        <Button variant="primary" icon="moon" loading={busy} disabled={busy} onClick={start} data-autofocus>{t('databases.promote')}</Button>
      </>}>
      <p className={s.says}>{t('databases.promoteBody', { name: shown?.name })}</p>
      <p className={s.says}>{t('databases.promoteKept', { name: before?.name })}</p>
      {stopped > 0 && <Problem>{t('databases.promoteStops', { n: stopped })}</Problem>}
      <Checkbox className={s.take} checked={take} disabled={busy} onChange={setTake} label={<span className={s.label}>{t('databases.takeSettings')}<small>{t('databases.takeExcept')}</small></span>} />
      <Problem>{problem}</Problem>
    </Dialog>
  );
}

/** Taking a database out can be undone, so this is only asked when something would be lost. tasks: how many are at work there */
export function UnmountDialog({ database, tasks, onClose, onConfirm }) {
  const t = useT();
  const shown = useKept(database, !database), count = useKept(tasks, !database);
  if (!shown) return null;
  return (
    <Dialog open={!!database} onClose={onClose} size="sm" title={t(shown.available ? 'databases.unmountTitle' : 'databases.forgetTitle', { name: shown.name })}
      footer={<>
        <Button variant="ghost" onClick={onClose} data-autofocus>{t('common.cancel')}</Button>
        <Button variant="danger" onClick={() => onConfirm(shown)}>{t(shown.available ? 'databases.unmount' : 'common.remove')}</Button>
      </>}>
      <p className={s.says}>{shown.available ? t('databases.unmountTasks', { n: count }) : t(shown.needs ? 'databases.forgetUpdate' : 'databases.forgetBody')}</p>
    </Dialog>
  );
}

/** The settings of the primary database for others, which then look and work the same when they are opened on their own. */
export function CopySettingsDialog({ open, onClose }) {
  const t = useT();
  const why = useReasons();
  const { list, primary } = useDatabases();
  const others = list.filter((d) => !d.primary);
  const [left, setLeft] = useState([]);                   // those that were taken out of the choice
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState(null);
  useEffect(() => { if (open) { setLeft([]); setProblem(null); } }, [open]);
  const chosen = others.filter((d) => d.available && !left.includes(d.id)).map((d) => d.id);
  const start = async () => {
    setBusy(true);
    setProblem(null);
    const { ok, error } = await storageActions.copySettings(chosen);
    setBusy(false);
    if (!ok) { setProblem(why.refusal(error)); return; }
    onClose();
    toast(t('databases.copy.done', { n: chosen.length }), { tone: 'ok', icon: 'sliders' });
  };
  return (
    <Dialog open={open} onClose={onClose} dismissible={!busy} title={t('databases.copy.title')}
      footer={<>
        <Button variant="ghost" disabled={busy} onClick={onClose}>{t('common.cancel')}</Button>
        <Button variant="primary" loading={busy} disabled={busy || !chosen.length} onClick={start} data-autofocus>{t('databases.copy.start', { n: chosen.length })}</Button>
      </>}>
      <p className={s.says}>{t('databases.copy.body', { name: primary?.name })}</p>
      <ul className={s.choice}>
        {others.map((d) => (
          <li key={d.id}>
            <Checkbox className={s.pick} checked={chosen.includes(d.id)} disabled={busy || !d.available} onChange={(on) => setLeft((cur) => (on ? cur.filter((id) => id !== d.id) : [...cur, d.id]))}
              label={<span className={s.database}><Drum database={d} size={22} /><span className={s.label}>{d.name}<small>{d.available ? d.path : why.of(d)}</small></span></span>} />
          </li>
        ))}
      </ul>
      <dl className={s.what}>
        <dt>{t('databases.copy.goes')}</dt><dd>{t('databases.copy.with')}</dd>
        <dt>{t('databases.copy.stays')}</dt><dd>{t('databases.copy.without')}</dd>
      </dl>
      <Problem>{problem}</Problem>
    </Dialog>
  );
}
