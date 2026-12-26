import { useMemo, useRef, useState } from 'react';

/**
 * What a <video> or an <audio> is doing, and the ways to control it. known: its length in seconds, if that is known
 * before the file is; from: where to begin; onReady(element): it can be played, onEnded: it is over
 * → { ref, bind (props of the element), playing, started, time, dur, muted, volume, loop, toggle, play, pause, seek, set }
 */
export function usePlayback({ known = 0, from = 0, onReady, onEnded } = {}) {
  const ref = useRef(null);
  const [state, setState] = useState({ playing: false, started: false, time: from, dur: known || 0, muted: false, volume: 1, loop: false });
  const now = useRef({});
  Object.assign(now.current, { onReady, onEnded, from });
  const ways = useMemo(() => {
    const put = (patch) => setState((x) => ({ ...x, ...patch }));
    const ready = (el) => { if (now.current.from) el.currentTime = now.current.from; now.current.onReady?.(el); };
    let measuring = false;
    return {
      bind: {
        ref,
        onPlay: () => put({ playing: true, started: true }),
        onPause: () => put({ playing: false }),
        onEnded: () => { if (measuring) return; put({ playing: false }); now.current.onEnded?.(); },
        onTimeUpdate: (e) => { if (!measuring) put({ time: e.currentTarget.currentTime }); },
        onSeeked: (e) => { if (!measuring) put({ time: e.currentTarget.currentTime }); },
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
      toggle: () => { const el = ref.current; if (!el || measuring) return; if (el.paused) el.play().catch(() => {}); else el.pause(); },
      play: () => { if (!measuring) ref.current?.play().catch(() => { /* the browser wants a press first */ }); },
      pause: () => ref.current?.pause(),
      seek: (seconds) => { const el = ref.current; if (!el || measuring) return; const to = Math.min(el.duration || 0, Math.max(0, seconds)); el.currentTime = to; put({ time: to }); },
      /** { muted, volume, loop } */
      set: (patch) => { Object.assign(ref.current, patch); put(patch); },
    };
  }, []);
  return { ref, ...state, ...ways };
}
