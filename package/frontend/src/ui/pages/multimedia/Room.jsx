import { useLayoutEffect, useMemo, useRef, useState } from 'react';
import { useMediaCounts } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { about } from '../../lib/about.js';
import { useFormat } from '../../lib/format.js';
import { sway } from '../../lib/motion.js';
import { Painted } from '../../art/land/Painted.jsx';
import { FLOOR, FRAME_ROOM, SKIRT } from '../../art/land/room.js';
import { Button } from '../../components/controls.jsx';
import { DatabaseMark } from '../../components/database.jsx';
import { Avatar, Picture } from '../../components/media.jsx';
import { PlatformMark } from '../../components/platform.jsx';
import { useFontReady } from '../home/HomeHero.jsx';
import { hang, lampsFor, useHungPictures } from './hanging.js';
import s from './Room.module.css';

const STEP = 24;                 // px: the room is painted anew for every width, so a little more or less makes no difference
/** Asked for others, they stay for as long as the app is open. */
let round = 0;

/**
 * The room at the entrance: a few pictures of the scope on a painted wall, others every day, and what there is to see.
 * scope: { platforms, authors } · author, platform: whose files these are, if not everyone's · onView(files, id) · onPlay(): a slideshow of
 * all that hangs under it, null when that is nothing · search({ url, name }): look for pictures like it
 */
export function Room({ ref, scope, totals, author, platform, onView, onPlay, search }) {
  const t = useT();
  const fmt = useFormat();
  const [size, setSize] = useState(null);
  const [turn, setTurn] = useState(round);
  const words = useRef(null);
  useLayoutEffect(() => {
    let timer = 0;
    const measure = () => {
      const el = ref.current, r = words.current.getBoundingClientRect(), at = el.getBoundingClientRect(), pad = parseFloat(getComputedStyle(words.current).paddingLeft);
      const next = { w: Math.ceil(el.clientWidth / STEP) * STEP, h: el.clientHeight, shown: el.clientWidth, x0: Math.round(r.left - at.left + pad), x1: Math.round(r.right - at.left - pad), under: Math.round(words.current.firstChild.getBoundingClientRect().bottom - at.top) };
      setSize((cur) => (cur && Object.keys(next).every((k) => cur[k] === next[k]) ? cur : next));
    };
    measure();
    const ro = new ResizeObserver(() => { clearTimeout(timer); timer = setTimeout(measure, 160); });
    ro.observe(ref.current);
    ro.observe(words.current.firstChild);
    return () => { ro.disconnect(); clearTimeout(timer); };
  }, [ref]);

  const { data: files } = useHungPictures(scope, turn);
  const { data: scoped } = useMediaCounts(totals ? null : scope);
  const counts = totals ?? scoped;
  const narrow = size && size.shown < 760;
  const area = useMemo(() => {
    if (!size) return null;
    const y1 = size.h - FLOOR - SKIRT - 12;
    return narrow ? { x0: size.x0 - 10, x1: size.x1 + 10, y0: size.under + 40, y1 } : { x0: size.x0 + 396, x1: size.x1 - (size.shown > 1240 ? 128 : 0), y0: 98, y1 };
  }, [size, narrow]);
  const hung = useMemo(() => (area && files ? hang(files, area) : []), [area, files]);
  // one lamp over the words, the others between the pictures
  const job = area && { type: 'room', w: size.w, h: size.h, lamps: narrow ? [{ x: Math.round(size.shown * 0.74), y: 92 }] : [{ x: size.x0 + 176, y: 98 }, ...lampsFor(area)], chair: size.shown > 1240 ? size.x1 - 44 : null };

  const title = t('multimedia.title'), titleReady = useFontReady('PP WenKai', title);
  const what = ['image', 'video', 'audio'].filter((k) => counts?.[k]).map((k) => t(`multimedia.amount.${k}`, { n: fmt.number(counts[k]) }));
  const says = !what.length ? '\u00a0' : t(counts.authors > 1 ? 'multimedia.has' : 'multimedia.hasOnly', { what: [what.slice(0, -1).join(t('multimedia.and.comma')), what.at(-1)].filter(Boolean).join(t('multimedia.and.last')), authors: t('multimedia.authors', { n: fmt.number(counts.authors) }) });
  const whose = author ? { mark: <Avatar src={author.avatar} name={author.name} size={24} />, name: author.name, database: author.databaseId } : platform && { mark: <PlatformMark platform={platform} size={22} />, name: platform.name };
  return (
    <section ref={ref} className={s.room} aria-label={title}>
      <div className={s.scene} aria-hidden="true">
        <span className={s.plain} style={{ '--floor': `${FLOOR}px` }} />
        {job && <Painted key={JSON.stringify(job)} w={size.w} h={size.h} rank={1} job={job} className={s.painted} />}
      </div>
      <span className={s.veil} aria-hidden="true" />
      <div ref={words} className={s.words}>
        <div className={s.text}>
          <h1 className={`${s.title} kai`} data-ready={titleReady}>{title}</h1>
          {whose && <p className={s.whose}>{whose.mark}<span>{whose.name}</span><DatabaseMark id={whose.database} /></p>}
          <p className={`${s.says} num`}>{says}</p>
          <div className={s.acts}>
            {onPlay && <Button tone="art" size="sm" icon="slides" onClick={onPlay}>{t('multimedia.slideshow')}</Button>}
            {files?.length > 1 && !narrow && <Button tone="art" size="sm" icon="shuffle" onClick={() => { round++; setTurn(round); }}>{t('multimedia.others')}</Button>}
          </div>
        </div>
      </div>
      {hung.map(({ x, y, pictures }, i) => (
        <div key={`${turn}:${pictures[0].file.id}`} className={s.hung} style={{ left: x, top: y, '--i': i }} onPointerEnter={(e) => sway(e.currentTarget, { far: 1.5, ms: 2400 })}>
          {pictures.map((p) => (
            <button key={p.file.id} type="button" className={s.picture} data-media={p.file.id} style={{ left: p.x, top: p.y, width: p.w, height: p.h, '--b': `${p.b}px` }} onClick={() => onView(files, p.file.id)} aria-label={`${p.file.post.title} · ${p.file.author.name}`} title={`${p.file.post.title}\n${p.file.author.name}`}
              {...about({ type: 'file', at: 'multimedia', file: p.file, post: p.file.post, author: p.file.author, view: (id) => onView(files, id), search })}>
              <Picture src={p.file.previewSource} className={s.pic} eager />
              <Painted w={p.w + 2 * (p.b + FRAME_ROOM.side)} h={p.h + 2 * p.b + FRAME_ROOM.top + FRAME_ROOM.bottom} rank={2} job={{ type: 'frame', w: p.w, h: p.h, b: p.b, style: p.style, seed: p.file.id, short: !!p.short }}
                className={s.frame} style={{ left: -p.b - FRAME_ROOM.side, top: -p.b - FRAME_ROOM.top }}><span className={s.moulding} style={{ inset: `${FRAME_ROOM.top}px ${FRAME_ROOM.side}px ${FRAME_ROOM.bottom}px` }} /></Painted>
            </button>
          ))}
        </div>
      ))}
    </section>
  );
}
