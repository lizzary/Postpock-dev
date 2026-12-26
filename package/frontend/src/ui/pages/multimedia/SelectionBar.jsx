import { useEffect, useRef, useState } from 'react';
import { indexActions } from '../../../bridge/index.js';
import { useOverlays } from '../../../app/shell.jsx';
import { useT } from '../../../i18n/index.jsx';
import { download } from '../../lib/files.js';
import { useFormat } from '../../lib/format.js';
import { Button, IconButton } from '../../components/controls.jsx';
import { toast } from '../../components/feedback.jsx';
import { Portal, usePresence } from '../../components/overlay.jsx';
import s from './SelectionBar.module.css';

/** What can be done with the files that are chosen. picked: a Set of ids · ids: everything that is found */
export function SelectionBar({ picked, ids, get, onAll, onDone }) {
  const t = useT();
  const fmt = useFormat();
  const { open } = useOverlays();
  const { mounted, state } = usePresence(picked.size > 0, 260);
  const [busy, setBusy] = useState(null);
  const count = useRef(0);                         // still said while the bar goes
  if (picked.size) count.current = picked.size;
  useEffect(() => { if (!picked.size) setBusy(null); }, [picked]);
  if (!mounted) return null;
  const known = [...picked].map(get), bytes = known.every(Boolean) ? known.reduce((sum, f) => sum + f.size, 0) : null;

  const index = async () => {
    setBusy('index');
    const { accepted, blocked } = await indexActions.submit([...picked]);
    setBusy(null);
    const toModels = { label: t('indexing.chooseModel'), onClick: () => open('index', { part: 'models' }) };
    if (accepted) { toast(t('indexing.started', { n: fmt.number(accepted) }), { tone: 'ok', icon: 'index' }); onDone(); }
    if (blocked) toast(t('indexing.withoutModel', { n: fmt.number(blocked) }), { tone: 'warn', action: toModels, duration: 6000 });
    else if (!accepted) toast(t(known.length && known.every((f) => f && f.index == null && f.notesIndex == null) ? 'multimedia.notIndexable' : 'indexing.nothingToDo'), { tone: 'warn' });
  };
  const save = async () => {
    const n = picked.size;
    setBusy('download');
    const ok = await download([...picked]);
    setBusy(null);
    toast(t(ok ? 'multimedia.downloaded' : 'common.downloadFailed', { n: fmt.number(n) }), { tone: ok ? 'ok' : 'warn', icon: ok ? 'download' : undefined });
    if (ok) onDone();
  };
  return (
    <Portal>
      <div className={s.bar} data-state={state} role="region" aria-label={t('multimedia.select')}>
        <span className={`${s.count} num`} role="status">{t('multimedia.selected', { n: fmt.number(count.current) })}{bytes > 0 && <span>{fmt.bytes(bytes)}</span>}</span>
        {picked.size < ids.length && <Button variant="quiet" size="sm" onClick={onAll}>{t('multimedia.selectAll', { n: fmt.number(ids.length) })}</Button>}
        <span className={s.sep} />
        <Button variant="ghost" size="sm" icon="index" className={s.act} loading={busy === 'index'} disabled={!!busy} onClick={index}>{t('multimedia.indexFiles')}</Button>
        <Button variant="ghost" size="sm" icon="download" className={s.act} loading={busy === 'download'} disabled={!!busy} onClick={save}>{t('common.download')}</Button>
        <IconButton icon="close" size="sm" label={t('common.selectNone')} placement="top" onClick={onDone} />
      </div>
    </Portal>
  );
}
