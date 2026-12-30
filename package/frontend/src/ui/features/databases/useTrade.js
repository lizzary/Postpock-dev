import { useCallback, useLayoutEffect, useRef } from 'react';
import { calm } from '../../lib/motion.js';

// ms: how long a book is on its way, how much later the next one leaves, how long they stay until the window over them is gone, and how long one fades into the next
const FLIGHT = 780, APART = 60, WAIT = 160, FADE = 140;
const TURN = 82;                 // degrees between a book that stands and the same one in a pile, which is seen a little from its side
const LIFT = { standing: 64, lying: 22 };        // px: how high they fly on their way, by where they go, so that they pass each other

/** Where a part of a set is in the box, whatever animation it is in just now. */
function placeOf(el, box) {
  let x = el.offsetLeft, y = el.offsetTop;
  for (let at = el.offsetParent; at && at !== box; at = at.offsetParent) { x += at.offsetLeft - at.scrollLeft; y += at.offsetTop - at.scrollTop; }
  const [cx, cy] = getComputedStyle(el).transformOrigin.split(' ').map(parseFloat);
  return { x, y, cx, cy };
}
/** A volume as it is painted now, to be sent on its way. */
function likenessOf(volume, box) {
  const likeness = document.createElement('span'), canvas = Object.assign(document.createElement('canvas'), { width: volume.width, height: volume.height }), place = placeOf(volume, box);
  canvas.getContext('2d').drawImage(volume, 0, 0);
  Object.assign(canvas.style, { width: '100%', height: '100%', transformOrigin: `${place.cx}px ${place.cy}px` });
  Object.assign(likeness.style, { position: 'absolute', zIndex: 3, left: `${place.x}px`, top: `${place.y}px`, width: volume.style.width, height: volume.style.height, pointerEvents: 'none' });
  likeness.append(canvas);
  return { likeness, place };
}

/**
 * Another database becomes the primary one: its books go from the shelf to the desk one after another, turning over on the way, and those that were there go
 * to the shelf. What is seen in between are likenesses of them, because they are painted anew for where they are going to be.
 * box: the positioned element both are in · primary: the ID of the primary one
 * → remember(ids): call it before the change, while they still are where they were
 */
export function useTrade(box, primary) {
  const held = useRef([]);
  const setOf = useCallback((id) => box.current?.querySelector(`[data-books="${CSS.escape(id)}"]`), [box]);
  useLayoutEffect(() => {
    for (const { id, size, volumes } of held.current) {
      const set = setOf(id), there = [...(set?.querySelectorAll('[data-volume]') ?? [])], { pose } = set?.dataset ?? {};
      if (!there.length) continue;
      const scale = set.dataset.size / size, turn = pose === 'lying' ? TURN : -TURN;
      // from a pile the topmost goes first; those from the shelf come when there is room for them
      const leaves = (nr) => WAIT + APART * (pose === 'lying' ? nr + 3 : volumes.length - 1 - nr);
      volumes.forEach(({ likeness, place }, nr) => {
        if (!there[nr]) return;
        const to = placeOf(there[nr], box.current), delay = leaves(nr), dx = to.x + to.cx - place.x - place.cx, dy = to.y + to.cy - place.y - place.cy, timing = { duration: FLIGHT, delay, fill: 'both', easing: 'cubic-bezier(0.45, 0, 0.2, 1)' };
        box.current.append(likeness);
        there[nr].animate([{ opacity: 0 }, { opacity: 0 }], { duration: delay + FLIGHT - FADE });
        likeness.animate([{ translate: '0 0' }, { translate: `${dx}px ${dy}px` }], timing);
        likeness.animate([{ transform: 'none' }, { transform: `translateY(${-LIFT[pose]}px)` }, { transform: 'none' }].map((k) => ({ ...k, easing: 'ease-in-out' })), { duration: FLIGHT, delay });
        likeness.firstChild.animate([{ rotate: '0deg', scale: 1 }, { rotate: `${turn}deg`, scale }], timing);
        likeness.animate([{ opacity: 1 }, { opacity: 0 }], { duration: FADE, delay: delay + FLIGHT - FADE / 2, fill: 'forwards' }).finished.finally(() => likeness.remove());
      });
      const last = Math.max(...volumes.map((_, nr) => leaves(nr))) + FLIGHT;
      set.querySelector('canvas:not([data-volume])').animate([{ opacity: 0 }, { opacity: 0, offset: 0.7 }, { opacity: 1 }], { duration: last });
    }
    held.current = [];
  }, [box, primary, setOf]);
  return useCallback((ids) => {
    held.current = calm() ? [] : ids.flatMap((id) => {
      const set = setOf(id), volumes = [...(set?.querySelectorAll('[data-volume]') ?? [])];
      return volumes.length && volumes.every((v) => v.width && getComputedStyle(v).opacity !== '0') ? [{ id, size: set.dataset.size, volumes: volumes.map((v) => likenessOf(v, box.current)) }] : [];
    });
  }, [box, setOf]);
}
