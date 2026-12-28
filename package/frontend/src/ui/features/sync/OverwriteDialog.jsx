import { useEffect, useState } from 'react';
import { useT } from '../../../i18n/index.jsx';
import { useKept } from '../../lib/useKept.js';
import { Button, Tick } from '../../components/controls.jsx';
import { Dialog } from '../../components/overlay.jsx';
import { Avatar, Picture } from '../../components/media.jsx';
import { useChanged } from './syncHooks.js';
import s from './OverwriteDialog.module.css';

/**
 * Asked before posts are synced that somebody has modified here: their changes would be lost. Each of them can be left out.
 * items: those posts · rest: how many others are synced along with them · authorOf(item)
 * onConfirm(keys): overwrite these, leave the other modified ones as they are, and sync the rest
 */
export function OverwriteDialog({ open, items, rest, authorOf, onClose, onConfirm }) {
  const t = useT();
  const changed = useChanged();
  const shown = useKept(items.map((item) => ({ ...item, author: authorOf(item) })), !open), more = useKept(rest, !open);
  const [chosen, setChosen] = useState(() => new Set());
  const [busy, setBusy] = useState(false);
  useEffect(() => { if (open) { setChosen(new Set(items.map((i) => i.key))); setBusy(false); } }, [open]); // eslint-disable-line react-hooks/exhaustive-deps
  const n = shown.filter((i) => chosen.has(i.key)).length, several = shown.length > 1;
  const choosable = several || more > 0;               // with a single post, not to overwrite it is to cancel
  const toggle = (key) => setChosen((cur) => { const next = new Set(cur); if (!next.delete(key)) next.add(key); return next; });
  const run = async () => {
    if (busy) return;
    setBusy(true);
    try { await onConfirm(chosen); } finally { setBusy(false); }
  };
  return (
    <Dialog open={open} onClose={onClose} dismissible={!busy} title={t('sync.overwrite.title')}
      footer={<>
        <Button variant="ghost" disabled={busy} onClick={onClose} data-autofocus>{t('common.cancel')}</Button>
        <Button variant={n ? 'danger' : 'primary'} icon="sync" loading={busy} disabled={busy || (!n && !more)} onClick={run}>
          {!n && more ? t('sync.syncN', { n: more }) : t(more ? 'sync.overwrite.runMore' : 'sync.overwrite.run', { n })}
        </Button>
      </>}>
      <p className={s.says}>{t('sync.overwrite.body', { n: shown.length })}</p>
      <div className={s.list}>
        {several && (
          <button type="button" role="checkbox" aria-checked={n === shown.length ? true : n ? 'mixed' : false} className={s.all} onClick={() => setChosen(new Set(n === shown.length ? [] : shown.map((i) => i.key)))}>
            <Tick state={!n ? 'off' : n === shown.length ? 'on' : 'mixed'} size={16} />{t('common.selectAll')}<span className="num">{n} / {shown.length}</span>
          </button>
        )}
        <ul>
          {shown.map((i) => {
            const on = chosen.has(i.key), { author } = i;
            return (
              <li key={i.key}>
                <button type="button" role="checkbox" aria-checked={on} disabled={!choosable} className={s.row} onClick={() => toggle(i.key)}>
                  {choosable && <Tick state={on ? 'on' : 'off'} size={16} />}
                  <Picture src={i.modified.cover} className={s.cover} />
                  <span className={s.text}>
                    <b>{i.modified.title}</b>
                    <span className={s.meta}><Avatar src={author.avatar} name={author.name} size={16} /><span>{author.name}</span></span>
                    <span className={s.meta}>{changed(i.modified)}</span>
                  </span>
                  <span className={s.fate}>
                    <b data-on={on}>{t(on ? 'sync.overwrite.yes' : 'sync.overwrite.no')}</b>
                    <span className={s.status} data-status={i.status}><i />{t(`sync.statuses.${i.status}`)}</span>
                  </span>
                </button>
              </li>
            );
          })}
        </ul>
      </div>
    </Dialog>
  );
}
