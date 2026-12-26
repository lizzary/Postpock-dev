import { useEffect, useMemo, useRef, useState } from 'react';
import { useT } from '../../../i18n/index.jsx';
import { habit } from '../../lib/habit.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, Chip, IconButton, Stepper } from '../../components/controls.jsx';
import { Popover } from '../../components/overlay.jsx';
import s from './Slideshow.module.css';

const CHOICES = [3, 5, 8, 15, 30], MOST = 600;       // seconds
const secondsHabit = habit('slideSeconds', 5);

/**
 * Goes on to the next file by itself. A picture stays for some seconds, counted from when it can be seen; video and
 * audio are played to their end. id: the file that is shown
 * → { on, playing, seconds, seen (is the file there yet), asking, toggle, stop, start, setSeconds, setAsking, shown(id), over() }
 */
export function useSlideshow({ start, id, onNext }) {
  const [state, setState] = useState(start ? 'playing' : 'off');            // 'off' | 'playing' | 'paused'
  const [seconds, setSecondsState] = useState(secondsHabit.get);
  const [asking, setAsking] = useState(false);
  const [still, setStill] = useState(null);                                   // the picture that can be seen by now
  const next = useRef(onNext), left = useRef(null);
  next.current = onNext;
  const playing = state === 'playing', seen = still === id;
  useEffect(() => { left.current = null; }, [id, seconds]);
  useEffect(() => {
    if (!playing || !seen) return undefined;
    const since = performance.now(), ms = left.current ?? seconds * 1000;
    const timer = setTimeout(() => next.current(), ms);
    // paused half-way it goes on from there
    return () => { clearTimeout(timer); left.current = Math.max(300, ms - (performance.now() - since)); };
  }, [playing, seen, id, seconds]);
  const now = useRef(null);
  now.current = { playing };
  const ways = useMemo(() => ({
    toggle: () => setState((x) => (x === 'playing' ? 'paused' : 'playing')), start: () => { setState('playing'); setAsking(false); }, stop: () => setState('off'),
    setSeconds: (n) => { secondsHabit.set(n); setSecondsState(n); }, setAsking,
    /** A picture has appeared. */
    shown: setStill,
    /** A video or a recording has come to its end. */
    over: () => { if (now.current.playing) next.current(); },
  }), []);
  return { on: state !== 'off', playing, seconds, seen, asking, ...ways };
}

/** How long each picture stays, and the start. */
export function SlideshowButton({ slides, disabled }) {
  const t = useT();
  const anchor = useRef(null);
  const { asking, setAsking, seconds, setSeconds, on, start, stop } = slides;
  return (
    <>
      <IconButton ref={anchor} icon="slides" tone="art" label={t('lightbox.slideshow')} active={asking || on || undefined} disabled={disabled} aria-expanded={asking} onClick={() => setAsking(!asking)} />
      <Popover open={asking} onClose={() => setAsking(false)} anchor={anchor} placement="bottom-end" label={t('lightbox.slideshow')}>
        <div className={s.ask}>
          <div className={s.row}><span>{t('lightbox.seconds')}</span><Stepper value={seconds} onChange={setSeconds} min={1} max={MOST} label={t('lightbox.seconds')} /></div>
          <div className={`${s.choices} num`}>{CHOICES.map((n) => <Chip key={n} selected={seconds === n} onClick={() => setSeconds(n)}>{n}</Chip>)}</div>
          {on ? <Button icon="close" onClick={() => { stop(); setAsking(false); }}>{t('lightbox.stop')}</Button> : <Button variant="primary" icon="play" onClick={start} data-autofocus="">{t('lightbox.start')}</Button>}
        </div>
      </Popover>
    </>
  );
}

/** The slideshow that is running: how long the picture still stays, a way to hold it, and the end of it. */
export function SlideshowPill({ slides, id, still }) {
  const t = useT();
  const { playing, seen, seconds, toggle, stop } = slides, r = 13, c = 2 * Math.PI * r;
  return (
    <div className={s.pill} role="group" aria-label={t('lightbox.slideshow')}>
      <button type="button" className={s.hold} onClick={toggle} aria-label={t(playing ? 'lightbox.pause' : 'lightbox.resume')} title={t(playing ? 'lightbox.pause' : 'lightbox.resume')}>
        <svg viewBox="0 0 32 32" aria-hidden="true">
          <circle cx="16" cy="16" r={r} />
          {still && seen && <circle key={`${id}:${seconds}`} className={s.left} cx="16" cy="16" r={r} style={{ strokeDasharray: c, '--c': c, animationDuration: `${seconds}s`, animationPlayState: playing ? 'running' : 'paused' }} transform="rotate(-90 16 16)" />}
        </svg>
        <Icon name={playing ? 'pause' : 'play'} size={14} />
      </button>
      <span>{t('lightbox.slideshow')}</span>
      <button type="button" className={s.end} onClick={stop} aria-label={t('lightbox.stop')} title={t('lightbox.stop')}><Icon name="close" size={15} /></button>
    </div>
  );
}
