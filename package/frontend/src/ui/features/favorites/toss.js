// Something has become a favorite: its star lights up, and another one goes from there to the bookmark in the top bar, which
// is where it can be found from now on.
import { calm } from '../../lib/motion.js';

const STAR = 'M12 4.2 14.3 9l5.2.6-3.9 3.6 1 5.2L12 15.8l-4.6 2.6 1-5.2-3.9-3.6 5.2-.6Z';
const GOLD = '#e9b93f', OUT = 'cubic-bezier(.22,1,.36,1)';
const SIZE = 21;                 // px: the star on its way
const PLACE = 10 / 24, SMALL = 3.9 / 7.9;       // how far down on the bookmark its own star is, and how large that is beside this one (see `favorites` in Icon.jsx)

/** A small picture over everything, around x, y, for as long as it is needed. */
function put(x, y, size, inner) {
  const layer = document.getElementById('layers'), box = document.createElement('span');
  box.setAttribute('aria-hidden', 'true');
  box.style.cssText = `position:fixed;left:${x - size / 2}px;top:${y - size / 2}px;width:${size}px;height:${size}px;z-index:170;pointer-events:none`;
  box.innerHTML = `<svg viewBox="0 0 24 24" width="${size}" height="${size}" style="overflow:visible">${inner}</svg>`;
  layer.append(box);
  return box;
}
const middleOf = (el) => { const r = el.getBoundingClientRect(); return { x: r.left + r.width / 2, y: r.top + r.height / 2 }; };

/** The star that was pressed jumps, and a few rays go out from it. */
export function lightUp(el) {
  if (calm()) return;
  el.querySelector('svg')?.animate([{ transform: 'scale(0.5) rotate(-30deg)' }, { transform: 'scale(1.34) rotate(6deg)', offset: 0.45 }, { transform: 'none' }], { duration: 460, easing: OUT });
  const { x, y } = middleOf(el), rays = Array.from({ length: 8 }, (_, i) => `<g transform="rotate(${i * 45 + 22} 12 12)"><line x1="12" y1="1.6" x2="12" y2="-1.2" stroke="${GOLD}" stroke-width="${i % 2 ? 1.5 : 2.1}" stroke-linecap="round"/></g>`).join('');
  const box = put(x, y, 24, rays);
  box.animate([{ transform: 'scale(0.55)', opacity: 0 }, { opacity: 1, offset: 0.25 }, { transform: 'scale(1.5)', opacity: 0 }], { duration: 560, easing: OUT }).finished.finally(() => box.remove());
}

/** from: { x, y } → is it on its way? Not when there is no bookmark to be seen, as on a phone or under a window. */
export function toss({ x, y }) {
  const button = document.querySelector('[data-bookmark]'), icon = button?.querySelector('svg'), r = icon?.getBoundingClientRect(), to = r && { x: r.left + r.width / 2, y: r.top + r.height * PLACE };
  if (calm() || !to || !button.contains(document.elementFromPoint(to.x, to.y))) return false;
  const far = Math.hypot(to.x - x, to.y - y), end = SMALL * (r.width / SIZE), over = { x: x + (to.x - x) * 0.3, y: Math.min(y, to.y) - Math.min(70, far * 0.16) }, steps = 16;
  // up in an arc, and down to where the bookmark has its star: as large as that, and upright like that one after four fifths of a turn
  const way = Array.from({ length: steps + 1 }, (_, i) => {
    const t = i / steps, u = 1 - t, at = (a, b, c) => u * u * a + 2 * u * t * b + t * t * c;
    return { transform: `translate(${at(0, over.x - x, to.x - x).toFixed(1)}px, ${at(0, over.y - y, to.y - y).toFixed(1)}px) rotate(${t * 288}deg) scale(${(1.15 - (1.15 - end) * t * t).toFixed(2)})` };
  });
  const star = put(x, y, SIZE, `<path d="${STAR}" fill="${GOLD}" stroke="#fff6d8" stroke-width="1.4" stroke-linejoin="round"/>`);
  star.animate(way, { duration: Math.min(900, 480 + far * 0.32), easing: 'cubic-bezier(.45,.05,.45,1)' }).finished.finally(() => {
    star.remove();
    // it is that one now, which shines for a moment, and the ribbon gives way under it
    icon.lastElementChild.animate([{ color: GOLD }, { color: GOLD, offset: 0.55 }, {}], { duration: 1200, easing: 'ease-out' });
    icon.animate([{ transform: 'none' }, { transform: 'translateY(2.5px)', offset: 0.3 }, { transform: 'translateY(-1px)', offset: 0.62 }, { transform: 'none' }], { duration: 520, easing: 'ease-out' });
  });
  return true;
}
/** Both, for a star that is pressed itself. */
export function give(el) { lightUp(el); toss(middleOf(el)); }
