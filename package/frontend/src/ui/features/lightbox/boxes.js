// The text boxes beside a picture: how large they are, where they may stand, and what ties them to the marks they are about.
// NoteLayer is where they are written in, Labels where they are read.
import { boundsOf } from './ink.js';
import { fitIn } from './useZoom.js';

export const CARD = { w: 212, h: 74 };  // px: a text box, about, before anything is written in it
export const EDGE = 10, TOP = 64;       // px it keeps from the sides of the stage, and from what is above
export const GAP = 18;                  // px between the picture, or a mark, and a box that is put beside it
const PANEL = 336;                      // px the details take from the stage (--panel, see Lightbox.module.css)
const ARROW = { w: 64, h: 46 };         // px: how far the arrows to the other files reach into the stage, and up and down from its middle
const LEAST = 0.75;                     // the picture and its boxes give way to each other until they have this much of their size
const TINY = 0.5;                       // on a picture that is small itself the boxes become smaller still, down to this
export const between = (v, lo, hi) => Math.min(Math.max(lo, hi), Math.max(lo, v));

/**
 * The dotted line from some marks to their text box, as an SVG path. null: there is nothing to tie, or the box is right over
 * or under them. rect: the picture, card: { x, y } of the box · w: its width · px: how much a px of its own is here
 */
export function tieOf(marks, rect, card, w = CARD.w, px = 1) {
  const b = boundsOf(marks);
  if (!b) return null;
  const x0 = rect.left + b.x0 * rect.w, x1 = rect.left + b.x1 * rect.w, y = rect.top + ((b.y0 + b.y1) / 2) * rect.h, right = card.x > x1, left = card.x + w < x0;
  if (!right && !left) return null;
  const from = right ? x1 + 4 * px : x0 - 4 * px, to = right ? card.x : card.x + w, bend = (to - from) / 2, end = card.y + 18 * px;
  return `M${from} ${y}C${from + bend} ${y} ${to - bend} ${end} ${to} ${end}`;
}

/** px a text box is high, about, with what is written in it. */
const highOf = ({ text }) => 41 + 24 * Math.min(6, Math.ceil(text.length / 12));
/** Which side of the picture a box was put on, and how far it reaches there. w: of the picture as it was written on. null: more of it is on the picture */
function sideOf({ x }, w) {
  const left = x * w, middle = left + CARD.w / 2;
  return middle < 0 ? { side: 'left', far: -left } : middle > w ? { side: 'right', far: left + CARD.w - w } : null;
}
/** px a box keeps from the sides of the stage while it is read, on a picture as high as h: level with the arrows it leaves them free. */
function asideOf(note, h) {
  const top = (note.y - 0.5) * h;
  return top < ARROW.h && top + highOf(note) > -ARROW.h ? ARROW.w : EDGE;
}

/**
 * How large picture and boxes are with the details open, in the room that is left. A box is never larger, compared with the
 * picture, than when it was written, so that those that were apart stay apart. For what was put beside the picture to stay
 * there the boxes become smaller first, and then the picture. If that is not enough they lie over its edge a little, but
 * can still be read.
 */
function readIn(notes, size, room, margin, written) {
  const alone = fitIn(size, room, margin), sided = notes.filter((n) => n.text).map((n) => ({ ...n, ...sideOf(n, written.w) })).filter((n) => n.side);
  // one that was put further away can come nearer, unless there is another one in between
  const beside = sided.map((n) => ({ aside: asideOf(n, alone.h * LEAST), needs: sided.some((o) => o.side === n.side && o.far < n.far && Math.abs(o.y - n.y) * written.h < highOf(o.y < n.y ? o : n)) ? n.far : Math.min(GAP + CARD.w, n.far) }));
  const least = between(alone.w / written.w, TINY, LEAST);
  const w = Math.max(alone.w * LEAST, Math.min(alone.w, ...beside.map(({ aside, needs }) => room.w - 2 * (aside + needs * least)))), k = w / alone.w;
  const fits = Math.min(...beside.map(({ aside, needs }) => ((room.w - w) / 2 - aside) / needs));
  return { fit: alone.fit * k, w, h: alone.h * k, scale: Math.max(TINY, Math.min(w / written.w, Math.max(least, fits))) };
}
/** Where a box stands on a picture of this size, in px of it: { x, y, below }, below: how far down it may go. */
function spotIn(note, { w, h, scale }, room, written, aside) {
  const { side } = sideOf(note, written.w) ?? {}, left = (room.w - w) / 2, top = (room.h - h) / 2, y = Math.max(note.y * h, TOP - top);
  const x = side === 'left' ? note.x * written.w * scale : side ? w + (note.x - 1) * written.w * scale : note.x * w;
  return { x: between(x, aside - left, room.w - aside - CARD.w * scale - left), y, below: room.h - EDGE - top - y };
}

const mix = (a, b, t) => Object.fromEntries(Object.entries(a).map(([k, v]) => [k, v + (b[k] - v) * t]));
/**
 * A picture with its text boxes, on a stage from which the details take some room. Without them it is as large as any
 * other, and the boxes are where NoteLayer has them. With them everything is as it was left, only smaller. In between, while
 * the details come or go, it is on its way from the one to the other.
 * room: see useZoom → see fitIn, and scale: of the boxes · spots: where they are (see spotIn), one for each note
 */
export function fitWith(notes, size, room, margin) {
  if (!room) return fitIn(size, room, margin);
  const all = { w: room.whole, h: room.h }, rest = { w: room.whole - PANEL, h: room.h }, open = between((room.whole - room.w) / PANEL, 0, 1);
  const written = { ...fitIn(size, all, margin), scale: 1 }, read = readIn(notes, size, rest, margin, written);
  return { ...mix(written, read, open), spots: notes.map((n) => mix(spotIn(n, written, all, written, EDGE), spotIn(n, read, rest, written, asideOf(n, read.h)), open)) };
}
