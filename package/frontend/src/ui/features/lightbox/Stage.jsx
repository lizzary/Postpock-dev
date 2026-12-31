import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useT } from '../../../i18n/index.jsx';
import { useDownload } from '../../lib/useDownload.js';
import { isTouch, useSmall } from '../../lib/useNarrow.js';
import { resolveArt } from '../../art/banners/banners.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button } from '../../components/controls.jsx';
import { fitWith } from './boxes.js';
import { Labels } from './Labels.jsx';
import { Marks } from './Marks.jsx';
import { NoteLayer } from './NoteLayer.jsx';
import { Playable } from './Playable.jsx';
import { Record } from './Record.jsx';
import { fitIn, useZoom } from './useZoom.js';
import { ZoomControl } from './ZoomControl.jsx';
import s from './Stage.module.css';

const SQUARE = { width: 1, height: 1 }, WIDE = { width: 1280, height: 720 }, SLEEVE = { width: 400, height: 400 };
const GAP = 18;                  // px between a picture and the next one while a finger pulls them along
const FAR = 0.28, AWAY = 92, UP = 40;  // how far it has to: a share of the width for the next one, px down to close, px up for the details
const FLICK = 0.4;               // px/ms: thrown, it need not go that far
const SETTLE = 280;              // ms until what was let go has come to rest (see the style sheet)
const TWICE = 260;               // ms in which a second tap follows the first

/**
 * Where a file is shown: as large as there is room, larger with the wheel, two fingers or a double click, and moved
 * with the pointer then. The one before stays until the next can be seen. A finger pulls the next one along with it, down
 * to leave and up for the details.
 * beside: the ids before and after this one · slid: a finger has brought it here · marks: show the notes on the picture,
 * hot: the id of the one that is pointed at, onHot(id) · begin: play what can be played · start: the id of the note that is
 * written on first · onTurn(±1, slid) · onTap: a finger has touched it · onUp: it has gone up · onDown: it has gone down,
 * where that is not to close · onPull(on): the picture is pulled down · onPaused: a video or a recording has stopped ·
 * onNote(note): one is to be written on · onNoting(on), onSave(notes)
 */
