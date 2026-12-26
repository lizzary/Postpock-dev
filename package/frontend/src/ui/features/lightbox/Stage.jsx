import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useT } from '../../../i18n/index.jsx';
import { useDownload } from '../../lib/useDownload.js';
import { useNarrow } from '../../lib/useNarrow.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button } from '../../components/controls.jsx';
import { Marks } from './Marks.jsx';
import { NoteLayer } from './NoteLayer.jsx';
import { Playable } from './Playable.jsx';
import { useZoom } from './useZoom.js';
import { ZoomControl } from './ZoomControl.jsx';
import s from './Stage.module.css';

const SQUARE = { width: 1, height: 1 }, WIDE = { width: 1280, height: 720 };
const SWIPE = 56;                // px a finger has to go for the next picture, or down to close

/**
 * Where a file is shown: as large as there is room, larger with the wheel, two fingers or a double click, and moved
 * with the pointer then. The one before stays until the next can be seen.
 * marks: show the notes on the picture · begin: play what can be played · onNoting(on), onSave(notes)
 */
export function Stage({ id, way, get, frame, zoomRef, player, time, begin, noting, hot, marks, slides, onShown, onClose, onTurn, onNoting, onSave }) {
  const narrow = useNarrow();
  const item = get(id);
  const [sizes, setSizes] = useState({});                 // of pictures the library does not know the size of
  const known = item?.width && item.height ? item : sizes[id];
  const size = item?.kind === 'audio' ? SQUARE : known ?? (item?.kind === 'video' ? WIDE : SQUARE);
  const still = item?.kind === 'image';
  const zoom = useZoom({ size: item?.kind === 'audio' ? { width: 400, height: 400 } : size, margin: narrow ? 0 : 22, loose: noting && still });
  const { stage, room, rect, z, x, y, moved, held, setHeld, zoomAt, pan, reset } = zoom;
  const [failed, setFailed] = useState(null);             // the id of a file that cannot be shown or played
  const broken = failed === id;
  zoomRef.current = item && item.kind !== 'audio' && !broken ? zoom : null;

  // ---------------------------------------------------------------- one file after the other
  const [before, setBefore] = useState(null);             // { id, item, rect }: the one that is left, until the next is there
  const [seen, setSeen] = useState(null);                 // the last one that could be seen
  const last = useRef(null);
  if (last.current && last.current.id !== id && before?.for !== id) setBefore({ ...last.current, for: id });
  useEffect(() => { if (item && rect) last.current = { id, item, rect }; });
  useLayoutEffect(reset, [id, reset]);
  useLayoutEffect(() => { if (item && room) onShown(); }, [item, room, onShown]);
  const { shown } = slides;
  const ready = useCallback((natural) => {
    if (natural) setSizes((cur) => ({ ...cur, [id]: natural }));
    setSeen(id);
    if (still) shown(id);                                  // the others say themselves when they are over
  }, [id, still, shown]);
  const fail = useCallback(() => { setFailed(id); setSeen(id); shown(id); }, [id, shown]);
  useEffect(() => { if (seen !== id || !before) return undefined; const timer = setTimeout(() => setBefore(null), 240); return () => clearTimeout(timer); }, [seen, id, before]);

  // ---------------------------------------------------------------- wheel, pointer, fingers
  useEffect(() => {
    const el = stage.current;
    const onWheel = (e) => {
      if (!zoomRef.current || e.target.closest('[data-scrolls]')) return;
      e.preventDefault();                                  // with Ctrl the browser would zoom the page
      const step = e.deltaMode === 1 ? e.deltaY * 24 : e.deltaY;
      zoomRef.current.zoomAt(Math.exp(-Math.max(-240, Math.min(240, step)) * (e.ctrlKey ? 0.008 : 0.0017)), e.clientX, e.clientY);
    };
    el.addEventListener('wheel', onWheel, { passive: false });
    return () => el.removeEventListener('wheel', onWheel);
  }, [stage, zoomRef]);
  const fingers = useRef(new Map()), press = useRef(null);
  const [drift, setDrift] = useState(null);               // how far a finger has pulled the picture: { x, y }
  const spread = () => { const [a, b] = [...fingers.current.values()]; return { far: Math.hypot(a.x - b.x, a.y - b.y), x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 }; };
  const onPointerDown = (e) => {
    // while notes are made the left button draws; the right one, or two fingers, move the picture
    if (e.target.closest('button, input, textarea, a, [data-own]') || (e.pointerType === 'mouse' && e.button !== (noting && still ? 2 : 0))) return;
    fingers.current.set(e.pointerId, { x: e.clientX, y: e.clientY });
    if (noting && still && e.pointerType !== 'mouse' && fingers.current.size < 2) return;
    e.currentTarget.setPointerCapture(e.pointerId);
    press.current = { x: e.clientX, y: e.clientY, moved: false, target: e.target, two: fingers.current.size > 1 ? spread() : null };
    if (moved || fingers.current.size > 1) setHeld(true);
  };
  const onPointerMove = (e) => {
    const from = fingers.current.get(e.pointerId), p = press.current;
    if (!from || !p) return;
    fingers.current.set(e.pointerId, { x: e.clientX, y: e.clientY });
    if (Math.hypot(e.clientX - p.x, e.clientY - p.y) > 5) p.moved = true;
    if (fingers.current.size > 1) { const now = spread(); if (p.two && zoomRef.current) { zoomAt(now.far / p.two.far, now.x, now.y); pan(now.x - p.two.x, now.y - p.two.y); } p.two = now; return; }
    if (p.two) return;
    if (moved) pan(e.clientX - from.x, e.clientY - from.y);
    else if (e.pointerType !== 'mouse' && p.moved && !noting) setDrift({ x: e.clientX - p.x, y: Math.max(0, e.clientY - p.y) });
  };
  const onPointerUp = (e) => {
    const p = press.current;
    fingers.current.delete(e.pointerId);
    if (fingers.current.size) return;
    press.current = null;
    setHeld(false);
    setDrift(null);
    if (!p || e.type === 'pointercancel' || p.two || noting) return;
    if (drift && !moved) {
      const across = Math.abs(drift.x) > drift.y;
      if (across && Math.abs(drift.x) > SWIPE) onTurn(drift.x < 0 ? 1 : -1); else if (!across && drift.y > SWIPE * 1.6) onClose();
      return;
    }
    if (p.moved) return;
    // a press beside the picture leaves it
    if (!p.target.closest('[data-frame]')) onClose(); else if (!still && item?.kind === 'video') player.current?.toggle();
  };
  const onDoubleClick = (e) => { if (noting || !still || !e.target.closest('[data-frame]')) return; if (moved) reset(); else zoomAt(2.5, e.clientX, e.clientY); };

  const pulled = drift && !moved ? drift : null;
  const box = zoom.frame && room ? { width: zoom.frame.w, height: zoom.frame.h, marginLeft: -zoom.frame.w / 2, marginTop: -zoom.frame.h / 2, transform: `translate(${x + (pulled?.x ?? 0)}px, ${y + (pulled?.y ?? 0)}px) scale(${z})` } : { visibility: 'hidden' };
  const looks = { 'data-way': way, 'data-first': !way || undefined, 'data-seen': seen === id };
  return (
    <div ref={stage} className={s.stage} data-moved={moved} data-held={held} data-kind={item?.kind} data-drawing={noting && still}
      onPointerDown={onPointerDown} onPointerMove={onPointerMove} onPointerUp={onPointerUp} onPointerCancel={onPointerUp} onDoubleClick={onDoubleClick} onContextMenu={(e) => { if (noting) e.preventDefault(); }}>
      {before && before.for === id && (
        <div className={s.before} data-gone={seen === id} style={{ left: before.rect.left, top: before.rect.top, width: before.rect.w, height: before.rect.h }} aria-hidden="true"><img src={before.item.kind === 'image' ? before.item.url : before.item.preview ?? undefined} alt="" draggable={false} /></div>
      )}
      {item && broken && <div ref={frame} className={s.frame} data-frame="" style={box} {...looks}><Broken item={item} /></div>}
      {still && !broken && (
        <div ref={frame} key={id} className={s.frame} data-frame="" style={box} {...looks}>
          <Still item={item} sized={!!item.width} onReady={ready} onBroken={fail} />
          {marks && !noting && item.notes.length > 0 && rect && <Marks notes={item.notes} size={size} share={zoom.share} hot={hot} />}
        </div>
      )}
      {item && !still && !broken && room && <Playable key={id} item={item} frame={frame} box={box} looks={looks} player={player} begin={begin} time={time} slides={slides} noting={noting} onNoting={onNoting} onSave={onSave} onReady={ready} onBroken={fail} />}
      {still && noting && rect && <NoteLayer key={`notes-${id}`} item={item} size={size} rect={rect} room={room} onSave={onSave} onDone={() => onNoting(false)} />}
      {zoomRef.current && <ZoomControl zoom={zoom} />}
    </div>
  );
}

/** A picture; the small one holds its place while it is being read. */
function Still({ item, sized, onReady, onBroken }) {
  const [reading, setReading] = useState(true);
  const img = useRef(null);
  const told = useRef(false);
  const there = () => {
    if (told.current || !img.current?.naturalWidth) return;
    told.current = true;
    setReading(false);
    onReady(sized ? null : { width: img.current.naturalWidth, height: img.current.naturalHeight });
  };
  useLayoutEffect(() => { if (img.current?.complete) there(); }); // from the cache it is there at once
  return (
    <>
      {reading && item.preview && item.preview !== item.url && <img src={item.preview} alt="" className={s.small} draggable={false} />}
      <img ref={img} src={item.url} alt={item.alt ?? ''} draggable={false} onLoad={there} onError={onBroken} />
    </>
  );
}

/** A file that is there, but in a form the browser cannot deal with. */
function Broken({ item }) {
  const t = useT();
  const download = useDownload();
  return (
    <div className={s.broken}>
      <Icon name={item.kind} size={34} /><p>{t('lightbox.broken')}</p>
      <Button tone="art" icon="download" onClick={() => download(item.id)}>{t('common.download')}</Button>
    </div>
  );
}
