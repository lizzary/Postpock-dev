// The menu of the right mouse button. What is on a page says what it is about, and what can be done with that is up to the menu
// (features/menu). It is nothing for a finger: resting on something takes hold of it there (see hold.js).
import { routeOf } from '../../app/router.jsx';
import { isField } from './keyboard.js';
import { isTouch } from './useNarrow.js';

let asked = null, count = 0;
const subs = new Set();
const set = (next) => { asked = next; for (const fn of subs) fn(); };
/** What the menu is open for: { n, x, y, byKey, subject, el (what it is about, to be marked) }, or null */
export const whatIsAsked = { subscribe: (fn) => { subs.add(fn); return () => subs.delete(fn); }, getSnapshot: () => asked };
export const closeMenu = () => { if (asked) set(null); };

const byFinger = (e) => (e.pointerType ? e.pointerType === 'touch' : isTouch());
/** The key for it, or Shift F10: such an event comes from no button. */
const isKeyed = (e) => e.button !== 2 && !e.ctrlKey;
/** Left to the browser: a finger, whatever is written in (its spelling, and pasting), and everybody who holds Shift. */
const isLeft = (e) => byFinger(e) || (e.shiftKey && !isKeyed(e)) || !!e.target.closest('input, textarea, [contenteditable="true"]') || isField(e.target);

/** The text that is selected, if that is what was pressed. */
function selectedAt(e) {
  const selection = getSelection(), text = selection.toString().trim();
  if (!text || selection.isCollapsed) return null;
  return isKeyed(e) || [...selection.getRangeAt(0).getClientRects()].some((r) => e.clientX > r.left - 3 && e.clientX < r.right + 3 && e.clientY > r.top - 3 && e.clientY < r.bottom + 3) ? text : null;
}
/** What a link stands for: a post, an author, another page, or something outside. */
function leadsTo(link) {
  const address = link.getAttribute('href'), name = link.getAttribute('aria-label') || link.title || link.innerText?.trim() || '';
  if (!address.startsWith('#/')) return /^(https?|mailto):/i.test(address) ? { type: 'link', href: address } : null;
  const { name: page, id } = routeOf(address);
  if (page === 'post') return { type: 'post', post: { id, title: name } };
  return page === 'author' ? { type: 'author', author: { id }, name } : { type: 'place', to: address.slice(1), name };
}
/** Does a link in something say nothing else than that itself? A file leads to its post, and of several each to its own. */
const isSame = (own, other) => own.type === 'several' || (other.type === 'post' ? own.post?.id === other.post.id : own.type === other.type && own[own.type].id === other[other.type].id);

function ask(e, subjectOf, el) {
  if (isLeft(e)) { e.isLeft = true; closeMenu(); return; }
  const text = selectedAt(e), own = subjectOf?.() ?? null, link = e.target.closest('a[href]');
  if (el && !own && !text) return;                       // nothing to say about it: what it is in may have
  let subject = text ? { type: 'text', text } : own, marked = text ? null : el;
  // a link in it that leads somewhere else is about that
  if (!text && link && (!el || (el !== link && el.contains(link)))) {
    const other = leadsTo(link);
    if (other && !(own && (other.type === 'place' || isSame(own, other)))) { subject = other; marked = link; }
  }
  e.preventDefault();
  // the page itself. In a window that has nothing to offer there is no menu, not even that of the browser
  subject ??= e.target.closest('#layers') ? null : { type: 'page' };
  if (!subject) { closeMenu(); return; }
  const byKey = isKeyed(e), r = byKey && (marked ?? e.target).getBoundingClientRect();
  set({ n: ++count, subject, el: subject.here ? null : marked, byKey, x: r ? r.left + Math.min(28, r.width / 2) : e.clientX, y: r ? r.top + Math.min(44, r.height * 0.7) : e.clientY });
}

/**
 * For the element that stands for something: {...about({ type: 'post', post, … })}, or a function that says so when it is asked.
 * Of several around each other the innermost one counts. The subjects are described in features/menu/contents.jsx.
 */
export const about = (subject) => ({ onContextMenu: ({ nativeEvent: e, currentTarget }) => { if (!e.defaultPrevented && !e.isLeft) ask(e, typeof subject === 'function' ? subject : () => subject, currentTarget); } });
/** Everywhere else. → to be called when there is no menu any more */
export function askAnywhere() {
  const on = (e) => { if (!e.defaultPrevented && !e.isLeft) ask(e, null, null); };
  window.addEventListener('contextmenu', on);
  return () => window.removeEventListener('contextmenu', on);
}