export function Stage({ id, beside, way, slid, get, frame, zoomRef, player, time, begin, noting, start, hot, marks, slides, onShown, onClose, onTurn, onTap, onUp, onDown, onPull, onPaused, onHot, onNote, onNoting, onSave }) {
  const small = useSmall(), margin = small ? 0 : 22;
  const item = get(id);
  const [sizes, setSizes] = useState({});                 // of pictures the library does not know the size of
  const sizeOf = (f) => (f?.kind === 'audio' ? SLEEVE : f?.width && f.height ? f : sizes[f?.id] ?? (f?.kind === 'video' ? WIDE : SQUARE));
  const size = sizeOf(item), still = item?.kind === 'image';
  // On a phone there is no room for text boxes. What they say is right under the picture, in the details.
  const boxed = (f) => !small && f?.kind === 'image' && f.notes.some((n) => n.text);
  const lay = (f) => (within) => (boxed(f) ? fitWith(f.notes, sizeOf(f), within, margin) : fitIn(sizeOf(f), within, margin));
  const zoom = useZoom({ lay: lay(item), loose: noting && still });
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
  /**
   * Moves what is shown without drawing it anew: the frames read it from the lightbox. Across, what is next to it comes along
   * (--along); down, the room around it fades (--away).
   */
  const shift = useCallback((dx, dy) => {
    const { style } = stage.current.parentElement;
    for (const [name, value] of [['--dx', dx && `${dx}px`], ['--dy', dy && `${dy}px`], ['--along', !dy && dx && `${dx}px`], ['--away', Math.min(1, Math.max(0, dy / 460))]]) if (value) style.setProperty(name, value); else style.removeProperty(name);
  }, [stage]);
  const coming = useRef(null);                            // { timer, arrive }: the next one, while it is on its way
  useLayoutEffect(() => { reset(); shift(0, 0); return () => { clearTimeout(coming.current?.timer); coming.current = null; }; }, [id, reset, shift]);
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
  const [touched, setTouched] = useState(isTouch);        // there are fingers: then what is next is there to come along
  const tapped = useRef(null);                            // { x, y, timer }: a tap that a second one may follow
  useEffect(() => () => clearTimeout(tapped.current?.timer), []);
  const nextTo = (d) => get(beside[d < 0 ? 0 : 1]);
  const placeOf = (f) => { const { w, h } = lay(f)(room); return { w, h, left: (room.w - w) / 2, top: (room.h - h) / 2 }; };
  const slide = (d) => {
    const next = nextTo(d), arrive = () => { setBefore({ id: next.id, item: next, rect: placeOf(next), for: next.id }); onTurn(d, true); };
    shift(-d * (room.w + GAP), 0);
    coming.current = { arrive, timer: setTimeout(arrive, SETTLE) };
  };
  const tap = ({ clientX, clientY }) => {
    const first = tapped.current;
    if (!still) { onTap(); return; }
    clearTimeout(first?.timer);
    tapped.current = null;
    // two of them enlarge a picture, so a single one waits for the second
    if (first && Math.hypot(clientX - first.x, clientY - first.y) < 48) { if (moved) reset(); else if (zoomRef.current) zoomAt(2.5, clientX, clientY); } else tapped.current = { x: clientX, y: clientY, timer: setTimeout(() => { tapped.current = null; onTap(); }, TWICE) };
  };
  const spread = () => { const [a, b] = [...fingers.current.values()]; return { far: Math.hypot(a.x - b.x, a.y - b.y), x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 }; };
  const onPointerDown = (e) => {
    // while notes are made the left button draws; the right one, or two fingers, move the picture
    if (e.target.closest('button, input, textarea, a, [data-own]') || (e.pointerType === 'mouse' && e.button !== (noting && still ? 2 : 0))) return;
    coming.current?.arrive();
    if (e.pointerType === 'touch') setTouched(true);
    fingers.current.set(e.pointerId, { x: e.clientX, y: e.clientY });
    if (noting && still && e.pointerType !== 'mouse' && fingers.current.size < 2) return;
    e.currentTarget.setPointerCapture(e.pointerId);
    press.current = { x: e.clientX, y: e.clientY, at: e.timeStamp, vx: 0, vy: 0, moved: false, way: null, target: e.target, two: fingers.current.size > 1 ? spread() : null, pinched: fingers.current.size > 1 };
    if (press.current.pinched) shift(0, 0);
    if (moved || fingers.current.size > 1) setHeld(true);
  };
  const onPointerMove = (e) => {
    const from = fingers.current.get(e.pointerId), p = press.current;
    if (!from || !p) return;
    fingers.current.set(e.pointerId, { x: e.clientX, y: e.clientY });
    const finger = e.pointerType !== 'mouse', dx = e.clientX - p.x, dy = e.clientY - p.y, passed = e.timeStamp - p.at;
    if (Math.hypot(dx, dy) > (finger ? 8 : 5)) p.moved = true;
    if (fingers.current.size > 1) { const now = spread(); if (p.two && zoomRef.current) { zoomAt(now.far / p.two.far, now.x, now.y); pan(now.x - p.two.x, now.y - p.two.y); } p.two = now; return; }
    if (passed > 0) { p.vx = 0.7 * ((e.clientX - from.x) / passed) + 0.3 * p.vx; p.vy = 0.7 * ((e.clientY - from.y) / passed) + 0.3 * p.vy; p.at = e.timeStamp; }
    if (moved) { pan(e.clientX - from.x, e.clientY - from.y); return; }
    if (!finger || !p.moved || p.pinched || noting) return;
    if (!p.way) { p.way = Math.abs(dx) > Math.abs(dy) ? 'across' : 'down'; setHeld(true); if (p.way === 'down' && dy > 0) onPull(true); }
    // where there is nothing more it only gives a little
    if (p.way === 'across') shift(nextTo(-dx) ? dx : dx / 3, 0); else shift(dy > 0 ? dx : 0, dy > 0 ? dy : dy / 3);
  };
  const onPointerUp = (e) => {
    const p = press.current, finger = e.pointerType !== 'mouse', broken = e.type === 'pointercancel';
    fingers.current.delete(e.pointerId);
    if (fingers.current.size) { if (p) p.two = null; return; }          // one of two is lifted: the other goes on moving the picture
    press.current = null;
    setHeld(false);
    if (!p) return;
    const { vx, vy } = e.timeStamp - p.at < 80 ? p : { vx: 0, vy: 0 };   // held still before it was lifted, it is not thrown
    if (p.way) {
      const dx = e.clientX - p.x, dy = e.clientY - p.y, d = dx < 0 ? 1 : -1;
      if (!broken && p.way === 'across' && nextTo(d) && (Math.abs(dx) > room.w * FAR || -d * vx > FLICK)) { slide(d); return; }
      const down = !broken && p.way === 'down', away = down && (dy > AWAY || (dy > 16 && vy > FLICK));
      if (away && !onDown) { onClose(); return; }
      shift(0, 0);
      if (p.way === 'down') setTimeout(() => onPull(false), SETTLE);
      if (away) onDown(); else if (down && (dy < -UP || vy < -FLICK)) onUp();
      return;
    }
    if (finger && moved && p.moved && !broken) { pan(vx * 170, vy * 170); return; }      // it glides on a little
    if (broken || p.pinched || p.moved || noting) return;
    if (finger && isTouch()) { tap(e); return; }
    // a press beside the picture leaves it
    if (!p.target.closest('[data-frame]')) onClose(); else if (!still && item?.kind === 'video') player.current?.toggle();
  };
  const onDoubleClick = (e) => { if (noting || !still || isTouch() || !e.target.closest('[data-frame]')) return; if (moved) reset(); else zoomAt(2.5, e.clientX, e.clientY); };

  const box = zoom.frame && room ? { width: zoom.frame.w, height: zoom.frame.h, marginLeft: -zoom.frame.w / 2, marginTop: -zoom.frame.h / 2, transform: `translate(calc(${x}px + var(--dx, 0px)), calc(${y}px + var(--dy, 0px))) scale(calc(${z} * (1 - 0.45 * var(--away, 0))))` } : { visibility: 'hidden' };
  const looks = { 'data-way': way, 'data-first': !way || undefined, 'data-seen': seen === id, 'data-slid': slid || undefined };
  return (
    <div ref={stage} className={s.stage} data-moved={moved} data-held={held} data-kind={item?.kind} data-drawing={noting && still}
      onPointerDown={onPointerDown} onPointerMove={onPointerMove} onPointerUp={onPointerUp} onPointerCancel={onPointerUp} onDoubleClick={onDoubleClick} onContextMenu={(e) => { if (noting) e.preventDefault(); }}>
      {before && before.for === id && (
        <div className={s.before} data-gone={seen === id} data-kind={before.item.kind} style={{ left: before.rect.left, top: before.rect.top, width: before.rect.w, height: before.rect.h }} aria-hidden="true"><Likeness item={before.item} /></div>
      )}
      {touched && room && !noting && [-1, 1].map((d) => {
        const next = nextTo(d), at = next && placeOf(next);
        return next && <div key={next.id} className={s.side} data-kind={next.kind} style={{ left: at.left + d * (room.w + GAP), top: at.top, width: at.w, height: at.h }} aria-hidden="true"><Likeness item={next} /></div>;
      })}
      {item && broken && <div ref={frame} className={s.frame} data-frame="" style={box} {...looks}><Broken item={item} /></div>}
      {still && !broken && (
        <div ref={frame} key={id} className={s.frame} data-frame="" style={box} {...looks}>
          <Still item={item} sized={!!item.width} onReady={ready} onBroken={fail} />
          {marks && !noting && item.notes.length > 0 && rect && <Marks notes={item.notes} size={size} share={zoom.share} hot={hot} />}
          {marks && !noting && boxed(item) && rect && <Labels notes={item.notes} frame={zoom.frame} z={z} hot={hot} onHot={onHot} onNote={onNote} />}
        </div>
      )}
      {item && !still && !broken && room && <Playable key={id} item={item} frame={frame} box={box} looks={looks} player={player} begin={begin} time={time} slides={slides} noting={noting} onPaused={onPaused} onNoting={onNoting} onSave={onSave} onReady={ready} onBroken={fail} />}
      {still && noting && rect && <NoteLayer key={`notes-${id}`} item={item} size={size} rect={rect} room={room} start={start} onSave={onSave} onDone={() => onNoting(false)} />}
      {zoomRef.current && <ZoomControl zoom={zoom} />}
    </div>
  );
}

/** How a file looks while it is only passing. */
function Likeness({ item }) {
  if (item.kind === 'audio') return <Record cover={item.preview} />;
  const small = resolveArt(item.preview) ?? undefined;
  return <><img src={small} alt="" draggable={false} />{item.kind === 'image' && <img src={item.url} alt="" draggable={false} />}</>;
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
