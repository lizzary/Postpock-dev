// Something has become a favorite: its star lights up, and another one goes from there to the pocket in the top bar, which
// is where it can be found from now on.
import { calm } from '../../lib/motion.js';

const STAR = 'M12 4.2 14.3 9l5.2.6-3.9 3.6 1 5.2L12 15.8l-4.6 2.6 1-5.2-3.9-3.6 5.2-.6Z';
const GOLD = '#e9b93f', OUT = 'cubic-bezier(.22,1,.36,1)';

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

/** from: { x, y } → is it on its way? Not when there is no pocket to be seen, as on a phone or under a window. */
export function toss({ x, y }) {
  const pocket = document.querySelector('[data-pocket]'), to = pocket && middleOf(pocket);
  if (calm() || !to || !pocket.contains(document.elementFromPoint(to.x, to.y))) return false;
  const far = Math.hypot(to.x - x, to.y - y), over = { x: x + (to.x - x) * 0.3, y: Math.min(y, to.y) - Math.min(70, far * 0.16) }, steps = 16;
  // up in an arc, and down into it
  const way = Array.from({ length: steps + 1 }, (_, i) => {
    const t = i / steps, u = 1 - t, at = (a, b, c) => u * u * a + 2 * u * t * b + t * t * c;
    return { transform: `translate(${at(0, over.x - x, to.x - x).toFixed(1)}px, ${at(0, over.y - y, to.y - y).toFixed(1)}px) rotate(${t * 310}deg) scale(${(1.15 - 0.5 * t * t).toFixed(2)})`, opacity: t < 0.92 ? 1 : 0.6 };
  });
  const star = put(x, y, 21, `<path d="${STAR}" fill="${GOLD}" stroke="#fff6d8" stroke-width="1.4" stroke-linejoin="round"/>`);
  star.animate(way, { duration: Math.min(900, 480 + far * 0.32), easing: 'cubic-bezier(.45,.05,.45,1)' }).finished.finally(() => {
    star.remove();
    pocket.querySelector('svg')?.animate([{ transform: 'none' }, { transform: 'translateY(2.5px) scale(1.12, 0.9)', color: GOLD, offset: 0.3 }, { transform: 'translateY(-1.5px) scale(0.96, 1.08)', color: GOLD, offset: 0.6 }, { transform: 'none' }], { duration: 520, easing: 'ease-out' });
  });
  return true;
}
/** Both, for a star that is pressed itself. */
export function give(el) { lightUp(el); toss(middleOf(el)); }
