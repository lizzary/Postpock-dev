// The back button of a phone (or the swipe that stands for it) puts away what is open over the page, one thing after the
// other, like Escape does at a computer. Without this it would leave the page that is under it. For every such thing there is
// an entry in the history that is only there to be gone back over: the same address, counted in its state.
const held = () => history.state?.over ?? 0;
const open = [];                 // { close }: what is open, the topmost last
let going = null;                // while the history is on its way back by our own doing: what to do once it has arrived
let timer = 0;

/** As many entries as there are things open. A moment later, because often one thing is closed and another opened at once. */
function settle() {
  if (going) return;
  const more = open.length - held();
  for (let i = 0; i < more; i++) history.pushState({ ...history.state, over: held() + 1 }, '');
  if (more < 0) goBack(-more);
}
const later = () => { clearTimeout(timer); timer = setTimeout(settle, 0); };
function goBack(steps, then = () => {}) { going = then; history.go(-steps); }

window.addEventListener('popstate', () => {
  if (going) { const then = going; going = null; then(); } else while (open.length > held()) open.pop().close();       // somebody pressed it
  later();
});
later();                         // a page that is loaded anew has nothing open any more

/** Something was opened, and going back closes it. → to be called when it is closed */
export function closeOnBack(close) {
  const own = { close };
  open.push(own);
  later();
  return () => { const i = open.indexOf(own); if (i >= 0) open.splice(i, 1); later(); };
}

/** Is there an entry like that on top? A new page takes its place. */
export const isHeld = () => held() > 0;
/** Back to the page before this one, whatever is open. */
export const back = () => goBack(1 + held());
/** Do something with the entry of the page itself. */
export const atPage = (then) => { if (held()) goBack(held(), then); else then(); };
