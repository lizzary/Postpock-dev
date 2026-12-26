import { useMemo, useRef, useState } from 'react';

const TAIL = 0.05;               // s: how near to its end a file can be held. At the end itself it would be over

/**
 * What a <video> or an <audio> is doing, and the ways to control it. known: its length in seconds, if that is known
 * before the file is; from: where to begin; onReady(element): it can be played, onEnded: it is over
 * → { ref, bind (props of the element), playing, held, started, time, dur, muted, volume, loop, toggle, play, pause, seek, hold, release, set }
 */
export function usePlayback({ known = 0, from = 0, onReady, onEnded } = {}) {
  const ref = useRef(null);
  const [state, setState] = useState({ playing: false, held: false, started: false, time: from, dur: known || 0, muted: false, volume: 1, loop: false });
  const now = useRef({});
  Object.assign(now.current, { onReady, onEnded, from });
  const ways = useMemo(() => {
    const put = (patch) => setState((x) => ({ ...x, ...patch }));
    const ready = (el) => { if (now.current.from) el.currentTime = now.current.from; now.current.onReady?.(el); };
    const over = () => { put({ playing: false }); now.current.onEnded?.(); };
    let measuring = false, grip = null;                    // grip: { playing: does it go on once it is let go, next: the moment to go to after this one }
    const tell = (e) => { if (!measuring && !grip) put({ time: e.currentTarget.currentTime }); };
    const run = (on) => {
      const el = ref.current;
      if (!el || (on && measuring)) return;
      if (grip) { grip.playing = on; put({ playing: on }); } else if (on) el.play().catch(() => { /* the browser wants a press first */ }); else el.pause();
    };
    return {
      bind: {
        ref,
        onPlay: () => put({ playing: true, started: true }),
        onPause: () => { if (!grip) put({ playing: false }); },
        onEnded: () => { if (!measuring && !grip) over(); },
        onTimeUpdate: tell,
        onSeeked: (e) => { if (grip?.next != null) { e.currentTarget.currentTime = grip.next; grip.next = null; } else tell(e); },
        onVolumeChange: (e) => { const { muted, volume } = e.currentTarget; put({ muted, volume }); },
        onLoadedMetadata: (e) => {
          const el = e.currentTarget;
          // streamed recordings may not state their length: seek to the end once to learn it
          if (el.duration === Infinity) { measuring = true; el.currentTime = 1e9; return; }
          put({ dur: el.duration });
          ready(el);
        },
        onDurationChange: (e) => {
          const el = e.currentTarget;
          if (!Number.isFinite(el.duration)) return;
          put({ dur: el.duration });
          if (!measuring) return;
          measuring = false;
          el.currentTime = now.current.from;
          ready(el);
        },
      },
      toggle: () => {
        const el = ref.current, playing = grip ? grip.playing : !!el && !el.paused;
        if (el && !grip && !playing && el.duration - el.currentTime < 2 * TAIL) el.currentTime = 0;       // it was put to its end: again from the beginning
        run(!playing);
      },
      play: () => run(true),
      pause: () => run(false),
      seek: (seconds) => { const el = ref.current; if (!el || measuring) return; const to = Math.min(el.duration || 0, Math.max(0, seconds)); el.currentTime = to; put({ time: to }); },
      /**
       * Hold it at a moment, and at another one whenever this is called again, as the knob of a time line does. It waits
       * there, so that it can be seen, and nothing is heard. → can it be held already?
       */
      hold: (seconds) => {
        const el = ref.current;
        if (!el?.duration || measuring) return false;
        if (!grip) { grip = { playing: !el.paused, next: null }; el.pause(); }
        const time = Math.max(0, Math.min(el.duration, seconds)), to = Math.min(el.duration - TAIL, time);
        put({ held: true, time });
        // one moment after the other: a picture that is overtaken by the next one never appears
        if (el.seeking) grip.next = to; else el.currentTime = to;
        return true;
      },
      /** Let go of it. If it was playing it goes on from there. */
      release: () => {
        const el = ref.current, was = grip;
        grip = null;
        if (!el || !was) return;
        if (was.next != null) el.currentTime = was.next;
        put({ held: false, time: el.currentTime });
        if (was.playing) { if (el.ended) over(); else run(true); }
      },
      /** { muted, volume, loop } */
      set: (patch) => { Object.assign(ref.current, patch); put(patch); },
    };
  }, []);
  return { ref, ...state, ...ways };
}
