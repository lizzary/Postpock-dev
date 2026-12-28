import { useLayoutEffect, useMemo, useRef, useState } from 'react';
import { useStats } from '../../../bridge/index.js';
import { useOverlays, usePageMeta } from '../../../app/shell.jsx';
import { useT } from '../../../i18n/index.jsx';
import { Button } from '../../components/controls.jsx';
import { Empty } from '../../components/feedback.jsx';
import { Explorer } from './Explorer.jsx';
import { Panorama } from './Panorama.jsx';
import { chartDays } from './nightLayout.js';
import { Storage } from './Storage.jsx';
import s from './StatsPage.module.css';

/**
 * Statistics, as one landscape: above the horizon the days PostPock has been used, below it the land the library
 * covers, field by field. platformId, authorId: the part of the library the fields are about, if not all of it.
 */
export function StatsPage({ platformId, authorId }) {
  const t = useT();
  const overview = useStats();
  const stats = useMemo(() => ({ ...overview, days: chartDays(overview.days) }), [overview]);
  const { open } = useOverlays();
  const art = useRef(null);
  const [artHeight, setArtHeight] = useState(700);
  useLayoutEffect(() => {
    const ro = new ResizeObserver(([e]) => setArtHeight(e.contentRect.height));
    ro.observe(art.current);
    return () => ro.disconnect();
  }, []);
  usePageMeta({ page: 'stats', scope: 'home', overArt: true, artHeight });
  return (
    <div className={s.page}>
      <Panorama ref={art} stats={stats} />
      <div className={s.land}>
        <Storage stats={stats} />
        {stats.storage.files > 0 || stats.days.at(-1)?.total.posts > 0 || authorId || platformId ? <div className={s.explorer} data-explorer=""><Explorer platformId={platformId} authorId={authorId} /></div>
          : <Empty title={t('stats.emptyTitle')} action={<Button variant="primary" icon="sync" onClick={() => open('sync', { scope: 'home' })}>{t('bar.sync')}</Button>}>{t('stats.emptyBody')}</Empty>}
      </div>
    </div>
  );
}
