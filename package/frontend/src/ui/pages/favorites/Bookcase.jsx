import { memo, useImperativeHandle, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { nameOf } from '../../../bridge/index.js';
import { Link, paths } from '../../../app/router.jsx';
import { useT } from '../../../i18n/index.jsx';
import { about } from '../../lib/about.js';
import { useFormat } from '../../lib/format.js';
import { calm } from '../../lib/motion.js';
import { Painted } from '../../art/land/Painted.jsx';
import { COVERS, backOf } from '../../art/land/bookcase.js';
import { hash } from '../../art/starry/engine.js';
import { Button } from '../../components/controls.jsx';
import { useFontReady } from '../home/HomeHero.jsx';
import { layBookcase, setOut } from './bookcaseLayout.js';
import { Look } from './Look.jsx';
import { shapeOf } from './plan.js';
import r from '../multimedia/Room.module.css';
import s from './Bookcase.module.css';

const STEP = 24, BACK = 300;     // px: it is painted anew for every width, so a little more or less makes no difference · ms
const RIM = 5;                   // px of paper around a picture. What is paper itself has none
/** Asked for others, they stay for as long as the app is open. */
let round = 0;

/** Where the style sheets put the words over the shelves. They count the scrollbar, so it is not to be told from the width. */
const PHONE = '(max-width: 760px)';
const isMedia = (item) => item.type === 'file' && !!item.kind;

/**
 * The bookcase at the top of the page, and the favorites that stand on its shelves before the books: the first ones as they are arranged, or others
 * when they are asked for. While there are none it is full of books all the same. items: all favorites, in their order · on: see Wall
 */
export function Bookcase({ ref, items, on }) {
  const t = useT();
  const fmt = useFormat();
  const [size, setSize] = useState(null), [turn, setTurn] = useState(round), [away, setAway] = useState(false);
  const bookcase = useRef(null), words = useRef(null);
  useImperativeHandle(ref, () => bookcase.current, []);
  useLayoutEffect(() => {
    let timer = 0;
    const measure = () => {
      const el = bookcase.current;
      if (!el.clientWidth) return;                         // it is not on show
      const box = words.current.getBoundingClientRect(), at = el.getBoundingClientRect(), pad = parseFloat(getComputedStyle(words.current).paddingLeft);
      const next = { w: Math.ceil(el.clientWidth / STEP) * STEP, h: el.clientHeight, shown: el.clientWidth, narrow: matchMedia(PHONE).matches, x0: Math.round(box.left - at.left + pad), x1: Math.round(box.right - at.left - pad), under: Math.round(words.current.firstChild.getBoundingClientRect().bottom - at.top) };
      setSize((cur) => (cur && Object.keys(next).every((k) => cur[k] === next[k]) ? cur : next));
    };
    measure();
    const ro = new ResizeObserver(() => { clearTimeout(timer); timer = setTimeout(measure, 160); });
    ro.observe(bookcase.current);
    ro.observe(words.current.firstChild);
    return () => { ro.disconnect(); clearTimeout(timer); };
  }, []);

  const plan = useMemo(() => size && layBookcase(size), [size]);
  const some = useMemo(() => (turn ? items.map((x) => [x, hash(turn, x.id)]).sort((a, b) => a[1] - b[1]).map(([x]) => x) : items), [items, turn]);
  const cards = useMemo(() => (plan ? setOut(some.map((item) => ({ item, shape: shapeOf(item), rim: isMedia(item) ? RIM : 0 })), plan.places) : []), [some, plan]);
  const others = () => {
    if (away) return;
    setAway(true);
    setTimeout(() => { round++; setTurn(round); setAway(false); }, calm() ? 0 : BACK);
  };

  const title = t('favorites.title'), titleReady = useFontReady('PP WenKai', title);
  const posts = items.filter((x) => x.type === 'post').length, files = items.length - posts, authors = new Set(items.map((x) => x.author.id)).size;
  const what = [posts && t('stats.count.posts', { n: fmt.number(posts) }), files && t('stats.count.files', { n: fmt.number(files) })].filter(Boolean).join(t('multimedia.and.last'));
  const says = !items.length ? t('favorites.none') : t(authors > 1 ? 'multimedia.has' : 'multimedia.hasOnly', { what, authors: t('multimedia.authors', { n: fmt.number(authors) }) });
  const job = plan && { type: 'bookcase', w: size.w, h: size.h, ...plan.job };
  return (
    <section ref={bookcase} className={`${r.room} ${s.bookcase}`} aria-label={title}>
      <div className={s.scene} aria-hidden="true">
        {plan && <Plain w={size.w} h={size.h} shelves={plan.shelves} />}
        {plan && <Painted key={JSON.stringify(job)} w={size.w} h={size.h} rank={1} job={job} className={r.painted} />}
      </div>
      <span className={s.veil} aria-hidden="true" />
      <div ref={words} className={r.words}>
        <div className={r.text}>
          <h1 className={`${r.title} kai`} data-ready={titleReady}>{title}</h1>
          <p className={`${r.says} num`}>{says}</p>
          {plan && items.length > cards.length && !size.narrow && <div className={r.acts}><Button tone="art" size="sm" icon="shuffle" onClick={others}>{t('multimedia.others')}</Button></div>}
        </div>
      </div>
      <div className={s.cards} data-away={away}>{cards.map((c, i) => <Card key={`${turn}:${c.item.id}`} card={c} order={i} on={on} />)}</div>
    </section>
  );
}

/** The same bookcase in plain colours: it is there from the first moment, and stays where nothing can be painted. One path for all books in a colour. */
const Plain = memo(function Plain({ w, h, shelves }) {
  const books = COVERS.map(() => ''), point = ([x, y]) => `${x.toFixed(1)} ${y.toFixed(1)}`;
  for (const shelf of shelves) for (const book of shelf.books) { const at = backOf(book, shelf.y1); books[book.bound] += `M${[at(0, 0), at(1, 0), at(1, 1), at(0, 1)].map(point).join('L')}Z`; }
  return (
    <svg className={s.plain} width={w} height={h}>
      <path d={shelves.map(({ x0, x1, y0, y1 }) => `M${x0} ${y0}H${x1}V${y1}H${x0}Z`).join('')} fill="#1a1636" />
      {books.map((d, i) => <path key={i} d={d} fill={COVERS[i]} stroke="#1a1636" strokeWidth="0.8" />)}
    </svg>
  );
});

/** Something that stands on a shelf, with its shadow on the books behind it: that goes no farther than the shelf. Pointed at it comes nearer, and pressed it is opened. */
function Card({ card: { item, rim, x, y, w, h, tilt, shelf }, order, on }) {
  const { id, type, post } = item, name = nameOf(item);
  const props = {
    // it stands on its lower edge, or if it leans on one of its corners
    className: s.card, style: { left: x, top: y, width: w, height: h, rotate: `${tilt}deg`, transformOrigin: `${tilt ? (tilt > 0 ? w + rim : -rim) : w / 2}px ${h + rim}px`, '--rim': `${rim}px`, '--i': order }, title: `${name}\n${item.author.name}`, 'aria-label': `${name} · ${item.author.name}`,
    'data-type': type, ...about(() => on.subject(item)),
  };
  const look = <Look item={item} />;
  return (
    <>
      {isMedia(item) ? <button type="button" {...props} data-media={id} onClick={() => on.view(id)}>{look}</button> : <Link to={paths.post(post.id)} draggable={false} {...props}>{look}</Link>}
      <span className={s.shelf} style={{ left: shelf.x0, top: shelf.y0, width: shelf.x1 - shelf.x0, height: shelf.y1 - shelf.y0 }} aria-hidden="true">
        <i style={{ left: x - rim - shelf.x0, top: y - rim - shelf.y0, width: w + 2 * rim, height: h + 2 * rim, '--i': order }} />
      </span>
    </>
  );
}
