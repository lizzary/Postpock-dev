import { useEffect, useMemo, useState } from 'react';
import { mediaActions, useIndexing, useMediaItems } from '../../../bridge/index.js';
import { useOverlays } from '../../../app/shell.jsx';
import { useT } from '../../../i18n/index.jsx';
import { download } from '../../lib/files.js';
import { useFormat } from '../../lib/format.js';
import { Button } from '../../components/controls.jsx';
import { toast } from '../../components/feedback.jsx';
import { SelectionBar } from '../../components/SelectionBar.jsx';
import { KeepButton } from '../../features/favorites/KeepButton.jsx';

const MANY = 500;                // files that are read to say how large they are together

/** What can be done with the files that are chosen. picked: a Set of ids · ids: everything that is found */
export function ChosenFiles({ picked, ids, onAll, onDone }) {
  const t = useT();
  const fmt = useFormat();
  const { open } = useOverlays();
  const { ready } = useIndexing();
  const [busy, setBusy] = useState(null);
  useEffect(() => { if (!picked.size) setBusy(null); }, [picked]);
  const get = useMediaItems(useMemo(() => [...picked].slice(0, MANY), [picked]));
  const known = [...picked].map(get), bytes = known.every(Boolean) ? known.reduce((sum, f) => sum + f.size, 0) : null;

  const index = async () => {
    setBusy('index');
    const result = await mediaActions.submitIndex([...picked]).catch(() => null);
    setBusy(null);
    if (!result) return;
    const { accepted, unavailable } = result;
    if (accepted) { toast(t('indexing.started', { n: fmt.number(accepted) }), { tone: 'ok', icon: 'index' }); onDone(); }
    // what could not be taken: files that would need a model, and those there is nothing to be indexed of
    const wanting = known.filter((f) => f && ['image', 'video'].includes(f.kind) && !ready.image && f.index?.image?.state !== 'indexed').length;
    if (unavailable && wanting) {
      toast(t('indexing.withoutModel', { n: fmt.number(wanting) }), { tone: 'warn', action: { label: t('indexing.chooseModel'), onClick: () => open('index', { part: 'models' }) }, duration: 6000 });
    } else if (!accepted) toast(t(known.every((f) => f && !f.index) ? 'multimedia.notIndexable' : 'indexing.nothingToDo'), { tone: 'warn' });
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
    <SelectionBar count={picked.size} says={(n) => t('multimedia.selected', { n: fmt.number(n) })} detail={bytes > 0 && fmt.bytes(bytes)} label={t('multimedia.select')} onDone={onDone}
      all={picked.size < ids.length && { label: t('multimedia.selectAll', { n: fmt.number(ids.length) }), onClick: onAll }}>
      <KeepButton ids={picked} onDone={onDone} />
      <Button variant="ghost" size="sm" icon="index" loading={busy === 'index'} disabled={!!busy} onClick={index}>{t('multimedia.indexFiles')}</Button>
      <Button variant="ghost" size="sm" icon="download" loading={busy === 'download'} disabled={!!busy} onClick={save}>{t('common.download')}</Button>
    </SelectionBar>
  );
}
