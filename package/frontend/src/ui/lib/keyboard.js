// The on-screen keyboard. It lies over the lower part of the window without making it any smaller, so whatever stands down
// there has to be told: --keyboard is how much is covered, and data-typing is on the root while it is there.
import { isTouch } from './useNarrow.js';

const LEAST = 90;                // px: a bar of the browser that comes or goes is no keyboard

/** Is this something that is written in? */
export const isField = (el) => !!el && (el.isContentEditable || (/^(INPUT|TEXTAREA)$/.test(el.tagName) && !/^(range|checkbox|radio|file|button)$/.test(el.type)));

/**
 * iOS only brings the keyboard up for a field that is chosen while something is pressed, not a moment later, when the window
 * it is in has opened. So a field that nobody sees holds the place until then.
 */
export function bringKeyboard() {
  if (!isTouch()) return;
  const field = document.createElement('input');
  field.style.cssText = 'position: fixed; top: 0; left: 0; width: 1px; height: 1px; padding: 0; border: 0; opacity: 0; font-size: 16px;';
  document.body.append(field);
  field.focus({ preventScroll: true });
  setTimeout(() => field.remove(), 1200);
}

let covered = 0;
/** px of the window that are covered at the moment, from its lower edge */
export const keyboardHeight = () => covered;

export function watchKeyboard() {
  const view = window.visualViewport, root = document.documentElement;
  if (!view) return;
  let there = false;
  const look = () => {
    // of a page that is enlarged with two fingers less can be seen as well
    const taken = view.scale > 1.01 ? 0 : innerHeight - view.height, now = taken > LEAST, came = now && !there;
    // the lower part of the window can still be pushed up into view, and then nothing of it is covered
    const under = now ? Math.max(0, Math.round(taken - view.offsetTop)) : 0;
    if (now === there && under === covered) return;
    there = now;
    covered = under;
    root.style.setProperty('--keyboard', `${under}px`);
    root.toggleAttribute('data-typing', now);
    // a window has become lower for it: the field that is used must still be seen in it (the text of a post sees to that itself)
    if (came) requestAnimationFrame(() => { const el = document.activeElement; if (isField(el) && !el.isContentEditable && el.closest('#layers')) el.scrollIntoView({ block: 'nearest' }); });
  };
  view.addEventListener('resize', look);
  view.addEventListener('scroll', look);
}
