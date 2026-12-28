import { useState } from 'react';
import { useT } from '../../../i18n/index.jsx';
import { download } from '../../lib/files.js';
import { useFormat } from '../../lib/format.js';
import { Button } from '../../components/controls.jsx';
import { toast } from '../../components/feedback.jsx';
import { SelectionBar } from '../../components/SelectionBar.jsx';

/** What can be done with the favorites that are chosen. picked: a Set of ids · items: all favorites, shown: those that can be seen · onTake(ids): take them out */
export function ChosenFavorites({ picked, items, shown, onAll, onTake, onDone }) {
  const t = useT();
  const fmt = useFormat();
  const [busy, setBusy] = useState(false);
  const chosen = items.filter((x) => picked.has(x.id));
  const save = async () => {
    setBusy(true);
    const ok = await download(chosen.map((x) => x.id));
    setBusy(false);
    toast(t(ok ? 'favorites.downloading' : 'common.downloadFailed'), { tone: ok ? 'ok' : 'warn', icon: ok ? 'download' : undefined });
    if (ok) onDone();
  };
  return (
    <SelectionBar count={picked.size} says={(n) => t('multimedia.selected', { n: fmt.number(n) })} detail={chosen.length > 0 && fmt.bytes(chosen.reduce((sum, x) => sum + x.size, 0))} label={t('multimedia.select')} onDone={onDone}
      all={picked.size < shown.length && { label: t('multimedia.selectAll', { n: fmt.number(shown.length) }), onClick: onAll }}>
      <Button variant="ghost" size="sm" icon="download" loading={busy} disabled={busy} onClick={save}>{t('common.download')}</Button>
      <Button variant="ghost" size="sm" icon="star" disabled={busy} onClick={() => onTake(chosen.map((x) => x.id))}>{t('favorites.remove')}</Button>
    </SelectionBar>
  );
}
