import { useEffect, useLayoutEffect, useMemo, useState } from 'react';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { useGrip } from '../../lib/useGrip.js';
import { useNarrow } from '../../lib/useNarrow.js';
import { waveOf } from '../../components/wave.js';
import s from './Timeline.module.css';

const LEAST_FLAG = 34;           // px a flag needs to show some of its title; with less it is a small pennant
const STILL = 176;               // px the picture of its moment is wide at most

/**
 * The time of a video or a recording as a line, to go to any moment of it, or to take hold of it and look for one. Every
 * note is a flag at its moment, with its title on it. Pointed at, it shows the picture of that moment too, once there is
 * one. wave: the id of a recording, whose sound is drawn instead of the line · draft: the note that is being written, whose
 * place children stand at · onHold(seconds), onRelease: see usePlayback
 */
export function Timeline({ media, dur, notes, wave, playing, held, draft, onSeek, onHold, onRelease, onNote, children }) {
  const t = useT();
  const fmt = useFormat();
  const [width, setWidth] = useState(0);
  const [aim, setAim] = useState(null);                   // where the pointer is, as a share
  const { line, grip, bind } = useGrip({ dur, hold: onHold, release: onRelease, onAim: setAim });
  const [now, setNow] = useState(0);
  const narrow = useNarrow();
  const bars = useMemo(() => (wave ? waveOf(wave, narrow ? 44 : 96) : null), [wave, narrow]);
  useLayoutEffect(() => {
    const ro = new ResizeObserver(([e]) => setWidth(e.contentRect.width));
    ro.observe(line.current);
    return () => ro.disconnect();
  }, [line]);
  // the line runs with the file, not with the few times a second it reports where it is; held, it stays under the pointer
  useEffect(() => {
    let frame = 0;
    const step = () => {
      const at = grip.current?.at ?? media.current?.currentTime ?? 0;
      line.current?.style.setProperty('--at', dur ? Math.min(1, at / dur) : 0);
      setNow((cur) => (Math.abs(cur - at) < 0.2 && Math.floor(cur) === Math.floor(at) ? cur : at));
      frame = requestAnimationFrame(step);
    };
    step();
    return () => cancelAnimationFrame(frame);
  }, [media, dur, playing, line, grip]);
  const placeOf = (note) => Math.min(1, note.at / dur) * width;
  const flags = dur ? notes.map((n, i) => {
    const x = placeOf(n), next = notes[i + 1], before = notes[i - 1], ahead = (next ? placeOf(next) : width) - x - 6, behind = before ? (x - placeOf(before)) / 2 : x;
    // the last one is turned round when it would hang over the end
    const turned = !next && ahead < 80 && behind > ahead, room = turned ? behind : ahead;
    return { ...n, x, room, turned, bare: room < LEAST_FLAG, near: now >= n.at - 0.05 && now < n.at + 2.5 && (!next || now < next.at) };
  }) : [];
  const at = draft?.at ?? now;
  return (
    <div className={s.time} data-wave={!!wave} data-flags={flags.length > 0} data-held={held}>
      <span className={`${s.figure} num`}>{fmt.duration(now)}</span>
      <div ref={line} className={s.line} role="slider" tabIndex={0} aria-label={t('lightbox.position')} aria-valuemin={0} aria-valuemax={Math.round(dur)} aria-valuenow={Math.round(now)} aria-valuetext={`${fmt.duration(now)} / ${fmt.duration(dur)}`}
        {...bind}
        onKeyDown={(e) => { const d = { ArrowRight: 5, ArrowUp: 5, ArrowLeft: -5, ArrowDown: -5 }[e.key]; if (d && e.target === e.currentTarget) { e.preventDefault(); onSeek(now + d); } }}>
        {bars ? <span className={s.wave} aria-hidden="true">{[0, 1].map((k) => <span key={k} data-played={!!k}>{bars.map((h, i) => <i key={i} style={{ height: `${h * 100}%` }} />)}</span>)}</span> : <span className={s.track}><i /></span>}
        <span className={s.knob} />
        {aim != null && !draft && <span className={`${s.aim} num`} style={{ left: `${aim * 100}%` }}>{fmt.duration(aim * dur)}</span>}
        {flags.map((n) => (
          <button key={n.id} type="button" className={s.flag} data-bare={n.bare} data-near={n.near} data-turned={n.turned} data-late={n.x + STILL > width} style={{ left: n.x, '--room': `${Math.min(170, n.room)}px` }} onClick={() => onNote(n)} aria-label={`${t('notes.goTo', { time: fmt.duration(n.at) })}: ${n.title || n.text}`}>
            {n.frame && <img src={n.frame} alt="" className={s.still} loading="lazy" draggable={false} />}
            <span>{n.title || n.text}</span>
          </button>
        ))}
        {children && <span className={s.writing} style={{ left: `${dur ? Math.min(1, at / dur) * 100 : 0}%` }}>{children}</span>}
      </div>
      <span className={`${s.figure} num`}>{fmt.duration(dur)}</span>
    </div>
  );
}
