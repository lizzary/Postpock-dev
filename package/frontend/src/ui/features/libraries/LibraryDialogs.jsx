import { useEffect, useState } from 'react';
import { storageActions, useLibraries } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useKept } from '../../lib/useKept.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, Checkbox } from '../../components/controls.jsx';
import { Pocket } from '../../components/library.jsx';
import { Dialog } from '../../components/overlay.jsx';
import { toast } from '../../components/feedback.jsx';
import { reasonText, refusal } from './words.js';
import s from './LibraryDialogs.module.css';

const Problem = ({ children }) => (children ? <p className={s.problem} role="alert"><Icon name="alert" size={15} />{children}</p> : null);

/**
 * Whose settings apply is about to change, and that can be seen all over the app: so it says what is going to, and offers to
 * take the settings along. library: the one that is to be the primary one · from: the one that is
 */
export function PromoteDialog({ library, from, onClose }) {
  const t = useT();
  const shown = useKept(library, !library), before = useKept(from, !library);
  const { list } = useLibraries();
  const [take, setTake] = useState(false);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState(null);
  useEffect(() => { if (library) { setTake(false); setProblem(null); } }, [library]);
  const start = async () => {
    setBusy(true);
    setProblem(null);
    const copied = take ? await storageActions.copySettings([shown.id]) : { ok: true };
    const { ok, error } = copied.ok ? await storageActions.promote(shown.id) : copied;
    setBusy(false);
    if (!ok) { setProblem(refusal(t, error, list)); return; }
    onClose();
    toast(t('libraries.promoted', { name: shown.name }), { tone: 'ok', icon: 'moon' });
  };
  return (
    <Dialog open={!!library} onClose={onClose} dismissible={!busy} title={t('libraries.promoteTitle', { name: shown?.name })}
      footer={<>
        <Button variant="ghost" disabled={busy} onClick={onClose}>{t('common.cancel')}</Button>
        <Button variant="primary" icon="moon" loading={busy} disabled={busy} onClick={start} data-autofocus>{t('libraries.promote')}</Button>
      </>}>
      <p className={s.says}>{t('libraries.promoteBody', { name: shown?.name })}</p>
      <p className={s.says}>{t('libraries.promoteKept', { name: before?.name })}</p>
      <Checkbox className={s.take} checked={take} disabled={busy} onChange={setTake} label={<span className={s.label}>{t('libraries.takeSettings')}<small>{t('libraries.takeExcept')}</small></span>} />
      <Problem>{problem}</Problem>
    </Dialog>
  );
}

/** Taking a library out can be undone, so this is only asked when something would be lost. tasks: how many are at work there */
export function UnmountDialog({ library, tasks, onClose, onConfirm }) {
  const t = useT();
  const shown = useKept(library, !library), count = useKept(tasks, !library);
  if (!shown) return null;
  return (
    <Dialog open={!!library} onClose={onClose} size="sm" title={t(shown.available ? 'libraries.unmountTitle' : 'libraries.forgetTitle', { name: shown.name })}
      footer={<>
        <Button variant="ghost" onClick={onClose} data-autofocus>{t('common.cancel')}</Button>
        <Button variant="danger" onClick={() => onConfirm(shown)}>{t(shown.available ? 'libraries.unmount' : 'common.remove')}</Button>
      </>}>
      <p className={s.says}>{shown.available ? t('libraries.unmountTasks', { n: count }) : t('libraries.forgetBody')}</p>
    </Dialog>
  );
}

/** The settings of the primary library for others, which then look and work the same when they are opened on their own. */
export function CopySettingsDialog({ open, onClose }) {
  const t = useT();
  const { list, primary } = useLibraries();
  const others = list.filter((l) => !l.primary);
  const [left, setLeft] = useState([]);                   // those that were taken out of the choice
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState(null);
  useEffect(() => { if (open) { setLeft([]); setProblem(null); } }, [open]);
  const chosen = others.filter((l) => l.available && !left.includes(l.id)).map((l) => l.id);
  const start = async () => {
    setBusy(true);
    setProblem(null);
    const { ok, error } = await storageActions.copySettings(chosen);
    setBusy(false);
    if (!ok) { setProblem(refusal(t, error, list)); return; }
    onClose();
    toast(t('libraries.copy.done', { n: chosen.length }), { tone: 'ok', icon: 'sliders' });
  };
  return (
    <Dialog open={open} onClose={onClose} dismissible={!busy} title={t('libraries.copy.title')}
      footer={<>
        <Button variant="ghost" disabled={busy} onClick={onClose}>{t('common.cancel')}</Button>
        <Button variant="primary" loading={busy} disabled={busy || !chosen.length} onClick={start} data-autofocus>{t('libraries.copy.start', { n: chosen.length })}</Button>
      </>}>
      <p className={s.says}>{t('libraries.copy.body', { name: primary?.name })}</p>
      <ul className={s.choice}>
        {others.map((l) => (
          <li key={l.id}>
            <Checkbox className={s.pick} checked={chosen.includes(l.id)} disabled={busy || !l.available} onChange={(on) => setLeft((cur) => (on ? cur.filter((id) => id !== l.id) : [...cur, l.id]))}
              label={<span className={s.library}><Pocket library={l} size={18} /><span className={s.label}>{l.name}<small>{l.available ? l.path : reasonText(t, l.problem)}</small></span></span>} />
          </li>
        ))}
      </ul>
      <dl className={s.what}>
        <dt>{t('libraries.copy.goes')}</dt><dd>{t('libraries.copy.with')}</dd>
        <dt>{t('libraries.copy.stays')}</dt><dd>{t('libraries.copy.without')}</dd>
      </dl>
      <Problem>{problem}</Problem>
    </Dialog>
  );
}
