import { useEffect, useMemo, useRef, useState } from 'react';
import { useT } from '../../../i18n/index.jsx';
import { habit } from '../../lib/habit.js';
import { isTouch } from '../../lib/useNarrow.js';
import { Button, Chip, IconButton, Stepper } from '../../components/controls.jsx';
import { Popover } from '../../components/overlay.jsx';
import s from './Slideshow.module.css';

const CHOICES = [3, 5, 8, 15, 30], MOST = 600;       // seconds
const secondsHabit = habit('slideSeconds', 5);

/**
 * Goes on to the next file by itself. A picture stays for some seconds, counted from when it can be seen; video and
 * audio are played to their end. id: the file that is shown
 * → { on, playing, seconds, seen (is the file there, and its time running), asking, toggle, stop, start, setSeconds, setAsking, shown(id), over(),
 *     left() (the share of its time that is left) }
 */
export function useSlideshow({ start, id, onNext }) {
  const [state, setState] = useState(start ? 'playing' : 'off');            // 'off' | 'playing' | 'paused'
  const [seconds, setSecondsState] = useState(secondsHabit.get);
  const [asking, setAsking] = useState(false);
  const [still, setStill] = useState(null);                                   // the picture that can be seen by now
  const next = useRef(onNext), rest = useRef(null), run = useRef(null);       // ms that are left while it is paused; { since, ms } while it runs
  next.current = onNext;
  const playing = state === 'playing', seen = still === id;
  useEffect(() => { rest.current = null; }, [id, seconds]);
  useEffect(() => {
    if (!playing || !seen) return undefined;
    const since = performance.now(), ms = rest.current ?? seconds * 1000;
    const timer = setTimeout(() => next.current(), ms);
    run.current = { since, ms };
    // paused half-way it goes on from there
    return () => { clearTimeout(timer); run.current = null; rest.current = Math.max(300, ms - (performance.now() - since)); };
  }, [playing, seen, id, seconds]);
  // the screen of a phone stays on meanwhile, where the browser can see to that
  useEffect(() => {
    if (!playing || !isTouch() || !navigator.wakeLock) return undefined;
    const lock = navigator.wakeLock.request('screen').catch(() => null);
    return () => { lock.then((held) => held?.release()); };
  }, [playing]);
  const now = useRef(null);
  now.current = { playing, seconds };
  const ways = useMemo(() => ({
    toggle: () => setState((x) => (x === 'playing' ? 'paused' : 'playing')), start: () => { setState('playing'); setAsking(false); }, stop: () => setState('off'),
    setSeconds: (n) => { secondsHabit.set(n); setSecondsState(n); }, setAsking,
    /** A picture has appeared. */
    shown: setStill,
    /** A video or a recording has come to its end. */
    over: () => { if (now.current.playing) next.current(); },
    left: () => { const all = now.current.seconds * 1000, r = run.current; return Math.max(0, r ? r.ms - (performance.now() - r.since) : rest.current ?? all) / all; },
  }), []);
  return { on: state !== 'off', playing, seconds, seen, asking, ...ways };
}

/** How long each picture stays, and the start. While it runs, what holds and ends it stands beside it. */
export function SlideshowButton({ slides, disabled }) {
  const t = useT();
  const anchor = useRef(null);
  const { asking, setAsking, seconds, setSeconds, on, playing, toggle, start, stop } = slides;
  return (
    <>
      {on && <IconButton icon={playing ? 'pause' : 'play'} tone="art" label={t(playing ? 'lightbox.pause' : 'lightbox.resume')} onClick={toggle} />}
      <IconButton ref={anchor} icon="slides" tone="art" className={on ? s.settings : undefined} label={t('lightbox.slideshow')} active={asking || on || undefined} disabled={disabled} aria-expanded={asking} onClick={() => setAsking(!asking)} />
      {on && <><IconButton icon="stop" tone="art" label={t('lightbox.stop')} onClick={stop} /><span className={s.sep} /></>}
      <Popover open={asking} onClose={() => setAsking(false)} anchor={anchor} placement="bottom-end" label={t('lightbox.slideshow')}>
        <div className={s.ask}>
          <div className={s.row}><span>{t('lightbox.seconds')}</span><Stepper value={seconds} onChange={setSeconds} min={1} max={MOST} label={t('lightbox.seconds')} /></div>
          <div className={`${s.choices} num`}>{CHOICES.map((n) => <Chip key={n} selected={seconds === n} onClick={() => setSeconds(n)}>{n}</Chip>)}</div>
          {on ? <Button icon="stop" onClick={() => { stop(); setAsking(false); }}>{t('lightbox.stop')}</Button> : <Button variant="primary" icon="play" onClick={start} data-autofocus="">{t('lightbox.start')}</Button>}
        </div>
      </Popover>
    </>
  );
}

/**
 * How long the file still stays: a light that draws together, and when it is gone the next file comes. It has a place of
 * its own under the stage (--foot), where nothing is ever shown. player: says how far a video or a recording is, which
 * stay until they are over
 */
export function Countdown({ slides: { playing, seen, left }, id, still, player }) {
  const light = useRef(null);
  const timed = !still && !seen;
  useEffect(() => {
    let frame = 0;
    const step = () => {
      light.current.style.transform = `scaleX(${timed ? 1 - (player.current?.progress() ?? 0) : left()})`;
      frame = requestAnimationFrame(step);
    };
    step();
    return () => cancelAnimationFrame(frame);
  }, [timed, left, player]);
  return <div className={s.countdown} data-paused={!playing} aria-hidden="true"><i ref={light} /></div>;
}
