// How far back posts are read when their status is checked.
import { useLayoutEffect, useMemo, useRef, useState } from 'react';
import { CHECK_RANGES, daysOf } from '../../../bridge/index.js';
import { useLang, useT } from '../../../i18n/index.jsx';
import { dayKey, useFormat } from '../../lib/format.js';
import { useNarrow } from '../../lib/useNarrow.js';
import { Icon } from '../../icons/Icon.jsx';
import { Moon } from '../../icons/Moon.jsx';
import { Calendar } from '../../components/calendar.jsx';
import { Button } from '../../components/controls.jsx';
import { Popover, Tooltip } from '../../components/overlay.jsx';
import s from './RangePicker.module.css';

const DAY = 86_400_000;
const NAMES = { last: 'sync.range.last', d7: 'export.presets.d7', d30: 'export.presets.d30', all: 'export.presets.all' };
/** How far the moon has waxed after so many days: half of it for a week, most of it for a month, and all of it for everything. */
const waxed = (days) => (days === Infinity ? 1 : days / (days + 7));
const sinceCheck = ({ checkedAt }) => (checkedAt ? Math.max(0, Date.now() - Date.parse(checkedAt)) / DAY : Infinity);

/** → (range) => what it is called: "Last 7 days", "Since Mar 3", "Mar 3 – 12, 2025" */
export function useRangeName() {
  const t = useT();
  const fmt = useFormat();
  return (range) => {
    if (typeof range === 'string') return t(NAMES[range]);
    return range.to ? fmt.range(range.from, range.to) : t('sync.range.since', { date: fmt.range(range.from, range.from) });
  };
}

/**
 * The ranges to choose from, and a calendar for any other. Each has a moon that waxes with how much there is to read. For
 * "since last sync" that depends on the authors who are chosen.
 * value: see data/domain/checkRange.js · authors: whose posts are going to be read · lists: their checklists, for the days
 * with posts in the calendar · reading: that is what is happening now
 */
export function RangePicker({ value, onChange, authors, lists, disabled, reading }) {
  const t = useT();
  const fmt = useFormat();
  const lang = useLang();
  const narrow = useNarrow();
  const nameOf = useRangeName();
  const [picking, setPicking] = useState(false);
  const tray = useRef(null), dates = useRef(null);
  const own = typeof value === 'object', today = dayKey(new Date());

  // what is chosen lies on a slip that glides from one to the next, across the rows as well
  const [slip, setSlip] = useState(null);
  useLayoutEffect(() => {
    const place = () => {
      const { offsetLeft, offsetTop, offsetWidth, offsetHeight } = tray.current.querySelector('[data-on="true"]');
      setSlip({ transform: `translate(${offsetLeft}px, ${offsetTop}px)`, width: offsetWidth, height: offsetHeight });
    };
    place();
    const ro = new ResizeObserver(place);
    ro.observe(tray.current);
    return () => ro.disconnect();
  }, [value, lang]);

  const unread = authors.filter((a) => !a.checkedAt).length;
  const due = authors.reduce((sum, a) => sum + waxed(sinceCheck(a)), 0) / (authors.length || 1);
  const lit = { last: Math.max(0.1, due), d7: waxed(7), d30: waxed(30), all: 1 };
  const means = (range) => {
    const days = daysOf(range, today);
    if (days) return fmt.range(days.from, today);
    if (range === 'all') return t('sync.range.means.all');
    return <>{t('sync.range.means.last')}{unread > 0 && <><br />{t('sync.range.means.unread', { n: unread })}</>}</>;
  };
  return (
    <div className={s.frame}>
      <div ref={tray} className={s.tray}>
        {slip && <span className={s.slip} style={slip} />}
        <div className={s.presets} role="radiogroup" aria-label={t('export.dates')}>
          {CHECK_RANGES.map((range) => (
            <Tooltip key={range} label={means(range)} placement="top">
              <button type="button" role="radio" aria-checked={value === range} data-on={value === range} disabled={disabled} className={s.range} onClick={() => onChange(range)}>
                <Moon lit={lit[range]} turning={reading && value === range} className={s.moon} /><span>{nameOf(range)}</span>
              </button>
            </Tooltip>
          ))}
        </div>
        <button ref={dates} type="button" aria-haspopup="dialog" aria-expanded={picking} data-on={own} disabled={disabled} className={`${s.range} ${s.own}`} onClick={() => setPicking((v) => !v)}>
          <Icon name="calendar" size={15} className={s.moon} /><span>{own ? nameOf(value) : t('sync.range.choose')}</span><Icon name="chevron-down" size={13} className={s.more} />
        </button>
      </div>
      <Popover open={picking} onClose={() => setPicking(false)} anchor={dates} placement="top-start" label={t('sync.range.choose')}>
        <Dates value={daysOf(value, today)} today={today} lists={lists} onChange={onChange} />
        {/* the drawer lies over what says which days they are */}
        {narrow && <div className={s.done}><Button variant={own ? 'primary' : 'secondary'} icon={own ? 'check' : undefined} onClick={() => setPicking(false)}>{own ? nameOf(value) : t('common.close')}</Button></div>}
      </Popover>
    </div>
  );
}

function Dates({ value, today, lists, onChange }) {
  const marks = useMemo(() => {
    const posts = {};
    for (const { items } of lists ?? []) for (const { publishedAt } of items) if (publishedAt) posts[publishedAt.slice(0, 10)] = (posts[publishedAt.slice(0, 10)] ?? 0) + 1;
    return posts;
  }, [lists]);
  return (
    <div className={s.dates} tabIndex={-1} data-autofocus="">
      <Calendar mode="range" openEnd value={value} marks={marks} maxDay={today} onChange={({ from, to }) => onChange({ from, to: to === today ? undefined : to })} />
    </div>
  );
}
