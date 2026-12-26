import { useRef } from 'react';

const SLOP = 6;                  // px a finger goes sideways before it takes hold of a line on a page that scrolls
const JUST = 500;                // ms

/**
 * Taking hold of the time of a video or a recording: a line that is pressed goes there, and dragged it follows the
 * pointer, wherever that goes, until it is let go.
 * dur: how many seconds the line stands for · hold(seconds), release(): see usePlayback · onAim(share): where the pointer is
 * over it, null once it has left · scrolls: the line is on a page that is scrolled by touch; a finger going up or down
 * leaves it alone (the line needs touch-action: pan-y)
 * → { line: ref of the element, grip: ref, { pointer, at (seconds) } while it is held and null otherwise, bind: props of the element }
 */
export function useGrip({ dur, hold, release, onAim, scrolls = false }) {
  const line = useRef(null), grip = useRef(null);
  const finger = useRef(null);                            // { pointer, x }: one that came down and may still want to scroll
  const moved = useRef(-JUST);                            // when a pointer last moved over the line
  const shareAt = (e) => { const r = line.current.getBoundingClientRect(); return Math.min(1, Math.max(0, (e.clientX - r.left) / r.width)); };
  const take = (e) => { finger.current = null; const at = shareAt(e) * dur; if (hold(at)) grip.current = { pointer: e.pointerId, at }; };
  // controls that have faded away are only brought back by the first press. A mouse that has just come to them knows them, even if they are still fading in
  const unseen = (e) => line.current.checkVisibility?.({ checkOpacity: true }) === false && e.timeStamp - moved.current > JUST;
  const isFinger = (e) => finger.current?.pointer === e.pointerId;
  const bind = {
    onPointerDown: (e) => {
      if (e.button || grip.current || e.target.closest('button, form') || unseen(e)) return;       // what stands on the line is pressed for itself
      if (scrolls && e.pointerType === 'touch') finger.current = { pointer: e.pointerId, x: e.clientX }; else take(e);
      if (finger.current || grip.current) line.current.setPointerCapture(e.pointerId);
    },
    onPointerMove: (e) => {
      moved.current = e.timeStamp;
      if (grip.current && grip.current.pointer !== e.pointerId) return;
      onAim?.(shareAt(e));
      if (grip.current || (isFinger(e) && Math.abs(e.clientX - finger.current.x) > SLOP)) take(e);
    },
    onPointerUp: (e) => { if (isFinger(e)) take(e); },                // it only touched the line
    onPointerCancel: () => { finger.current = null; },                 // it scrolls
    onLostPointerCapture: (e) => { if (grip.current?.pointer !== e.pointerId) return; grip.current = null; release(); },
    onPointerLeave: () => onAim?.(null),
  };
  return { line, grip, bind };
}
