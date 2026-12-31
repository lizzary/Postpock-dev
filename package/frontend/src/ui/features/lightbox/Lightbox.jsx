import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { favoriteActions, mediaActions, useMediaItems } from '../../../bridge/index.js';
import { navigate, paths } from '../../../app/router.jsx';
import { useT } from '../../../i18n/index.jsx';
import { about } from '../../lib/about.js';
import { useFormat } from '../../lib/format.js';
import { habit } from '../../lib/habit.js';
import { bringKeyboard } from '../../lib/keyboard.js';
import { useDownload } from '../../lib/useDownload.js';
import { isNarrow, isTouch, useNarrow, useSmall } from '../../lib/useNarrow.js';
import { Icon } from '../../icons/Icon.jsx';
import { IconButton } from '../../components/controls.jsx';
import { Spinner, toast } from '../../components/feedback.jsx';
import { Avatar } from '../../components/media.jsx';
import { Portal, useEscape, useFocusTrap, usePresence, useScrollLock, useWholeWindow } from '../../components/overlay.jsx';
import { StarButton } from '../favorites/Star.jsx';
import { lightUp } from '../favorites/toss.js';
import { Details } from './Details.jsx';
import { RETURN, flyIn, flyOut, placeOnPage, raise } from './flight.js';
import { Glow } from './Glow.jsx';
import { MoreMenu } from './MoreMenu.jsx';
import { Countdown, SlideshowButton, useSlideshow } from './Slideshow.jsx';
import { Stage } from './Stage.jsx';
import { Strip } from './Strip.jsx';
import s from './Lightbox.module.css';

const REST = 2800;               // ms without a movement after which only the picture is left
const AROUND = 3;                // files on both sides that are read ahead
const detailsHabit = habit('lightboxDetails', false), stripHabit = habit('lightboxStrip', true);
const NOTHING = [];

/**
 * One file at a time, as large as the window allows, out of a list: everything on the wall of the multimedia page, or
 * what is in a post. ids: the list, starts: where in it another post begins · at: which one to open · time: for a video
 * or a recording, where to go on · moments: where in them something was found, { [id]: { at, frame } }: they begin there,
 * and are shown by that picture until then · noted: the first one is shown for a note at its moment · play: start the
 * slideshow · onMove(id): another file is shown · onAlike(file): look for others like it; without it the multimedia page is
 * opened for that
 */
export default function Lightbox({ open, onClose, nonce, ids = NOTHING, starts = NOTHING, at = 0, time = 0, moments, noted = false, play = false, onMove, onAlike }) {
  const { mounted, state } = usePresence(open, RETURN);
  useScrollLock(mounted);
  const whole = useWholeWindow(mounted);
  if (!mounted || !whole) return null;
  return <Open key={nonce} {...{ open, state, onClose, ids, starts, at, time, moments, noted, play, onMove, onAlike }} />;
}

