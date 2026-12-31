import { ViewTransition, useImperativeHandle, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { nameOf } from '../../../bridge/index.js';
import { Link, navigate, paths } from '../../../app/router.jsx';
import { useT } from '../../../i18n/index.jsx';
import { about } from '../../lib/about.js';
import { FILE_ICON } from '../../lib/files.js';
import { useReorder } from '../../lib/useReorder.js';
import { Icon } from '../../icons/Icon.jsx';
import { Tick } from '../../components/controls.jsx';
import { DatabaseMark } from '../../components/database.jsx';
import { Avatar, Picture } from '../../components/media.jsx';
import { Star } from '../../features/favorites/Star.jsx';
import { showInPost } from '../../features/lightbox/showInPost.js';
import { Marked } from '../../features/search/SearchResults.jsx';
import { DropMarker } from '../home/Library.jsx';
import { neighbour } from '../multimedia/wallLayout.js';
import { Look } from './Look.jsx';
import { TITLES, layRows, shapeOf } from './plan.js';
import s from './Wall.module.css';

const AROUND = 900, STEP = 300;  // px beyond the window in which there is something already, and that are scrolled before it is looked again

/** Which part of a box is near the window: [from, to], px from its top. */
function useNear(box) {
  const [near, setNear] = useState([-AROUND, 2 * AROUND + 1200]);
  const look = () => {
    const from = Math.floor(-box.current.getBoundingClientRect().top / STEP) * STEP - AROUND, to = from + innerHeight + 2 * AROUND + STEP;
    setNear((cur) => (cur[0] === from && cur[1] === to ? cur : [from, to]));
  };
  useLayoutEffect(look);                                  // what is over it has changed
  useLayoutEffect(() => {
    for (const type of ['scroll', 'resize']) window.addEventListener(type, look, { passive: true });
    return () => { for (const type of ['scroll', 'resize']) window.removeEventListener(type, look); };
  }, []); // eslint-disable-line react-hooks/exhaustive-deps
  return near;
}

/**
 * Favorites in rows, posts and files side by side. However many there are, only those near the window are on the page. When
 * their order changes everything glides to its new place. One stop for the Tab key; the arrows go from one to the next.
 * hits: Map of id → what was found in it (see api.favoriteSearch) · movable: they can be dragged to another place · covered():
 * px at the top of the window that lie under the bars
 * on: { view(id), pick(id), pickMore(id), take([id]), move(id, among: [id], index), subject(item) } · ref: { reveal(id): have it in view → is it here }
 */
export function Wall({ ref, items, width, size, titled, hits, picked, selecting, movable, covered, on }) {
  const box = useRef(null);
  const [at, setAt] = useState(0);                         // the one the Tab key stops at
  const laid = useMemo(() => layRows(items.map(shapeOf), { width, size, titled }), [items, width, size, titled]);
  const [from, to] = useNear(box);
  const here = () => [...box.current.querySelectorAll('[data-reorder-id]')].map((el) => el.dataset.reorderId);
  const drag = useReorder({ listRef: box, mode: 'grid', axis: 'y', inset: { top: covered }, disabled: !movable || selecting, onDrop: (id, index) => on.move(id, here(), index) });
  const stop = Math.min(at, items.length - 1);
  const bringIntoView = (i) => {
    const { y, h } = laid.tiles[i], top = box.current.getBoundingClientRect().top + y;
    if (top < covered() + 12 || top + h > innerHeight - 20) window.scrollBy({ top: top - (innerHeight - h) / 2, behavior: 'instant' });
  };
  useImperativeHandle(ref, () => ({ reveal: (id) => { const i = items.findIndex((x) => x.id === id); if (i >= 0) bringIntoView(i); return i >= 0; } }));
  const goTo = (i) => {
    setAt(i);
    bringIntoView(i);
    const face = () => box.current?.querySelector(`[data-favorite="${items[i].id}"] [data-face]`);
    if (face()) face().focus({ preventScroll: true }); else requestAnimationFrame(() => face()?.focus({ preventScroll: true }));
  };
  const goOn = useRef(false);                              // one was taken out with the keyboard: the next one is where it was
  useLayoutEffect(() => { if (goOn.current && items.length) goTo(stop); goOn.current = false; }, [items]); // eslint-disable-line react-hooks/exhaustive-deps
  const onKey = (e) => {
    if (!e.target.matches('[data-face]')) return;
    if (e.key.startsWith('Arrow')) { e.preventDefault(); goTo(neighbour(laid, stop, e.key)); }
    if (e.key === 'Delete' && !selecting) { e.preventDefault(); goOn.current = true; on.take([items[stop].id]); }
  };
  return (
    <div ref={box} className={s.wall} style={{ height: laid.height }} data-selecting={selecting} data-movable={movable && !selecting} data-moving={!!drag.dragId} onKeyDown={onKey}>
      {items.map((item, i) => {
        const place = laid.tiles[i], { id } = item;
        if ((place.y + place.h + TITLES < from || place.y > to) && id !== drag.dragId) return null;
        return <Tile key={id} item={item} place={place} order={i} titled={titled} hit={hits?.get(id)} stop={i === stop} picked={picked.has(id)} selecting={selecting} drag={drag.handle(id)} on={on} onStop={setAt} />;
      })}
      <DropMarker marker={drag.marker} />
    </div>
  );
}

function Tile({ item, place: { x, y, w, h }, order, titled, hit, stop, picked, selecting, drag, on, onStop }) {
  const t = useT();
  const { id, type, kind, post } = item, media = type === 'file' && !!kind, name = nameOf(item);
  const pick = on.pick(id), choose = { onPointerDown: pick.onPointerDown, onPointerEnter: pick.onPointerEnter, onClick: pick.onClick };
  const face = { className: s.face, 'data-face': '', 'data-media': media ? id : undefined, tabIndex: stop ? 0 : -1, onFocus: () => onStop(order), 'aria-label': `${name} · ${item.author.name}` };
  /** With Ctrl or Shift it is chosen, and everything else follows from that. */
  const press = (act) => (e) => { if (e.ctrlKey || e.metaKey || e.shiftKey) { e.preventDefault(); on.pickMore(id); } else act?.(e); };
  const cover = type === 'post' ? <ViewTransition name={`post-art-${id}`} share="morph"><Picture src={item.cover?.url} className={s.cover} /></ViewTransition> : null;
  const look = <Look item={item} cover={cover} moment={hit?.moment} />;
  /** To the post; to a file in it that can only be downloaded; or to the moment that was found in one of its videos or recordings. */
  const there = type === 'file' ? () => navigate(paths.post(post.id), { to: `[data-file="${id}"]` }) : hit?.moment && (() => showInPost(id, hit.fileId, { moment: hit.moment, noted: hit.notes?.length > 0 }));
  return (
    <div className={s.tile} style={{ translate: `${x}px ${y}px`, width: w, height: h + (titled ? TITLES : 0), '--h': `${h}px`, '--i': Math.min(order, 24) }} data-favorite={id} data-pick={id} data-picked={picked} data-type={type} data-keeps="" {...(selecting ? null : drag)} {...about(() => on.subject(item))}>
      {selecting ? <button type="button" {...face} {...pick} role="checkbox" aria-checked={picked}>{look}</button>
        : media ? <button type="button" {...face} onClick={press(() => on.view(id))}>{look}</button>
          : <Link to={paths.post(post.id)} {...face} draggable={false} onClick={press(there && ((e) => { e.preventDefault(); there(); }))}>{look}</Link>}
      <button type="button" tabIndex={-1} className={s.tick} aria-label={t('multimedia.select')} {...choose} onPointerDown={(e) => { e.stopPropagation(); pick.onPointerDown(e); }}><Tick state={picked ? 'on' : 'off'} size={18} /></button>
      {!selecting && <Star id={id} tabIndex={-1} className={s.star} onClick={(e) => { e.stopPropagation(); on.take([id]); }} />}
      {media && (selecting ? <button type="button" tabIndex={-1} className={s.go} aria-label={t('multimedia.view')} title={t('multimedia.view')} onPointerDown={(e) => e.stopPropagation()} onClick={() => on.view(id)}><Icon name="expand" size={15} /></button>
        : <Link to={paths.post(post.id)} tabIndex={-1} className={s.go} aria-label={t('multimedia.openPost')} title={`${t('multimedia.openPost')}: ${post.title}`} draggable={false}><Icon name="arrow-up-right" size={16} /></Link>)}
      {titled && <Caption item={item} name={name} hit={hit} />}
    </div>
  );
}

/** What it is called and who it is by; of something that was searched for, where the words are in it. */
function Caption({ item, name, hit }) {
  const own = item.type === 'file' && !item.kind;          // called by its own name
  const [file] = hit?.files ?? [], [note] = hit?.notes ?? [];
  const titleRanges = own ? null : hit?.titleRanges?.filter(([, end]) => end <= name.length);
  const found = file ? { icon: FILE_ICON[file.kind] ?? 'file', ...file.snippet }
    : note ? { icon: 'note', ...note.snippet } : hit?.snippet ? { icon: 'text', ...hit.snippet }
      : hit?.titleRanges && !titleRanges?.length ? { icon: 'text', ...hit.caption } : null;
  return (
    <span className={s.caption} title={own ? `${name}\n${item.post.title} · ${item.author.name}` : `${name}\n${item.author.name}`}>
      <b><Marked text={name} ranges={titleRanges} /></b>
      {found ? <span className={s.found}><Icon name={found.icon} size={13} /><span><Marked text={found.text} ranges={found.ranges} /></span></span>
        : <span><Avatar src={item.author.avatar} name={item.author.name} size={16} /><span><Marked text={item.author.name} ranges={hit?.authorRanges} /></span><DatabaseMark id={item.author.databaseId} size={12} /></span>}
    </span>
  );
}
