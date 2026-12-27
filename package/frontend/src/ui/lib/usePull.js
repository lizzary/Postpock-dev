import { useRef } from 'react';

const FAR = 90, FAST = 0.45;     // px it has to be pulled down, or px/ms at which it is thrown

/**
 * Pulling something that stands on the lower edge down by its head puts it away; let go too early it comes up again.
 * box: ref of what is pulled · able: false while it cannot be put away → props for its head, which needs touch-action: none
 */
export function usePull(box, onClose, able = true) {
  const grip = useRef(null);     // { pointer, from, y, at, speed }
  const move = (y) => { box.current.style.translate = y ? `0 ${y}px` : ''; };
  const letGo = (e, close) => {
    const g = grip.current;
    if (g?.pointer !== e.pointerId) return;
    grip.current = null;
    box.current.style.transition = '';
    if (close && (g.y - g.from > FAR || g.speed > FAST)) onClose(); else move(0);
  };
  return {
    onPointerDown: (e) => {
      if (!able || e.pointerType === 'mouse' || grip.current || e.target.closest('button, input, a')) return;
      grip.current = { pointer: e.pointerId, from: e.clientY, y: e.clientY, at: e.timeStamp, speed: 0 };
      e.currentTarget.setPointerCapture(e.pointerId);
      box.current.style.transition = 'none';
    },
    onPointerMove: (e) => {
      const g = grip.current;
      if (g?.pointer !== e.pointerId) return;
      const passed = e.timeStamp - g.at;
      if (passed > 0) g.speed = 0.6 * ((e.clientY - g.y) / passed) + 0.4 * g.speed;
      g.y = e.clientY; g.at = e.timeStamp;
      const down = g.y - g.from;
      move(down > 0 ? down : down / 6);                   // upwards it only gives a little
    },
    onPointerUp: (e) => letGo(e, true),
    onPointerCancel: (e) => letGo(e, false),
  };
}