function Open({ open, state, onClose, ids, starts, at, time, moments, noted, play, onMove, onAlike }) {
  const t = useT();
  const fmt = useFormat();
  const download = useDownload();
  const root = useRef(null), frame = useRef(null), player = useRef(null);
  const [{ i, way, slid }, setAt] = useState({ i: at, way: 0 }); // the file, the direction it was reached in, and whether a finger brought it
  const id = ids[i];
  const near = useMemo(() => ids.slice(Math.max(0, i - AROUND), i + AROUND + 1), [ids, i]);
  const read = useMediaItems(near), framed = useRef(new WeakMap());
  const get = useCallback((x) => {
    const file = read(x), frame = moments?.[x]?.frame;
    if (!file || !frame) return file;
    if (!framed.current.has(file)) framed.current.set(file, { ...file, preview: frame });
    return framed.current.get(file);
  }, [read, moments]);
  const item = get(id), moment = moments?.[id];
  const narrow = useNarrow(), small = useSmall(), [touch] = useState(isTouch);
  // on a phone the details take half of the screen: there they are only open when they are asked for
  const [details, setDetails] = useState(() => !isNarrow() && (noted || detailsHabit.get())), [strip, setStrip] = useState(stripHabit.get);
  const [noting, setNoting] = useState(false), [first, setFirst] = useState(null);   // the id of the note that is written on first
  const [hot, setHot] = useState(null);                          // the note that is pointed at in the details
  const zoom = useRef(null);
  useFocusTrap(root, open);
  const [pressed] = useState(() => document.activeElement?.closest('[data-media]'));     // a file can be in several places on the page
  const last = useRef(id);
  last.current = id;
  // the keys go on where the lightbox was left, not where it was opened
  useEffect(() => () => { const place = placeOnPage(last.current, pressed); (place?.matches('button') ? place : place?.querySelector('[data-face], button'))?.focus({ preventScroll: true }); }, [pressed]);
  useLayoutEffect(() => {
    if (!open) return undefined;
    document.documentElement.dataset.dark = '';
    return () => { delete document.documentElement.dataset.dark; };
  }, [open]);

  // ---------------------------------------------------------------- turning over
  const go = useCallback((to, wrap, slid) => setAt((cur) => {
    const next = wrap && to >= ids.length ? 0 : Math.min(ids.length - 1, Math.max(0, to));
    return next === cur.i ? cur : { i: next, way: Math.sign(next - cur.i), slid };
  }), [ids.length]);
  const slides = useSlideshow({ start: play, id, onNext: () => go(i + 1, true) });
  useEffect(() => { if (item === null) slides.shown(id); }, [item, id, slides.shown]);      // a slideshow does not wait for what is gone
  // the picture on both sides is there before it is asked for
  useEffect(() => { for (const f of [get(ids[i + 1]), get(ids[i - 1])]) if (f?.kind === 'image') new Image().src = f.url; }, [i, ids, get]);
  const tell = useRef(onMove);
  tell.current = onMove;
  useEffect(() => {
    if (!way) return undefined;                                  // still the one that was pressed
    const timer = setTimeout(() => tell.current?.(id), 160);
    return () => clearTimeout(timer);
  }, [id, way]);
  useEffect(() => { setNoting(false); setHot(null); }, [id]);

  // ---------------------------------------------------------------- opening and closing
  const flown = useRef(false);
  const arrived = useCallback(() => { if (flown.current) return; flown.current = true; flyIn(frame.current, id, pressed); }, [id, pressed]);
  const close = useCallback(() => {
    if (document.fullscreenElement) document.exitFullscreen().catch(() => {});
    onClose();
  }, [onClose]);
  const drop = useRef(null);
  const onPull = (on) => { drop.current?.(); drop.current = on ? raise(id, pressed) : null; };
  useLayoutEffect(() => { if (state === 'exit') { if (way) tell.current?.(id); onPull(false); flyOut(frame.current, id, pressed); } }, [state]); // eslint-disable-line react-hooks/exhaustive-deps
  useEscape(open, close);
  const toPost = () => { const to = paths.post(item.post.id); if (location.hash.slice(1) === to) close(); else navigate(to); };
  // the page behind goes elsewhere (back, or a link in here): there is nothing to come back to
  useEffect(() => { window.addEventListener('hashchange', onClose); return () => window.removeEventListener('hashchange', onClose); }, [onClose]);

  // ---------------------------------------------------------------- what is around the picture withdraws
  // For a finger it goes and comes back with a tap, and goes by itself only while something is running
  const [idle, setIdle] = useState(false);
  const busy = noting || details || !open;                       // something else than the picture is being looked at
  const timer = useRef(0), runs = useRef(false);
  runs.current = slides.playing;
  const wake = useCallback(() => {
    if (!touch) setIdle(false);
    clearTimeout(timer.current);
    timer.current = setTimeout(() => { if (!touch || runs.current || player.current?.playing()) setIdle(true); }, REST);
  }, [touch]);
  const onTap = () => { if (details) toggleDetails(); else setIdle((away) => !away); };
  const comeBack = () => { if (touch) setIdle(false); };
  useEffect(() => { wake(); return () => clearTimeout(timer.current); }, [wake, id]);
  const [full, setFull] = useState(false);
  useEffect(() => { const on = () => setFull(!!document.fullscreenElement); document.addEventListener('fullscreenchange', on); return () => document.removeEventListener('fullscreenchange', on); }, []);
  const toggleFull = () => { if (document.fullscreenElement) document.exitFullscreen(); else document.documentElement.requestFullscreen?.().catch(() => {}); };

  // ---------------------------------------------------------------- notes
  const timed = item && item.kind !== 'image';
  const startNoting = (note) => { slides.stop(); if (timed) { player.current?.pause(); bringKeyboard(); } setFirst(note?.id ?? null); setHot(null); setNoting(true); };
  // opened for a note, they say nothing about how somebody likes them
  const toggleDetails = () => { if (!narrow && !(noted && !way)) detailsHabit.set(!details); setDetails(!details); setHot(null); };
  const several = ids.length > 1;
  const toggleStrip = () => { if (!several) return; stripHabit.set(!strip); setStrip(!strip); };
  const keep = () => {
    if (!item) return;
    const on = !favoriteActions.is(id), star = root.current.querySelector('[data-star]');
    favoriteActions.set([id], on);
    if (on && star) lightUp(star);
  };
  const save = async (notes, { quiet } = {}) => {
    try {
      const kept = await mediaActions.saveNotes(id, notes);
      if (!kept) toast(t('lightbox.gone'), { tone: 'warn' }); else if (!quiet) toast(t('notes.saved'), { tone: 'ok', icon: 'note' });
    } catch { /* the request already reported the error */ }
  };

  // ---------------------------------------------------------------- keys
  const keys = {
    ArrowRight: () => go(i + 1), ArrowDown: () => go(i + 1), ArrowLeft: () => go(i - 1), ArrowUp: () => go(i - 1), Home: () => go(0), End: () => go(ids.length - 1),
    ' ': () => { if (timed && !slides.on) player.current?.toggle(); else slides.toggle(); },
    '+': () => zoom.current?.zoomAt(1.3), '=': () => zoom.current?.zoomAt(1.3), '-': () => zoom.current?.zoomAt(1 / 1.3), 0: () => zoom.current?.reset(),
    i: toggleDetails, s: keep, t: toggleStrip, n: () => startNoting(), f: toggleFull, m: () => player.current?.toggleMute(),
  };
  const onKey = (e) => {
    const { target } = e;
    if (!root.current?.contains(target) && target !== document.body) return;       // a menu over it, or a window
    wake();
    if (e.defaultPrevented || noting || e.ctrlKey || e.metaKey || e.altKey || target.matches('input, textarea, [role="slider"]')) return;
    // with Shift the arrows move within a video or a recording
    if (e.shiftKey && timed && (e.key === 'ArrowLeft' || e.key === 'ArrowRight')) { e.preventDefault(); player.current?.skip(e.key === 'ArrowRight' ? 5 : -5); return; }
    const act = keys[e.key.length === 1 ? e.key.toLowerCase() : e.key];
    if (!act || (e.key === ' ' && target.closest('button, a') && target.matches(':focus-visible'))) return;
    e.preventDefault();
    act();
  };
  const latestKey = useRef(onKey);
  latestKey.current = onKey;
  useEffect(() => {
    if (!open) return undefined;
    const on = (e) => latestKey.current(e);
    window.addEventListener('keydown', on);
    return () => window.removeEventListener('keydown', on);
  }, [open]);
  // what was written in is gone, and the focus with it
  useEffect(() => { if (!noting && document.activeElement === document.body) root.current.focus({ preventScroll: true }); }, [noting]);
  // a press on a button or on the time line leaves the keys to the lightbox
  const keepKeys = (e) => { if (e.target.closest('button, [role="slider"]') && !e.target.closest('[data-own-focus]')) e.preventDefault(); };

  const title = item ? `${item.post.title} · ${item.name}.${item.ext}` : t('common.loading');
  const lit = item?.notes.some((n) => n.id === hot) ? hot : null;                       // a new note has another id once it is saved
  const drawing = noting && !timed;
  const counter = <span className={`${s.counter} num`} aria-live="polite">{fmt.number(i + 1)}<span> / {fmt.number(ids.length)}</span></span>;
  const from = item && (
    <button type="button" className={s.from} onClick={toPost} title={t('lightbox.toPost')}>
      <Avatar src={item.author.avatar} name={item.author.name} size={narrow ? 34 : 24} />
      <span className={s.names}><b>{item.post.title}</b><span>{item.author.name}</span></span>
      <Icon name="arrow-up-right" size={15} />
    </button>
  );
  const tools = (
    <>
      <StarButton id={id} keys="S" tone="art" disabled={!item} />
      <SlideshowButton slides={slides} disabled={!several} />
      <IconButton icon="note" tone="art" label={`${t('notes.add')} (N)`} badge={item?.notes.length} active={noting || undefined} disabled={!item} onClick={() => (noting ? setNoting(false) : startNoting())} />
      <IconButton icon="download" tone="art" className={slides.on ? s.wide : undefined} label={t('common.download')} disabled={!item} onClick={() => download(id)} />
      {several && !small && <IconButton icon={strip ? 'strip' : 'strip-off'} tone="art" label={`${t(strip ? 'lightbox.hideStrip' : 'lightbox.showStrip')} (T)`} onClick={toggleStrip} />}
      <IconButton icon="info" tone="art" label={`${t('lightbox.details')} (I)`} active={details || undefined} disabled={!item} onClick={toggleDetails} />
      {item && <MoreMenu item={item} strip={several ? { on: strip, toggle: toggleStrip } : null} full={{ on: full, toggle: toggleFull }} onPost={toPost} onAlike={onAlike} onClose={close} />}
      <IconButton icon={full ? 'shrink' : 'expand'} tone="art" className={s.wide} label={`${t(full ? 'lightbox.leaveFullscreen' : 'lightbox.fullscreen')} (F)`} onClick={toggleFull} />
    </>
  );
  /** What the right button is for while a picture is written on is up to the stage. */
  const menu = about(() => item && {
    type: 'file', here: true, at: onAlike && 'multimedia', file: item, post: item.post, author: item.author, toPost, leave: close, search: onAlike,
    also: [[
      { icon: 'note', label: t('notes.add'), keys: 'N', onClick: () => startNoting() }, { icon: 'info', label: t('lightbox.details'), keys: 'I', onClick: toggleDetails },
      several && { icon: 'slides', label: t('lightbox.slideshow'), onClick: slides.start }, zoom.current?.moved && { icon: 'fit', label: t('lightbox.fit'), keys: '0', onClick: () => zoom.current?.reset() },
    ]],
  });
  const leave = <IconButton icon="close" tone="art" label={`${t('lightbox.close')} (Esc)`} onClick={close} />;
  const others = several && <Strip ids={ids} starts={starts} i={i} moments={moments} hidden={!strip} onPick={go} />;
  return (
    <Portal>
      <div ref={root} className={s.lightbox} data-night="" data-state={state} data-idle={idle && !busy && !slides.asking} data-details={details && !noting} data-strip={several && strip} data-slides={slides.on} data-noting={drawing} role="dialog" aria-modal="true" aria-label={title} tabIndex={-1}
        onPointerMove={wake} onPointerDown={wake} onMouseDown={keepKeys} {...menu}>
        <Glow src={item?.preview} />
        {/* what was pressed to get here begins by itself; what is only passed by waits */}
        <Stage id={id} beside={[ids[i - 1], ids[i + 1]]} way={way} slid={slid} get={get} frame={frame} zoomRef={zoom} player={player} time={moment?.at ?? (way ? 0 : time)} begin={!way || slides.playing}
          noting={noting} start={first} hot={lit} marks={details} slides={slides} onShown={arrived} onClose={close} onTurn={(d, slid) => go(i + d, false, slid)} onTap={onTap} onUp={() => { if (item && !details) toggleDetails(); }} onDown={narrow && details ? toggleDetails : undefined} onPull={onPull} onPaused={comeBack} onHot={setHot} onNote={startNoting} onNoting={setNoting} onSave={save} />

        {/* on a phone what can be done is at the lower edge, in reach of the thumb */}
        {narrow ? !drawing && (
          <>
            <header className={s.top}>{from || <span className={s.from} />}{counter}{leave}</header>
            <footer className={s.deck}>{others}<div className={s.tools}>{tools}</div></footer>
          </>
        ) : (
          <>
            <header className={s.top}><div className={s.caption}>{counter}{from}</div><div className={s.tools}>{tools}{leave}</div></header>
            {several && !drawing && (
              <>
                <button type="button" className={`${s.arrow} ${s.prev}`} disabled={i === 0} onClick={() => go(i - 1)} aria-label={t('lightbox.prev')}><Icon name="chevron-left" size={28} /></button>
                <button type="button" className={`${s.arrow} ${s.next}`} disabled={i === ids.length - 1} onClick={() => go(i + 1)} aria-label={t('lightbox.next')}><Icon name="chevron-right" size={28} /></button>
                {others}
              </>
            )}
          </>
        )}
        <Details open={details && !drawing} item={item} found={noted && !way ? moment?.at : undefined} onHot={setHot} onClose={toggleDetails} onLeave={close}
          onNote={(note) => (timed ? player.current?.seek(note.at) : startNoting(note))} onEdit={(note) => { bringKeyboard(); player.current?.edit(note); }} onRemove={(note) => save(item.notes.filter((n) => n.id !== note.id), { quiet: true })} />
        {slides.on && <Countdown slides={slides} id={id} still={item?.kind === 'image'} player={player} />}
        {item === undefined && <div className={s.wait}><Spinner size={24} /></div>}
        {item === null && <p className={s.gone}><Icon name="alert" size={18} />{t('lightbox.gone')}</p>}
      </div>
    </Portal>
  );
}
