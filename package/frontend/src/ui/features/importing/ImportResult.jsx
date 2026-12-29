import { useState } from 'react';
import { importActions, useTasks } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { useKept } from '../../lib/useKept.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button } from '../../components/controls.jsx';
import { Dialog } from '../../components/overlay.jsx';
import s from './ImportResult.module.css';

/** What an import left out, and why. In the tab it was started from these files can be tried again. */
export default function ImportResult({ open, onClose, taskId }) {
  const t = useT();
  const fmt = useFormat();
  const found = useTasks().find((x) => x.id === taskId);
  const task = useKept(found, !found);              // the history can be cleared meanwhile
  const [busy, setBusy] = useState(false);
  if (!task) return null;
  const { rows, again } = importActions.failures(task), saved = task.result?.saved ?? 0;
  const retry = async () => {
    setBusy(true);
    try { await again(); onClose(); } catch { /* The request client reports submission errors. */ }
    finally { setBusy(false); }
  };
  return (
    <Dialog open={open} onClose={onClose} title={t('import.result')}
      footer={<>
        <Button variant="ghost" onClick={onClose}>{t('common.close')}</Button>
        {again && <Button variant="primary" icon="refresh" loading={busy} disabled={busy} onClick={retry}>{t('import.again', { n: fmt.number(rows.length) })}</Button>}
      </>}>
      <p className={s.sum}>{saved ? t('import.partly', { n: fmt.number(saved), failed: fmt.number(rows.length) }) : t('import.failed', { n: fmt.number(rows.length) })}</p>
      <ul className={s.list}>
        {rows.map((row, i) => (
          <li key={i}>
            <Icon name="page" size={18} />
            <div>
              <b title={row.file?.path}>{row.name}</b>
              <span>{t(`import.errors.${row.reason}`)}</span>
            </div>
          </li>
        ))}
      </ul>
    </Dialog>
  );
}
