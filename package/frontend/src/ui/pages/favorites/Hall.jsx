import { useImperativeHandle, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { nameOf } from '../../../bridge/index.js';
import { Link, paths } from '../../../app/router.jsx';
import { useT } from '../../../i18n/index.jsx';
import { about } from '../../lib/about.js';
import { useFormat } from '../../lib/format.js';
import { calm } from '../../lib/motion.js';
import { Painted } from '../../art/land/Painted.jsx';
import { COVERS, cornerOf } from '../../art/land/hall.js';
import { hash } from '../../art/starry/engine.js';
import { Button } from '../../components/controls.jsx';
import { useFontReady } from '../home/HomeHero.jsx';
import { hidden, layHall, lookOut } from './hallLayout.js';
import { Look } from './Look.jsx';
import { shapeOf } from './plan.js';
import r from '../multimedia/Room.module.css';
import s from './Hall.module.css';

const STEP = 24, SINK = 300;     // px: the hall is painted anew for every width, so a little more or less makes no difference · ms
/** Asked for others, they stay for as long as the app is open. */
let round = 0;

/**
 * The library at the top of the page, and the favorites that look out from behind the books on its desk: the first ones as they are arranged, or
 * others when they are asked for. While there are none it is a library with nobody in it. items: all favorites, in their order · on: see Wall
 */
export function Hall({ ref, items, on }) {
  const t = useT();
  const fmt = useFormat();
  const [size, setSize] = useState(null), [turn, setTurn] = useState(round), [sunk, setSunk] = useState(false);
  const hall = useRef(null), words = useRef(null);
  useImperativeHandle(ref, () => hall.current, []);
  useLayoutEffect(() => {
    let timer = 0;
    const measure = () => {
      const el = hall.current;
      if (!el.clientWidth) return;                         // it is not on show
      const box = words.current.getBoundingClientRect(), at = el.getBoundingClientRect(), pad = parseFloat(getComputedStyle(words.current).paddingLeft);
      const next = { w: Math.ceil(el.clientWidth / STEP) * STEP, h: el.clientHeight, shown: el.clientWidth, x0: Math.round(box.left - at.left + pad), x1: Math.round(box.right - at.left - pad), under: Math.round(words.current.firstChild.getBoundingClientRect().bottom - at.top) };
      setSize((cur) => (cur && Object.keys(next).every((k) => cur[k] === next[k]) ? cur : next));
    };
    measure();
    const ro = new ResizeObserver(() => { clearTimeout(timer); timer = setTimeout(measure, 160); });
    ro.observe(hall.current);
    ro.observe(words.current.firstChild);
    return () => { ro.disconnect(); clearTimeout(timer); };
  }, []);

  const plan = useMemo(() => size && layHall(size), [size]);
  const some = useMemo(() => (turn ? items.map((x) => [x, hash(turn, x.id)]).sort((a, b) => a[1] - b[1]).map(([x]) => x) : items), [items, turn]);
  const cards = useMemo(() => (plan ? lookOut(some.map((item) => ({ item, shape: shapeOf(item) })), plan) : []), [some, plan]);
  const others = () => {
    if (sunk) return;
    setSunk(true);
    setTimeout(() => { round++; setTurn(round); setSunk(false); }, calm() ? 0 : SINK);
  };

  const title = t('favorites.title'), titleReady = useFontReady('PP WenKai', title);
  const posts = items.filter((x) => x.type === 'post').length, files = items.length - posts, authors = new Set(items.map((x) => x.author.id)).size;
  const what = [posts && t('stats.count.posts', { n: fmt.number(posts) }), files && t('stats.count.files', { n: fmt.number(files) })].filter(Boolean).join(t('multimedia.and.last'));
  const says = !items.length ? t('favorites.none') : t(authors > 1 ? 'multimedia.has' : 'multimedia.hasOnly', { what, authors: t('multimedia.authors', { n: fmt.number(authors) }) });
  return (
    <section ref={hall} className={`${r.room} ${s.hall}`} aria-label={title}>
      <div className={r.scene} aria-hidden="true">
        <span className={s.walls} style={plan && { '--moon': `${plan.hall.moon.x}px`, '--desk': `${size.h - plan.hall.edge}px` }} />
        {plan && <Painted key={JSON.stringify(plan.hall)} w={size.w} h={size.h} rank={1} job={{ type: 'hall', w: size.w, h: size.h, ...plan.hall }} className={r.painted} />}
      </div>
      <span className={s.veil} aria-hidden="true" />
      <div ref={words} className={r.words}>
        <div className={r.text}>
          <h1 className={`${r.title} kai`} data-ready={titleReady}>{title}</h1>
          <p className={`${r.says} num`}>{says}</p>
          {plan && items.length > cards.length && !plan.narrow && <Button tone="art" size="sm" icon="shuffle" className={r.others} onClick={others}>{t('multimedia.others')}</Button>}
        </div>
      </div>
      {plan && (
        <>
          <div className={s.cards} data-sunk={sunk} style={{ '--up': `${plan.up}px`, '--desk': `${size.h - plan.foot}px` }}>
            {cards.map((c, i) => <Card key={`${turn}:${c.item.id}`} card={c} order={i} on={on} />)}
          </div>
          <Row plan={plan} />
        </>
      )}
    </section>
  );
}

/** Something that looks out from behind the books: pointed at it comes up a little, and pressed it is opened. */
function Card({ card: { item, x, y, w, h, tilt, peek, clear }, order, on }) {
  const { id, type, kind, post } = item, name = nameOf(item), media = type === 'file' && !!kind;
  const props = {
    className: s.card, style: { left: x, top: y, width: w, height: h, rotate: `${tilt}deg`, '--sink': `${hidden(peek)}px`, '--clear': `${clear}px`, '--i': order }, title: `${name}\n${item.author.name}`, 'aria-label': `${name} · ${item.author.name}`,
    'data-type': type, ...about(() => on.subject(item)),
  };
  const look = <Look item={item} />;
  return media ? <button type="button" {...props} data-media={id} onClick={() => on.view(id)}>{look}</button> : <Link to={paths.post(post.id)} draggable={false} {...props}>{look}</Link>;
}

/** The books on the desk, before what looks out from behind them. Under the painting they stand there in plain colours, so that nothing is seen through them until it is there. */
function Row({ plan: { row, front: { x, y, w, h }, desk: { books, pile }, foot } }) {
  return (
    <div className={s.row} style={{ left: x, top: y, width: w, height: h }} aria-hidden="true">
      <svg width={w} height={h} viewBox={`${x} ${y} ${w} ${h}`}>
        {books.map((v) => { const [cx, cy] = cornerOf(v, foot); return <rect key={v.nr} x={cx + 0.5} y={cy - v.long} width={v.thick - 1} height={v.long} fill={COVERS[v.bound]} transform={`rotate(${(-v.lean * 180) / Math.PI} ${cx} ${cy})`} />; })}
        {pile.map((v) => <rect key={`pile${v.nr}`} x={v.x + 1} y={v.y - v.thick} width={v.long - 2} height={v.thick - 1} fill={COVERS[v.bound]} />)}
      </svg>
      <Painted w={w} h={h} rank={1} job={{ type: 'row', x, y, w, h, ...row }} />
    </div>
  );
}
