import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { curveFn } from '../../art/starry/engine.js';
import { useOverlays } from '../../../app/shell.jsx';
import { useLang, useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { useNarrow } from '../../lib/useNarrow.js';
import { useFontReady } from '../home/HomeHero.jsx';
import { Icon } from '../../icons/Icon.jsx';
import { DatabaseMark } from '../../components/database.jsx';
import { IconButton, Segmented } from '../../components/controls.jsx';
import { DayCard } from './DayCard.jsx';
import { DaysDialog } from './DaysDialog.jsx';
import { METRICS, RANGES, layNight } from './nightLayout.js';
import { createNightStage } from './nightStage.js';
import { useAmount } from './amounts.js';
import s from './Panorama.module.css';

/** What was looked at last; coming back from a post finds it again. */
const kept = { metric: 'posts', range: null };

/**
 * Every day PostPock has been used, as a night: a star for each day, the wind for the last seven days, the land for
 * everything so far. Pointing at any of the three tells about that day, a click opens it. The houses on the land are
 * the snapshots, and lead to them.
 */
export function Panorama({ stats, ref }) {
  const { days } = stats;
  const t = useT();
  const fmt = useFormat();
  const amount = useAmount();
  const [metric, setMetric] = useState(kept.metric);
  const narrow = useNarrow();
  const [chosen, setChosen] = useState(kept.range), range = chosen ?? (narrow ? 'half' : 'year');
  useEffect(() => { kept.metric = metric; kept.range = chosen; }, [metric, chosen]);
  const [table, setTable] = useState(false);
  const head = useRef(null);
  const box = useRoom(ref, head, narrow);
  const night = useMemo(() => box && layNight(stats, metric, range, box), [stats, metric, range, box]);

  const last = days.at(-1), first = days[0], active = days.reduce((n, d) => n + (d[metric] > 0), 0);
  const lead = last?.total[metric] ? t(`stats.lead.${metric}`, { date: fmt.date(first.day), days: t('stats.nDays', { n: fmt.number(active) }), amount: amount(metric, last.total[metric]) }) : t('stats.lead.none');
  const ranges = Object.keys(RANGES).filter((r) => r === 'half' || days.length > RANGES[r === 'year' ? 'half' : 'year'] * 7);
  const title = t('stats.title'), titleReady = useFontReady('PP WenKai', title);
  return (
    <section ref={ref} className={s.night} aria-label={t('stats.activity')}>
      <div ref={head} className={s.head}>
        <div className={s.words}>
          <h1 className={`${s.title} kai`} data-ready={titleReady}>{title}</h1>
          <p className={`${s.lead} num`}>{lead}</p>
        </div>
        {days.length > 0 && (
          <div className={s.controls}>
            <Segmented tone="art" size="sm" value={metric} onChange={setMetric} label={t('stats.metric')} options={METRICS.map((value) => ({ value, label: t(`stats.metrics.${value}`) }))} />
            {ranges.length > 1 && <Segmented tone="art" size="sm" value={ranges.includes(range) ? range : ranges.at(-1)} onChange={setChosen} label={t('stats.range')} options={ranges.map((value) => ({ value, label: t(`stats.ranges.${value}`) }))} />}
            <IconButton icon="table" tone="art" label={t('stats.table')} onClick={() => setTable(true)} />
          </div>
        )}
      </div>
      {night && <Scene night={night} stats={stats} />}
      <DaysDialog open={table} onClose={() => setTable(false)} days={days} />
    </section>
  );
}

/** Where the days go: between the margins of the page, under the title. */
function useRoom(scene, head, narrow) {
  const [box, setBox] = useState(null);
  useLayoutEffect(() => {
    let timer = 0;
    const measure = () => {
      const w = scene.current.clientWidth, r = head.current.getBoundingClientRect(), pad = parseFloat(getComputedStyle(head.current).paddingLeft);
      const next = { w, left: Math.round(r.left + pad + (narrow ? 18 : 32)), right: Math.round(r.right - pad - (narrow ? 2 : 112)), top: Math.round(head.current.offsetTop + head.current.offsetHeight + 22), narrow };
      setBox((cur) => (cur && Object.keys(next).every((k) => cur[k] === next[k]) ? cur : next));
    };
    measure();
    // while the window is being resized the picture waits: it has to be painted anew for every size
    const ro = new ResizeObserver(() => { clearTimeout(timer); timer = setTimeout(measure, 160); });
    ro.observe(scene.current); ro.observe(head.current);
    return () => { ro.disconnect(); clearTimeout(timer); };
  }, [scene, head, narrow]);
  return box;
}

const ZONES = ['day', 'week', 'total'];
function Scene({ night, stats: { days, snapshots } }) {
  const t = useT();
  const { open } = useOverlays();
  const amount = useAmount();
  const fmt = useFormat();
  const lang = useLang();
  const scenic = useRef(null), live = useRef(null), stage = useRef(null), anchor = useRef(null);
  const [painted, setPainted] = useState(false);
  const [aim, setAim] = useState(null);               // { i, zone }: the day pointed at, and by what; or { house }
  const [picked, setPicked] = useState(null);         // the day whose card is open

  useEffect(() => {
    const own = createNightStage(scenic.current, live.current, setPainted);
    stage.current = own;
    return () => own.end();
  }, []);
  useEffect(() => { stage.current.show(night); }, [night]);
  useEffect(() => { stage.current.pick(picked == null ? null : { i: picked }); }, [picked]);
  // another range counts its days anew
  useEffect(() => { setAim(null); setPicked(null); stage.current.aim(null); }, [night.count, night.w, night.houses.length]);

  const lines = useMemo(() => ({ week: curveFn(night.wind), total: curveFn(night.land) }), [night]);
  const placeOf = (i, zone) => (zone === 'day' ? { x: night.stars[i].x, y: night.stars[i].y - night.stars[i].d / 2 - 8 } : { x: night.xOf(i), y: lines[zone](night.xOf(i)) - 12 });
  const zoneAt = (x, y) => (y < night.bottom + 26 ? 'day' : y < (lines.week(x) + lines.total(x)) / 2 ? 'week' : 'total');
  const houseAt = (x, y) => night.houses.findIndex((h) => { const up = lines.total(h.x) - y; return Math.abs(x - h.x) < (night.narrow ? 13 : 17) && up > -4 && up < (night.narrow ? 24 : 32); });
  /** → what is there: { i, zone }, { house } or null */
  const pointAt = (e) => {
    const r = live.current.getBoundingClientRect(), x = e.clientX - r.left, y = e.clientY - r.top, house = houseAt(x, y);
    const i = house < 0 && y > night.top - night.row && y < night.base + 40 ? night.at(x, y) : null;
    const next = house >= 0 ? { house } : i == null ? null : { i, zone: zoneAt(x, y) };
    stage.current.aim(next && { ...next, x, y, inRows: next.zone === 'day' });
    if (aim?.i !== next?.i || aim?.zone !== next?.zone || aim?.house !== next?.house) setAim(next);
    return next;
  };
  const off = () => { setAim(null); stage.current.aim(null); };
  const enter = (what) => { if (what) { if (what.house != null) open('backup', { databaseId: night.houses[what.house].snapshots.at(-1).databaseId }); else setPicked(what.i); } };
  const onClick = (e) => {
    const there = pointAt(e);
    if (e.nativeEvent.pointerType === 'touch') off();         // a finger does not go on pointing at it
    enter(there);
  };
  const go = (i) => { setAim({ i, zone: 'day' }); stage.current.aim({ i, x: night.stars[i].x, y: night.stars[i].y, inRows: true }); };
  const keys = { ArrowLeft: -7, ArrowRight: 7, ArrowUp: -1, ArrowDown: 1 };
  const onKey = (e) => {
    const from = aim?.i ?? night.count - 1;
    if (e.key in keys) { e.preventDefault(); go(aim ? Math.min(night.count - 1, Math.max(0, from + keys[e.key])) : from); } else if ((e.key === 'Enter' || e.key === ' ') && aim) { e.preventDefault(); enter(aim); }
  };

  const card = night.stars[picked] ?? null;           // a window that has just become narrow has fewer days
  const today = days.at(-1), shown = card ? null : aim, star = night.stars[shown?.i] ?? null, day = star && night.day(shown.i);
  const house = night.houses[shown?.house] ?? null, tip = star ? placeOf(shown.i, shown.zone) : house && { x: house.x, y: lines.total(house.x) - 42 };
  const says = star && ZONES.map((zone) => ({ zone, value: amount(night.metric, zone === 'day' ? star.value : day?.[zone][night.metric] ?? 0), name: t(`stats.zones.${zone}`) }));
  const { narrow } = night, end = night.count - 1, right = night.right + 18;
  const names = useMemo(() => { const f = new Intl.DateTimeFormat(lang === 'zh-CN' ? 'zh-CN' : 'en', { weekday: 'narrow' }); return Array.from({ length: 7 }, (_, k) => f.format(new Date(2024, 0, 1 + k))); }, [lang]);
  return (
    <>
      <div className={s.scenery} style={{ height: night.h }} aria-hidden="true">
        <svg className={s.plain} width={night.w} height={night.h}>
          <path d={through(night.wind)} className={s.plainWind} />
          <path d={`${through(night.land)}V${night.h}H-40Z`} className={s.plainLand} />
        </svg>
        <canvas ref={scenic} className={s.painted} data-on={painted} />
      </div>
      <canvas ref={live} className={s.live} data-aim={!!aim} tabIndex={0} role="application" aria-label={t('stats.nightLabel')} aria-describedby="stats-day"
        onPointerMove={pointAt} onPointerLeave={off} onClick={onClick} onKeyDown={onKey} onBlur={off} />
      <div className={s.labels} aria-hidden="true">
        {night.rows.map((y, k) => k % 2 === 0 && <span key={k} className={s.weekday} style={{ left: night.left - (narrow ? 10 : 14), top: y }}>{names[k]}</span>)}
        {night.names.map((m) => <span key={+m.date} className={`${s.month} num`} style={{ left: m.x, top: m.y }}>{{ month: fmt.monthShort, monthYear: fmt.month, year: fmt.year }[m.as](m.date)}</span>)}
        {today && !narrow && [
          ['day', night.stars[end].y], ['week', lines.week(night.xOf(end)) - 36], ['total', lines.total(night.xOf(end)) + 34],
        ].map(([zone, y]) => <span key={zone} className={`${s.now} num`} style={{ left: right, top: y }}><b>{amount(night.metric, zone === 'day' ? today[night.metric] : today[zone][night.metric])}</b>{t(`stats.now.${zone}`)}</span>)}
      </div>
      {today && narrow && (
        <p className={`${s.nowRow} num`} style={{ top: night.base + 14 }}>
          {ZONES.map((zone) => <span key={zone}><b>{amount(night.metric, zone === 'day' ? today[night.metric] : today[zone][night.metric])}</b>{t(`stats.now.${zone}`)}</span>)}
        </p>
      )}
      <div id="stats-day" role="status" className={s.tip} data-on={!!tip} style={tip ? { '--x': `${tip.x}px`, top: tip.y } : undefined}>
        {star && (
          <>
            <span className={s.tipDay}>{fmt.dayName(star.day)}</span>
            {says.map((x) => <span key={x.zone} className={`${s.tipRow} num`} data-on={x.zone === shown.zone}><b>{x.value}</b>{x.name}</span>)}
          </>
        )}
        {house && (
          <>
            <span className={s.tipDay}><Icon name="snapshot" size={14} />{t('stats.snapshots', { n: house.snapshots.length })}</span>
            {house.snapshots.slice(-3).map((x) => <span key={x.id} className={`${s.tipRow} num`} data-on="true"><DatabaseMark id={x.databaseId} size={12} />{x.name && <b>{x.name}</b>}{fmt.date(x.createdAt)}</span>)}
          </>
        )}
      </div>
      {card && <span ref={anchor} className={s.anchor} style={{ left: card.x, top: card.y }} />}
      <DayCard open={!!card} anchor={anchor} day={card?.day} facts={card && night.day(picked)} snapshots={snapshots} onClose={() => setPicked(null)}
        onStep={narrow ? (d) => setPicked(picked + d) : undefined} before={picked > 0} after={picked < end} />
    </>
  );
}

/** A smooth line through points, for the plain drawing: the same one the painter follows. */
function through(points) {
  const at = curveFn(points), from = Math.ceil(points[0][0]), to = Math.floor(points.at(-1)[0]);
  let d = `M${from} ${at(from).toFixed(1)}`;
  for (let x = from + 8; x <= to; x += 8) d += `L${x} ${at(x).toFixed(1)}`;
  return d;
}
