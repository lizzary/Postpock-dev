import { useCallback, useLayoutEffect, useRef } from 'react';
import { calm } from '../../lib/motion.js';

const GLIDE = { duration: 420, easing: 'cubic-bezier(0.22, 1, 0.36, 1)' };
const SAME = 1500;               // ms: for so long after a change it is still the same that is looked at, so that there and back again ends where it began

const middleOf = (r) => r.top + r.height / 2;

/**
 * When cards get another size or another place in their rows, what is in the middle of the window stays there, however much
 * longer or shorter the page becomes, and the cards glide to where they belong from where they are seen.
 * box: the element with the cards, which have data-post · covered(): px at the top of the window that are covered
 * → { hold(glide = true): to be called right before the change, lookedAt(): the post in the middle, null while the first row can be seen }
 */
export function useRearrange(box, covered) {
  const held = useRef(null), gliding = useRef([]), looked = useRef(null);      // looked: { id: null for the first row, y, until, scroll: how far the page was scrolled by then }
  const cardOf = useCallback((id) => box.current?.querySelector(`[data-post="${CSS.escape(id)}"]`), [box]);

  const look = useCallback(() => {
    const top = covered(), now = performance.now(), was = looked.current;
    const goesOn = was?.until > now && Math.abs(window.scrollY - was.scroll) < 2 && (!was.id || cardOf(was.id));
    if (!goesOn) {
      const begins = !box.current?.firstChild || box.current.getBoundingClientRect().top > top - 12;
      const at = [innerWidth / 2, (top + innerHeight) / 2], far = (r) => Math.hypot(r.left + r.width / 2 - at[0], middleOf(r) - at[1]);
      const [el, r] = begins ? [] : [...box.current.children].map((x) => [x, x.getBoundingClientRect()]).reduce((a, b) => (far(b[1]) < far(a[1]) ? b : a));
      looked.current = { id: el?.dataset.post ?? null, y: r && middleOf(r), scroll: window.scrollY };
    }
    looked.current.until = now + SAME;
    return looked.current;
  }, [box, covered, cardOf]);

  const hold = useCallback((glide = true) => {
    held.current = { stays: look(), from: new Map(glide && !calm() ? [...(box.current?.children ?? [])].map((el) => [el, el.getBoundingClientRect()]) : []) };
  }, [box, look]);

  useLayoutEffect(() => {
    const { stays, from } = held.current ?? {};
    if (!held.current || !box.current) return;
    held.current = null;
    for (const a of gliding.current) a.cancel();
    gliding.current = [];
    const card = stays.id && cardOf(stays.id);
    if (card) window.scrollBy(0, middleOf(card.getBoundingClientRect()) - stays.y);
    stays.scroll = window.scrollY;
    const isSeen = (r) => r.bottom > 0 && r.top < innerHeight;
    const moves = [...box.current.children].map((el) => [el, from.get(el), el.getBoundingClientRect()]).filter(([, a, b]) => a && (isSeen(a) || isSeen(b)));
    gliding.current = moves.map(([el, a, b]) => el.animate(
      [{ transformOrigin: '0 0', transform: `translate(${a.left - b.left}px, ${a.top - b.top}px) scale(${a.width / b.width})` }, { transformOrigin: '0 0', transform: 'none' }], GLIDE,
    ));
  });
  return { hold, lookedAt: useCallback(() => look().id, [look]) };
}
