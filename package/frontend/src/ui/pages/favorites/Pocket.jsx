import { useImperativeHandle, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { nameOf } from '../../../bridge/index.js';
import { Link, paths } from '../../../app/router.jsx';
import { useT } from '../../../i18n/index.jsx';
import { about } from '../../lib/about.js';
import { useFormat } from '../../lib/format.js';
import { calm } from '../../lib/motion.js';
import { Painted } from '../../art/land/Painted.jsx';
import { pocketShape } from '../../art/land/coat.js';
import { hash } from '../../art/starry/engine.js';
import { Button } from '../../components/controls.jsx';
import { useFontReady } from '../home/HomeHero.jsx';
import { Look } from './Look.jsx';
import { hidden, layPocket, tuck } from './pocketLayout.js';
import r from '../multimedia/Room.module.css';
import s from './Pocket.module.css';

const STEP = 24, SINK = 300;     // px: the coat is painted anew for every width, so a little more or less makes no difference · ms
const RIM = 6;                   // units around the front of the pocket, for the ends of the strokes
/** Asked for others, they stay for as long as the app is open. */
let round = 0;

/**
 * The coat at the top of the page, and in its pocket the favorites: the first ones as they are arranged, or others when they are asked
 * for. While there are none only the moon looks out. items: all favorites, in their order · on: see Wall
 */
export function Pocket({ ref, items, on }) {
  const t = useT();
  const fmt = useFormat();
  const [size, setSize] = useState(null), [turn, setTurn] = useState(round), [sunk, setSunk] = useState(false);
  const coat = useRef(null), words = useRef(null);
  useImperativeHandle(ref, () => coat.current, []);
  useLayoutEffect(() => {
    let timer = 0;
    const measure = () => {
      const el = coat.current, box = words.current.getBoundingClientRect(), at = el.getBoundingClientRect(), pad = parseFloat(getComputedStyle(words.current).paddingLeft);
      const next = { w: Math.ceil(el.clientWidth / STEP) * STEP, h: el.clientHeight, shown: el.clientWidth, x0: Math.round(box.left - at.left + pad), x1: Math.round(box.right - at.left - pad), under: Math.round(words.current.firstChild.getBoundingClientRect().bottom - at.top) };
      setSize((cur) => (cur && Object.keys(next).every((k) => cur[k] === next[k]) ? cur : next));
    };
    measure();
    const ro = new ResizeObserver(() => { clearTimeout(timer); timer = setTimeout(measure, 160); });
    ro.observe(coat.current);
    ro.observe(words.current.firstChild);
    return () => { ro.disconnect(); clearTimeout(timer); };
  }, []);

  const plan = useMemo(() => size && layPocket(size), [size]);
  const some = useMemo(() => (turn ? items.map((x) => [x, hash(turn, x.id)]).sort((a, b) => a[1] - b[1]).map(([x]) => x) : items), [items, turn]);
  const cards = useMemo(() => (plan ? tuck(some, plan) : []), [some, plan]);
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
    <section ref={coat} className={`${r.room} ${s.coat}`} aria-label={title}>
      <div className={r.scene} aria-hidden="true">
        <span className={s.cloth} />
        {plan && <Painted key={JSON.stringify(plan.coat)} w={size.w} h={size.h} rank={1} job={{ type: 'coat', w: size.w, h: size.h, ...plan.coat }} className={r.painted} />}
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
          <div className={s.cards} data-sunk={sunk}>
            {cards.map((c, i) => <Card key={`${turn}:${c.item.id}`} card={c} order={i} on={on} />)}
          </div>
          <Front plan={plan} />
        </>
      )}
    </section>
  );
}

/** Something that looks out of the pocket: pointed at it comes up a little, and pressed it is opened. */
function Card({ card: { item, x, y, w, h, tilt, peek }, order, on }) {
  const { id, type, kind, post } = item, name = nameOf(item), media = type === 'file' && !!kind;
  const props = {
    className: s.card, style: { left: x, top: y, width: w, height: h, rotate: `${tilt}deg`, '--sink': `${hidden(peek)}px`, '--i': order }, title: `${name}\n${item.author.name}`, 'aria-label': `${name} · ${item.author.name}`,
    'data-type': type, ...about(() => on.subject(item)),
  };
  const look = <Look item={item} />;
  return media ? <button type="button" {...props} data-media={id} onClick={() => on.view(id)}>{look}</button> : <Link to={paths.post(post.id)} draggable={false} {...props}>{look}</Link>;
}

/** The front of the pocket, over what is in it. Until it is painted it is cut out of plain cloth. */
function Front({ plan: { pocket, h } }) {
  const outline = useMemo(() => `M${pocketShape(pocket.w).map(([a, b]) => `${a.toFixed(1)} ${b.toFixed(1)}`).join('L')}Z`, [pocket.w]);
  const high = h - pocket.y + RIM;
  return (
    <Painted w={pocket.w + 2 * RIM} h={high} rank={1} job={{ type: 'pocket', w: pocket.w, h: h - pocket.y, rim: RIM }} className={s.front} style={{ left: pocket.x - RIM, top: pocket.y - RIM }}>
      <svg className={s.plain} width={pocket.w + 2 * RIM} height={high} viewBox={`${-RIM} ${-RIM} ${pocket.w + 2 * RIM} ${high}`}><path d={outline} /></svg>
    </Painted>
  );
}
