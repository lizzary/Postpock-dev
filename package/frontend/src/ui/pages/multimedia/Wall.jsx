import { memo, useMemo, useRef, useState } from 'react';
import { Link, paths } from '../../../app/router.jsx';
import { useT } from '../../../i18n/index.jsx';
import { about } from '../../lib/about.js';
import { useFormat } from '../../lib/format.js';
import { Icon } from '../../icons/Icon.jsx';
import { Tick } from '../../components/controls.jsx';
import { Avatar, Picture } from '../../components/media.jsx';
import { MomentFlag } from '../../components/moment.jsx';
import { waveOf } from '../../components/wave.js';
import { Star } from '../../features/favorites/Star.jsx';
import { postAt } from './plan.js';
import { isExtreme, layWall, neighbour, proportionsOf } from './wallLayout.js';
import s from './Wall.module.css';

const PEEK = 46;                 // px of the third row that look out while the wall is folded

/**
 * Files from `from` to `to`, hung in rows. When the number to a row or their proportions change, every file glides to
 * its new place. One stop for the Tab key; the arrows go from file to file.
 * get: see useMediaItems · byline: name the authors too · on: { view, pick, setMany, subject (of an item, for its menu) }
 */
export function Wall({ found, from, to, get, width, columns, view, folded, byline, picked, selecting, on }) {
  const box = useRef(null);
  const [at, setAt] = useState(0);                // the file the Tab key stops at
  const files = useMemo(() => found.ids.slice(from, to).map((id, i) => { const item = get(id), post = postAt(found, from + i); return { id, item, post: post.k, start: post.from, place: from + i - post.from + 1, of: post.count, ratio: proportionsOf(item) }; }).filter((f) => f.item !== null), [found, from, to, get]);
  const laid = useMemo(() => layWall(files, { width, columns, crop: view.crop, titled: view.titles, tallest: Math.max(420, innerHeight * 0.92) }), [files, width, columns, view.crop, view.titles]);
  const third = folded && laid.rows[2];
  // pointing at a title brings out what belongs to it
  const point = (post) => { for (const el of box.current.querySelectorAll('[data-post]')) el.toggleAttribute('data-mine', el.dataset.post === post); box.current.toggleAttribute('data-pointed', !!post); };
  const onKey = (e) => {
    if (!e.key.startsWith('Arrow') || !e.target.matches('[data-face]')) return;
    e.preventDefault();
    const next = neighbour(laid, Math.min(at, files.length - 1), e.key);
    setAt(next);
    box.current.querySelector(`[data-media="${files[next].id}"] [data-face]`)?.focus();
  };
  return (
    <div ref={box} className={s.wall} data-folded={folded} data-selecting={selecting} style={{ height: third ? third.y + PEEK : laid.height }} onKeyDown={onKey}>
      {view.titles && laid.titles.map(({ at: a, to: b, x, y, w }) => (
        <Title key={files[a].id} item={files[a].item} file={files[a]} until={files[b].place} box={`${x},${y},${w}`} byline={byline} found={found} picked={picked} selecting={selecting} setMany={on.setMany} onPoint={point} hidden={third && y > third.y} />
      ))}
      {files.map((f, i) => {
        const { x, y, w, h } = laid.tiles[i];
        return <Tile key={f.id} id={f.id} item={f.item} moment={found.moments?.[f.id]} box={`${x},${y},${w},${h}`} order={i} crop={view.crop} stop={i === Math.min(at, files.length - 1)} picked={picked.has(f.id)} selecting={selecting} hidden={!!third && y >= third.y} on={on} onStop={setAt} />;
      })}
    </div>
  );
}

const placed = (box) => { const [x, y, width, height] = box.split(',').map(Number); return { width, ...(height && { height }), transform: `translate(${x}px, ${y}px)` }; };

/** The title over the files of a post. In the rows it goes on in, it says how far it has come. */
const Title = memo(function Title({ item, file: { start, place, of }, until, box, byline, found, picked, selecting, setMany, onPoint, hidden }) {
  const t = useT();
  if (!item) return null;
  const { post, author } = item, all = selecting ? found.ids.slice(start, start + of) : null, n = all?.reduce((sum, x) => sum + picked.has(x), 0);
  return (
    <div className={s.title} style={placed(box)} data-on={place > 1 ? 'going' : 'new'} data-narrow={Number(box.split(',')[2]) < 74} inert={hidden || undefined} onPointerEnter={() => onPoint(post.id)} onPointerLeave={() => onPoint(null)}>
      {selecting && place === 1 && <button type="button" role="checkbox" aria-checked={n === of ? true : n ? 'mixed' : false} aria-label={t('multimedia.selectPost')} className={s.titleTick} onClick={() => setMany(all, n !== of)}><Tick state={!n ? 'off' : n === of ? 'on' : 'mixed'} size={14} /></button>}
      <Link to={paths.post(post.id)} className={s.titleLink} title={byline ? `${author.name} · ${post.title}` : post.title}>
        {byline && <Avatar src={author.avatar} name={author.name} size={16} />}
        <span>{post.title}</span>
      </Link>
      {(place > 1 || until < of) && <span className={`${s.part} num`}>{place === until ? place : `${place}–${until}`} / {of}</span>}
      <i />
    </div>
  );
});

