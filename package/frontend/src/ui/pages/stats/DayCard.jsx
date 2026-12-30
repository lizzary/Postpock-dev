import { useRef } from 'react';
import { useSavedOn } from '../../../bridge/index.js';
import { Link, paths } from '../../../app/router.jsx';
import { useOverlays } from '../../../app/shell.jsx';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, IconButton } from '../../components/controls.jsx';
import { Popover } from '../../components/overlay.jsx';
import { DatabaseMark } from '../../components/database.jsx';
import { Picture } from '../../components/media.jsx';
import { useAmount } from './amounts.js';
import { METRICS } from './nightLayout.js';
import s from './DayCard.module.css';

const COVERS = 8;

/**
 * What happened on a day: how much of everything, the snapshots that were made and the posts that were saved.
 * facts: the day in api.stats.overview, or null before the first one there · onStep(-1 | 1): on a phone, to the day before or
 * after: next to each other the stars are too small for a finger; { before, after }: is there one?
 */
export function DayCard({ open, anchor, day, facts, snapshots, onClose, onStep, before, after }) {
  const { open: openOverlay } = useOverlays();
  const t = useT();
  const fmt = useFormat();
  const amount = useAmount();
  const kept = useRef({ day, facts });                 // the card still shows its day while it goes
  if (day) kept.current = { day, facts };
  const shown = kept.current, counted = METRICS.filter((m) => shown.facts?.[m] > 0);
  const saved = useSavedOn(shown.facts?.posts ? shown.day : null);
  const posts = saved.settled ? saved.data : null;
  const more = (shown.facts?.posts ?? 0) - COVERS, made = snapshots.filter((x) => x.createdAt.startsWith(shown.day));
  return (
    <Popover open={open} onClose={onClose} anchor={anchor} placement="bottom-center" offset={24} label={fmt.dayName(shown.day)} keepAnchorClicks={false} headed>
      <div className={s.card}>
        <div className={s.head}>
          <h2 className={s.day}>{fmt.dayName(shown.day)}</h2>
          {onStep && <span className={s.steps}><IconButton icon="chevron-left" label={t('stats.dayBefore')} disabled={!before} onClick={() => onStep(-1)} /><IconButton icon="chevron-right" label={t('stats.dayAfter')} disabled={!after} onClick={() => onStep(1)} /></span>}
        </div>
        {counted.length ? (
          <dl className={s.facts}>
            {counted.map((m) => <div key={m}><dt>{t(`stats.dayFacts.${m}`)}</dt><dd className="num">{amount(m, shown.facts[m])}</dd></div>)}
          </dl>
        ) : !made.length && <p className={s.nothing}>{t('stats.nothingThatDay')}</p>}
        {made.map((x) => <button key={x.id} type="button" className={s.snapshot} onClick={() => { onClose(); openOverlay('backup', { databaseId: x.databaseId }); }}><Icon name="snapshot" size={16} /><DatabaseMark id={x.databaseId} /><span>{x.name ? t('stats.madeNamed', { name: x.name }) : t('stats.made')}</span><Icon name="arrow-right" size={14} /></button>)}
        {shown.facts?.posts > 0 && (saved.error && !posts ? <Button size="sm" onClick={saved.refetch}>{t('common.retry')}</Button> : (
          <div className={s.covers} aria-busy={saved.loading}>
            {(posts ?? Array.from({ length: Math.min(COVERS, shown.facts.posts) }, (_, i) => ({ id: i }))).slice(0, more > 0 ? COVERS - 1 : COVERS).map((p) => (p.title == null
              ? <span key={p.id} className={s.cover} />
              : <Link key={p.id} to={paths.post(p.id)} className={s.cover} aria-label={`${p.title} · ${p.author.name}`} title={`${p.title}\n${p.author.name}`}><Picture src={p.cover} className={s.picture} /></Link>))}
            {more > 0 && <span className={`${s.more} num`}>{t('stats.morePosts', { n: fmt.number(more + 1) })}</span>}
          </div>
        ))}
      </div>
    </Popover>
  );
}
