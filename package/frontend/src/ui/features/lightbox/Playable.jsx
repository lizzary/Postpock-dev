import { useEffect, useImperativeHandle, useRef, useState } from 'react';
import { useT } from '../../../i18n/index.jsx';
import { resolveArt } from '../../art/banners/banners.js';
import { habit } from '../../lib/habit.js';
import { usePlayback } from '../../lib/usePlayback.js';
import { Icon } from '../../icons/Icon.jsx';
import { IconButton } from '../../components/controls.jsx';
import { Composer } from './Composer.jsx';
import { Record } from './Record.jsx';
import { Timeline } from './Timeline.jsx';
import s from './Playable.module.css';

const volumeHabit = habit('volume', 1);
const FRAME = 1 / 30;            // s that , and . go, to find the very moment

/**
 * A video or a recording on the stage, with what controls it under it. Its notes are flags on the time line. A new one
 * is written where the playback was stopped for it.
 * box, looks: how its frame lies on the stage · player: filled with the ways to control it from outside · onPaused: it
 * has stopped · onBroken: it cannot be played
 */
export function Playable({ item, frame, box, looks, player, begin, time, slides, noting, onPaused, onNoting, onSave, onReady, onBroken }) {
  const t = useT();
  const video = item.kind === 'video';
  const { over } = slides;
  const [refused, setRefused] = useState(false);          // the browser wants a press before anything is heard, as phones do
  const start = (el) => el.play().catch(() => {
    if (!slides.playing) { setRefused(true); return; }
    // a slideshow goes on: a video without its sound, and what is nothing but sound stays as long as a picture
    const pass = () => slides.shown(item.id);
    if (video) { el.muted = true; el.play().catch(pass); } else pass();
  });
  const play = usePlayback({ known: item.duration, from: time, onReady: (el) => { el.volume = volumeHabit.get(); if (begin) start(el); }, onEnded: over });
  const { ref, bind, playing, held, started, dur, muted, volume, loop, toggle, pause, seek, hold, release, set } = play;
  useEffect(() => onReady(null), [onReady]);              // its still or cover can be seen at once
  const played = useRef(false);
  useEffect(() => { if (played.current && !playing) onPaused(); played.current = playing; }, [playing]); // eslint-disable-line react-hooks/exhaustive-deps
  // in a slideshow it goes on and stops with it
  const { on, playing: running } = slides, was = useRef(running);
  useEffect(() => { if (on && was.current !== running) (running ? play.play : pause)(); was.current = running; }, [on, running]); // eslint-disable-line react-hooks/exhaustive-deps

  // ---------------------------------------------------------------- notes
  const [draft, setDraft] = useState(null);               // { id (of the note that is changed), at, title, text }
  useEffect(() => {
    if (!noting) { setDraft(null); return; }
    pause();
    setDraft((cur) => cur ?? { at: ref.current?.currentTime ?? 0, title: '', text: '' });
  }, [noting, pause, ref]);
  const keep = (note) => {
    onSave([...item.notes.filter((n) => n.id !== note.id), { ...item.notes.find((n) => n.id === note.id), ...note, id: note.id ?? crypto.randomUUID?.() ?? `n${Date.now()}` }], { quiet: true });          // its flag says that it is there
    onNoting(false);
  };
  useImperativeHandle(player, () => ({
    progress: () => { const el = ref.current; return el?.duration ? el.currentTime / el.duration : 0; },
    playing: () => playing, toggle, pause, seek, skip: (d) => seek((ref.current?.currentTime ?? 0) + d), toggleMute: () => set({ muted: !muted }),
    edit: (note) => { pause(); seek(note.at); setDraft(note); onNoting(true); },
  }), [playing, toggle, pause, seek, set, muted, onNoting, ref]);
  useEffect(() => {
    const onKey = (e) => { if ((e.key === ',' || e.key === '.') && !e.target.matches('input, textarea')) { pause(); seek((ref.current?.currentTime ?? 0) + (e.key === '.' ? FRAME : -FRAME)); } };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [pause, seek, ref]);

  const Media = video ? 'video' : 'audio';
  return (
    <>
      <div ref={frame} className={video ? s.reel : s.sleeve} data-frame="" style={box} {...looks}>
        {!video && <Record cover={item.preview} playing={playing} held={held} />}
        <Media {...bind} src={item.url} poster={video ? resolveArt(item.preview) ?? undefined : undefined} preload="auto" playsInline onError={onBroken} />
        {video && !started && (!begin || refused) && <button type="button" className={s.start} onClick={toggle} aria-label={t('post.play')}><Icon name="play" size={30} /></button>}
      </div>
      <div className={s.bar} data-kind={item.kind} data-paused={!playing || held} data-own="">
        <IconButton icon={playing ? 'pause' : 'play'} tone="art" size="lg" className={s.play} label={t(playing ? 'post.pause' : 'post.play')} placement="top" onClick={toggle} />
        <Timeline media={ref} dur={dur} notes={item.notes} wave={video ? null : item.id} playing={playing} held={held} draft={draft} onSeek={seek} onHold={hold} onRelease={release} onNote={(n) => seek(n.at)}>
          {draft && <Composer key={draft.id ?? 'new'} draft={draft} at={ref} onCancel={() => onNoting(false)} onSave={keep} />}
        </Timeline>
        <span className={s.volume} data-muted={muted}>
          <IconButton icon={muted || !volume ? 'volume-off' : 'volume'} tone="art" label={`${t(muted ? 'post.unmute' : 'post.mute')} (M)`} placement="top" onClick={() => set({ muted: !muted })} />
          <input type="range" min={0} max={100} value={muted ? 0 : Math.round(volume * 100)} style={{ '--p': muted ? 0 : volume }} aria-label={t('lightbox.volume')} onChange={(e) => { const v = Number(e.target.value) / 100; volumeHabit.set(v); set({ volume: v, muted: !v }); }} />
        </span>
        <IconButton icon="repeat" tone="art" label={t('lightbox.loop')} placement="top" active={loop || undefined} onClick={() => set({ loop: !loop })} />
      </div>
    </>
  );
}