const Tile = memo(function Tile({ id, item, moment, box, order, crop, stop, picked, selecting, hidden, on, onStop }) {
  const t = useT();
  const { onPointerDown, onPointerEnter, onClick, onKeyDown } = on.pick(id);
  const choose = selecting ? { onPointerDown, onPointerEnter, onClick, onKeyDown, role: 'checkbox', 'aria-checked': picked }
    : { onClick: (e) => { if (e.ctrlKey || e.metaKey || e.shiftKey) on.setMany([id], true); else on.view(id); }, onPointerDown: (e) => { if (e.pointerType === 'touch') onPointerDown(e); } };      // a finger that rests on a file chooses it
  return (
    <div className={s.tile} style={{ ...placed(box), '--i': Math.min(order, 30) }} data-media={id} data-pick={id} data-post={item?.post.id} data-picked={picked} data-keeps="" inert={hidden || undefined} {...about(() => item && on.subject(item))}>
      <button type="button" className={s.face} data-face="" tabIndex={stop ? 0 : -1} onFocus={() => onStop(order)} aria-label={item ? `${item.post.title} · ${item.name}.${item.ext}` : undefined} {...choose}>
        {item && <Face item={item} crop={crop} moment={moment} />}
      </button>
      {item && (
        <>
          <button type="button" tabIndex={-1} className={s.tick} aria-label={t('multimedia.select')} onPointerDown={onPointerDown} onPointerEnter={onPointerEnter} onClick={onClick}><Tick state={picked ? 'on' : 'off'} size={18} /></button>
          <Star id={id} still={selecting} tabIndex={-1} />
          {selecting ? <button type="button" tabIndex={-1} className={s.go} aria-label={t('multimedia.view')} title={t('multimedia.view')} onClick={() => on.view(id)}><Icon name="expand" size={15} /></button>
            : <Link to={paths.post(item.post.id)} tabIndex={-1} className={s.go} aria-label={t('multimedia.openPost')} title={`${t('multimedia.openPost')}: ${item.post.title}`}><Icon name="arrow-up-right" size={16} /></Link>}
        </>
      )}
    </div>
  );
});

/**
 * What a file looks like: the picture, or for video and audio its still or cover. A video plays, without a sound, while it
 * is pointed at. moment: where in it something was found (see api.media.find): it is shown by that picture, and plays from there
 */
export function Face({ item, crop, moment }) {
  const fmt = useFormat();
  const [playing, setPlaying] = useState(false);
  const timer = useRef(0);
  const { kind, preview, notes, duration } = item, video = kind === 'video';
  const look = video ? { onPointerEnter: (e) => { if (e.pointerType === 'mouse') timer.current = setTimeout(() => setPlaying(true), 380); }, onPointerLeave: () => { clearTimeout(timer.current); setPlaying(false); } } : null;
  return (
    <span className={s.look} data-kind={kind} {...look}>
      {preview ? <Picture src={moment?.frame ?? item.previewSource ?? preview} alt={item.alt ?? ''} fit={!crop && kind === 'image' && isExtreme(proportionsOf(item)) ? 'contain' : 'cover'} className={s.pic} />
        : <span className={`${s.plain} typed`} style={{ '--tint': `var(--kind-${kind})` }}><Icon name={kind} size={24} /><b>{item.name}.{item.ext}</b></span>}
      {playing && <video className={s.moving} src={item.url} muted autoPlay loop playsInline onLoadedMetadata={(e) => { if (moment) e.currentTarget.currentTime = moment.at; }} />}
      {kind === 'audio' && <span className={s.wave}>{waveOf(item.id, 26).map((h, i) => <i key={i} style={{ height: `${h * 100}%` }} />)}</span>}
      <span className={`${s.marks} num`}>
        {moment && <MomentFlag at={moment.at} className={s.flag} />}
        {kind !== 'image' && <span><Icon name={video ? 'play' : 'music'} size={12} />{duration ? fmt.duration(duration) : ''}</span>}
        {notes.length > 0 && <span><Icon name="note" size={13} />{notes.length}</span>}
      </span>
    </span>
  );
}
