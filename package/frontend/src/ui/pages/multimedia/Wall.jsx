import { memo, useRef, useState } from 'react';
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
import { Marked } from '../../features/search/SearchResults.jsx';
import { postAt } from './plan.js';
import { isExtreme, neighbour, proportionsOf } from './wallLayout.js';
import s from './Wall.module.css';

/**
 * Files hung in rows. One stop for the Tab key; the arrows go from file to file.
 * wall: see layWalls · range: [first, last + 1] of its files, those that are near the window (see filesBetween) · get: see useMediaItems ·
 * byline: name the authors too · on: { view, pick, setMany, subject (of an item, for its menu), reveal (see Walls) }
 */
export function Wall({ wall: { files, laid }, range: [first, end], found, get, view, byline, picked, selecting, on }) {
  const box = useRef(null);
  const [at, setAt] = useState(0);
  const stop = at >= first && at < end ? at : first;       // where the Tab key stops: only what is here can have the focus
  // pointing at a title brings out what belongs to it
  const point = (post) => { for (const el of box.current.querySelectorAll('[data-post]')) el.toggleAttribute('data-mine', el.dataset.post === post); box.current.toggleAttribute('data-pointed', !!post); };
  const onKey = (e) => {
    if (!e.key.startsWith('Arrow') || !e.target.matches('[data-face]')) return;
    e.preventDefault();
    const next = neighbour(laid, stop, e.key);
    setAt(next);
    on.reveal(found.ids[files[next].i], (el) => el.querySelector('[data-face]').focus({ preventScroll: true }));
  };
  return (
    <div ref={box} className={s.wall} data-selecting={selecting} onKeyDown={onKey}>
      {view.titles && laid.titles.filter((x) => x.at >= first && x.at < end).map(({ at: a, to: b, x, y, w }) => {
        const { i } = files[a], id = found.ids[i], item = get(id), { from, count } = postAt(found, i);
        return item && <Title key={id} item={item} ranges={found.titles?.[item.post.id]} start={from} place={i - from + 1} until={files[b].i - from + 1} of={count} box={`${x},${y},${w}`} byline={byline} found={found} picked={picked} selecting={selecting} setMany={on.setMany} onPoint={point} />;
      })}
      {files.slice(first, end).map(({ i }, n) => {
        const k = first + n, id = found.ids[i], { x, y, w, h } = laid.tiles[k];
        return <Tile key={id} id={id} item={get(id)} moment={found.moments?.[id]} reason={found.reasons?.[id]} box={`${x},${y},${w},${h}`} order={k} crop={view.crop} stop={k === stop} picked={picked.has(id)} selecting={selecting} on={on} onStop={setAt} />;
      })}
    </div>
  );
}

const placed = (box) => { const [x, y, width, height] = box.split(',').map(Number); return { width, ...(height && { height }), translate: `${x}px ${y}px` }; };

/** The title over the files of a post. In the rows it goes on in, it says how far it has come. ranges: where in it the words are that were searched for */
const Title = memo(function Title({ item, ranges, start, place, until, of, box, byline, found, picked, selecting, setMany, onPoint }) {
  const t = useT();
  const { post, author } = item, all = selecting ? found.ids.slice(start, start + of) : null, n = all?.reduce((sum, x) => sum + picked.has(x), 0);
  return (
    <div className={s.title} style={placed(box)} data-glide={`title:${item.id}`} data-on={place > 1 ? 'going' : 'new'} data-narrow={Number(box.split(',')[2]) < 74} onPointerEnter={() => onPoint(post.id)} onPointerLeave={() => onPoint(null)}>
      {selecting && place === 1 && <button type="button" role="checkbox" aria-checked={n === of ? true : n ? 'mixed' : false} aria-label={t('multimedia.selectPost')} className={s.titleTick} onClick={() => setMany(all, n !== of)}><Tick state={!n ? 'off' : n === of ? 'on' : 'mixed'} size={14} /></button>}
      <Link to={paths.post(post.id)} className={s.titleLink} title={byline ? `${author.name} · ${post.title}` : post.title}>
        {byline && <Avatar src={author.avatar} name={author.name} size={16} />}
        <span><Marked text={post.title} ranges={ranges} /></span>
      </Link>
      {(place > 1 || until < of) && <span className={`${s.part} num`}>{place === until ? place : `${place}–${until}`} / {of}</span>}
      <i />
    </div>
  );
});

const Tile = memo(function Tile({ id, item, moment, reason, box, order, crop, stop, picked, selecting, on, onStop }) {
  const t = useT();
  const { onPointerDown, onPointerEnter, onClick, onKeyDown } = on.pick(id);
  const choose = selecting ? { onPointerDown, onPointerEnter, onClick, onKeyDown, role: 'checkbox', 'aria-checked': picked }
    : { onClick: (e) => { if (e.ctrlKey || e.metaKey || e.shiftKey) on.setMany([id], true); else on.view(id); }, onPointerDown: (e) => { if (e.pointerType === 'touch') onPointerDown(e); } };      // a finger that rests on a file chooses it
  return (
    <div className={s.tile} style={{ ...placed(box), '--i': Math.min(order, 30) }} data-media={id} data-pick={id} data-glide={id} data-post={item?.post.id} data-picked={picked} data-said={!!reason} data-keeps="" {...about(() => item && on.subject(item))}>
      <button type="button" className={s.face} data-face="" tabIndex={stop ? 0 : -1} onFocus={() => onStop(order)} aria-label={item ? `${item.post.title} · ${item.name}.${item.ext}${reason ? ` · ${reason.text}` : ''}` : undefined} {...choose}>
        {item && <Face item={item} crop={crop} moment={moment} reason={reason} />}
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
 * is pointed at. moment: where in it something was found (see toMoment): it is shown by that picture, and plays from there ·
 * reason: the note or the name by which it was found, { field, text, ranges }
 */
export function Face({ item, crop, moment, reason }) {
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
      <span className={s.foot}>
        <span className={`${s.marks} num`}>
          {moment && <MomentFlag at={moment.at} className={s.flag} />}
          {kind !== 'image' && <span><Icon name={video ? 'play' : 'music'} size={12} />{duration ? fmt.duration(duration) : ''}</span>}
          {notes.length > 0 && <span><Icon name="note" size={13} />{notes.length}</span>}
        </span>
        {reason && <span className={s.reason}><Icon name={reason.field === 'notes' ? 'note' : 'image'} size={13} /><span className={reason.field === 'notes' ? 'kai' : undefined}><Marked text={reason.text} ranges={reason.ranges} /></span></span>}
      </span>
    </span>
  );
}
