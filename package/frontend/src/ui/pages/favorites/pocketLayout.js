// How the coat of the favorites page is cut for a window, and how what is in its pocket is tucked into it.
import { edgeAt } from '../../art/land/coat.js';
import { hash, lerp, rng } from '../../art/starry/engine.js';
import { shapeOf } from './plan.js';

const WIDEST = 940;              // px a pocket is wide at most
const PLACE = 104, SMALL = 70;   // px that each of the things in it has of its edge at least, and on a phone
const MOST = 8;
/** px something has to go down until nothing of it looks out any more. */
export const hidden = (peek) => Math.round(peek + 34);

/**
 * size: { w, h, shown (the width of the window), x0, x1 (where the content of the page begins and ends), under (the lower end of the words) }
 * → { h, narrow, pocket: { x, y, w }, coat (what is painted of it, see art/land/coat.js), room: { x0, x1, high }: where things can look out, and how far }
 */
export function layPocket({ h, shown, x0, x1, under }) {
  const narrow = shown < 760;
  // beside the words it is buttoned, where there is room for that
  const buttoned = !narrow && x1 - x0 > 980, seamX = buttoned ? x0 + 424 : null;
  const from = narrow ? x0 + 2 : buttoned ? seamX + 74 : x0 + 372, w = Math.min(WIDEST, (narrow ? x1 - 2 : x1) - from), x = x1 - w - (narrow ? 2 : 0), y = Math.round(narrow ? h - 124 : h * 0.585);
  const top = narrow ? under + 16 : 92, moon = narrow ? 32 : 47;
  return {
    h, narrow, pocket: { x, y, w },
    coat: { pocket: { x, y, w }, seamX, buttons: buttoned ? [0.27, 0.52, 0.77].map((k) => Math.round(h * k)) : [], moon: { x: Math.round(x + w - moon * 1.62), y: Math.round(y - moon * 0.86), r: moon } },
    room: { x0: x + 14, x1: x + w - moon * 3.5, high: y - top },
  };
}

/** As many of the items as there is room for, from the first: [{ item, x, y, w, h, tilt (degrees), peek (px that look out) }] */
export function tuck(items, { narrow, pocket, room: { x0, x1, high } }) {
  const some = items.slice(0, Math.min(MOST, Math.floor((x1 - x0) / (narrow ? SMALL : PLACE)))), slot = Math.min(narrow ? 96 : 172, (x1 - x0) / some.length), start = (x0 + x1 - slot * some.length) / 2;
  return some.map((item, i) => {
    const R = rng(hash('tuck', item.id)), shape = shapeOf(item), size = Math.min(high, narrow ? 118 : 178) * lerp(0.98, 1.1, R());
    const w = Math.min(size * Math.sqrt(shape), slot * 1.62), h = w / shape, tilt = (R() - 0.5) * 13, x = Math.max(x0, Math.min(x1 + 14 - w, start + slot * (i + 0.5) - w / 2 + (R() - 0.5) * slot * 0.14));
    // its lower corners stay under the edge, however it leans
    const sag = edgeAt((x + w / 2 - pocket.x) / pocket.w), held = sag + (w / 2) * Math.sin((Math.abs(tilt) * Math.PI) / 180) + 8, peek = Math.min(high, h * lerp(0.7, 0.9, R()), h - held);
    return { item, x: Math.round(x), y: Math.round(pocket.y - peek), w: Math.round(w), h: Math.round(h), tilt: Math.round(tilt * 10) / 10, peek: Math.round(peek) };
  });
}
