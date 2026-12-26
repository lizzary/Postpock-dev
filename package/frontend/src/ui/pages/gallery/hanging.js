// Which pictures hang where in the room over the gallery: one upright picture to a bay, or two wide ones over each other.
import { FRAME_ROOM, FRAME_STYLES } from '../../art/land/room.js';
import { hash } from '../../art/starry/engine.js';
import { useMediaPicks } from '../../../bridge/index.js';
import { dayKey } from '../../lib/format.js';
import { proportionsOf } from './wallLayout.js';

const BAY = 224, NARROW = 164;   // px a bay should have at least, and on a phone
const LINK = 18;                 // px of cord between two pictures that hang from each other
const PICTURES = 24;             // that there are to choose from: enough for the widest wall, whatever their proportions

/** The pictures that hang in the room today. round: others, as often as they are asked for · scope: { platforms, authors } */
export const useHungPictures = (scope, round) => useMediaPicks(scope, PICTURES, `${dayKey(new Date())}:${round}`);
export const EVERYTHING = { platforms: [], authors: [] };

/** How the wall from x0 to x1 is divided: { bays, wide (px of each) }. */
const divide = ({ x0, x1 }) => { const bays = Math.max(1, Math.floor((x1 - x0) / (x1 - x0 < 2 * BAY ? NARROW : BAY))); return { bays, wide: (x1 - x0) / bays }; };
/** Lamps for that wall: between the bays, and one after the last. */
export function lampsFor(area) {
  const { bays, wide } = divide(area);
  return Array.from({ length: bays }, (_, i) => ({ x: Math.round(area.x0 + (i + 1) * wide), y: i % 2 ? 94 : 112 }));
}

/**
 * files: pictures · area: { x0, x1, y0, y1 }: the part of the wall they hang on
 * → [{ x (of the nail), y, pictures: [{ file, x, y (of the opening, from the nail), w, h, b, style, short }] }]
 */
export function hang(files, area) {
  const { bays, wide } = divide(area), { x0, y0, y1 } = area, high = y1 - y0, left = [...files], out = [];
  const ratioOf = (f) => Math.min(2.2, Math.max(0.55, proportionsOf(f)));
  for (let i = 0; i < bays && left.length; i++) {
    const first = left.shift(), room = wide - 2 * FRAME_ROOM.side - 26, pictures = [];
    const put = (file, w, h, b, y, short) => pictures.push({ file, x: Math.round(-w / 2), y: Math.round(y), w: Math.round(w), h: Math.round(h), b, style: FRAME_STYLES[hash('style', file.id) % FRAME_STYLES.length], short });
    const other = ratioOf(first) >= 1.2 ? left.findIndex((f) => ratioOf(f) >= 1.2) : -1;
    if (other >= 0) {
      const [second] = left.splice(other, 1), b = 9, r = [ratioOf(first), ratioOf(second)];
      // both as wide as each other, and together as high as the wall allows
      const w = Math.min(room - 2 * b, (high - 4 * b - LINK) / (1 / r[0] + 1 / r[1])), h = r.map((x) => w / x), total = h[0] + h[1] + 4 * b + LINK, top = (high - total) / 2;
      put(first, w, h[0], b, top + b);
      put(second, w, h[1], b, top + h[0] + 3 * b + LINK, true);
    } else {
      const b = 12, r = ratioOf(first), h = Math.min(high - 2 * b, (room - 2 * b) / r);
      put(first, h * r, h, b, (high - h) / 2 - (high - h > 60 ? 10 : 0));
    }
    const nail = pictures[0].y - pictures[0].b - 32;
    out.push({ x: Math.round(x0 + (i + 0.5) * wide), y: Math.round(y0 + nail), pictures: pictures.map((p) => ({ ...p, y: p.y - nail })) });
  }
  return out;
}
