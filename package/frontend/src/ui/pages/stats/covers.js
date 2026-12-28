// The covers on the map of fields, made ready to be drawn many times a second: decoded once, and no larger than needed.
import { onDataEvent, previewUrl } from '../../../bridge/index.js';
import { resolveArt } from '../../art/banners/banners.js';

const ROOM = 24e6;                 // pixels that are kept for later; what is on the map stays in any case
const HANDS = 2;                   // covers that are being decoded at the same time

const shelf = new Map();           // `${size}|${src}` → { picture (a canvas, or null until it is ready), since }, the last used at the end
const line = [];
let busy = 0;

onDataEvent((topic) => {
  if (topic === 'reset') { shelf.clear(); line.length = 0; }
});

function tidy() {
  let over = [...shelf.values()].reduce((sum, x) => sum + (x.picture ? x.picture.width * x.picture.height : 0), 0) - ROOM;
  for (const [key, x] of shelf) {
    if (over <= 0) return;
    if (x.picture) { over -= x.picture.width * x.picture.height; shelf.delete(key); }
  }
}
async function next() {
  if (busy >= HANDS || !line.length) return;
  busy++;
  const { key, src, size, entry } = line.shift();
  try {
    const img = new Image();
    img.src = previewUrl(resolveArt(src), size);
    await img.decode();
    const k = Math.min(1, size / Math.max(img.naturalWidth, img.naturalHeight)), picture = document.createElement('canvas');
    picture.width = Math.max(1, Math.round(img.naturalWidth * k)); picture.height = Math.max(1, Math.round(img.naturalHeight * k));
    const c = picture.getContext('2d');
    c.imageSmoothingQuality = 'high';
    c.drawImage(img, 0, 0, picture.width, picture.height);
    Object.assign(entry, { picture, since: performance.now() });
    tidy();
  } catch {
    // A failed thumbnail must be eligible for another try when the map is reopened.
    if (shelf.get(key) === entry) shelf.delete(key);
  }
  for (const tell of entry.waiting.splice(0)) tell();
  busy--;
  next();
}

/** A cover, at most `size` pixels long: { picture: null until it is ready, since: when that was }. onReady is only called if it is not there yet. */
export function cover(src, size, onReady) {
  const key = `${size}|${src}`, entry = shelf.get(key) ?? { picture: null, since: 0, waiting: [] };
  if (!shelf.has(key)) line.push({ key, src, size, entry });
  shelf.delete(key); shelf.set(key, entry);
  if (!entry.picture) entry.waiting.push(onReady);
  next();
  return entry;
}
