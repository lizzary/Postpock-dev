import assert from 'node:assert/strict';
import { test } from 'node:test';
import { CARD, EDGE, GAP, TOP, fitWith, tieOf } from '../src/ui/features/lightbox/boxes.js';
import { fitIn } from '../src/ui/features/lightbox/useZoom.js';

const MARGIN = 22, STRIP = 84, PANEL = 336, ARROW = { w: 64, h: 46 };
const windows = [[1920, 1000], [1600, 860], [1440, 900], [1366, 768], [1280, 720]];
const shapes = { tall: { width: 1000, height: 1400 }, square: { width: 1200, height: 1200 }, wide: { width: 1800, height: 1200 }, film: { width: 1920, height: 1080 }, strip: { width: 800, height: 9000 }, icon: { width: 64, height: 64 } };
/** The stage in such a window, with the details open that far. */
const stage = ([w, h], open) => ({ w: w - STRIP - PANEL * open, h, whole: w - STRIP });
/** The place of a box as it is stored, from where it was put while it was written. */
const kept = ([left, top], size, room) => { const { w, h } = fitIn(size, { ...room, w: room.whole }, MARGIN); return { x: (left - (room.whole - w) / 2) / w, y: (top - (room.h - h) / 2) / h, text: 'Note' }; };
/** Everything as it is shown, in px of the stage: { frame, picture, boxes }, of each { left, right, top, bottom } */
function show(notes, size, room) {
  const frame = fitWith(notes, size, room, MARGIN), left = (room.w - frame.w) / 2, top = (room.h - frame.h) / 2, high = CARD.h * frame.scale;
  return { frame, picture: { left, right: left + frame.w, top, bottom: top + frame.h }, boxes: frame.spots.map((spot) => {
    const y = top + spot.y + Math.min(0, spot.below - high);
    return { left: left + spot.x, right: left + spot.x + CARD.w * frame.scale, top: y, bottom: y + high };
  }) };
}
const near = (a, b, what) => assert.ok(Math.abs(a - b) < 0.01, `${what}: ${a}, not ${b}`);
const apart = (boxes, what) => { for (const [i, a] of boxes.entries()) for (const b of boxes.slice(i + 1)) assert.ok(a.right <= b.left + 0.01 || b.right <= a.left + 0.01 || a.bottom <= b.top + 0.01 || b.bottom <= a.top + 0.01, `${what}: one lies on another`); };

test('text boxes that were put beside a picture stay beside it when its details are open', () => {
  let seen = 0;
  for (const size of windows) for (const [shape, picture] of Object.entries(shapes)) {
    const room = stage(size, 1), alone = fitIn(picture, room, MARGIN), written = fitIn(picture, stage(size, 0), MARGIN), edge = (room.whole - written.w) / 2;
    if (edge < CARD.w + GAP + EDGE) continue;            // there was no room for them in the first place
    for (const left of [edge - GAP - CARD.w, EDGE, room.whole - edge + GAP, room.whole - EDGE - CARD.w]) for (const top of [70, room.h / 2 - 30, room.h - 40]) {
      const { frame, picture: shown, boxes: [box] } = show([kept([left, top], picture, room)], picture, room), where = `${size} ${shape} ${Math.round(left)},${Math.round(top)}`;
      assert.ok(box.left >= EDGE - 0.01 && box.right <= room.w - EDGE + 0.01 && box.top >= 0 && box.bottom <= room.h - EDGE + 0.01, `${where}: out of sight`);
      if (box.top < room.h / 2 + ARROW.h && box.bottom > room.h / 2 - ARROW.h) assert.ok(box.left >= ARROW.w - 0.01 && box.right <= room.w - ARROW.w + 0.01, `${where}: under an arrow`);
      assert.ok(frame.w >= alone.w * 0.75 - 0.01, `${where}: the picture is too small`);
      assert.ok(frame.scale >= Math.min(0.75, frame.w / written.w) - 0.001, `${where}: too small to be read`);
      const over = left < edge ? box.right - shown.left : shown.right - box.left;
      assert.ok(over <= 0.01 || frame.w <= alone.w * 0.75 + 0.01, `${where}: ${over} px on a picture that could give way`);
      assert.ok(over < CARD.w * frame.scale / 2, `${where}: more of it on the picture than beside it`);
      seen++;
    }
  }
  assert.ok(seen > 200, `only ${seen}`);
});

test('until the details are open, text boxes are exactly where they were left; then everything moves to its place in a line', () => {
  for (const size of windows) for (const [shape, picture] of Object.entries(shapes)) {
    const [w, h] = [stage(size, 0).w, size[1]], places = [[EDGE, TOP], [w * 0.4, h * 0.3], [w - CARD.w - EDGE, h * 0.55], [w * 0.1, h - CARD.h - EDGE]], notes = places.map((p) => kept(p, picture, stage(size, 0)));
    const from = show(notes, picture, stage(size, 0)), to = show(notes, picture, stage(size, 1)), where = `${size} ${shape}`;
    assert.equal(from.frame.scale, 1);
    near(from.frame.w, fitIn(picture, stage(size, 0), MARGIN).w, where);
    from.boxes.forEach((b, i) => { near(b.left, places[i][0], where); near(b.top, places[i][1], where); });
    for (const open of [0.1, 0.35, 0.8]) {
      const now = show(notes, picture, stage(size, open)), between = (a, b) => a + (b - a) * open;
      for (const side of ['left', 'right']) { near(now.picture[side], between(from.picture[side], to.picture[side]), where); now.boxes.forEach((b, i) => near(b[side], between(from.boxes[i][side], to.boxes[i][side]), where)); }
    }
  }
});

test('text boxes that were apart do not come to lie on each other', () => {
  const column = (x, from, step, n) => Array.from({ length: n }, (_, i) => [x, from + i * step]);
  const pile = (size, picture, places) => { const room = stage(size, 1), notes = places.map((p) => kept(p, picture, room)); apart(show(notes, picture, stage(size, 0)).boxes, `${size}, written`); const { boxes } = show(notes, picture, room); apart(boxes, `${size}, read`); for (const b of boxes) assert.ok(b.left >= EDGE - 0.01 && b.right <= room.w - EDGE + 0.01, 'out of sight'); };
  // on a landscape picture, piled up without a gap (further out they make room for the arrow)
  pile([1440, 900], shapes.film, [...column(110, 100, CARD.h, 8), ...column(110 + CARD.w, 100, CARD.h, 8), [900, 640]]);
  // two columns on each side of a tall one, close together and some way from the picture
  const size = [1920, 1000], edge = (1836 - fitIn(shapes.tall, stage(size, 0), MARGIN).w) / 2, first = 70, second = first + CARD.w + 4;
  pile(size, shapes.tall, [edge - first - CARD.w, edge - second - CARD.w, 1836 - edge + first, 1836 - edge + second].flatMap((x) => column(x, 80, CARD.h + 4, 10)));
});

test('only text boxes beside a picture take room from it', () => {
  const size = [1440, 900], room = stage(size, 1), alone = fitIn(shapes.square, room, MARGIN), on = kept([500, 300], shapes.square, room), beside = kept([20, 300], shapes.square, room);
  assert.equal(fitWith([on], shapes.square, room, MARGIN).w, alone.w);
  assert.equal(fitWith([{ ...beside, text: '' }], shapes.square, room, MARGIN).w, alone.w);
  assert.ok(fitWith([on, beside], shapes.square, room, MARGIN).w < alone.w);
  assert.deepEqual(fitWith([beside], shapes.square, null, MARGIN), fitIn(shapes.square, null, MARGIN));           // before the stage is measured
});

test('a mark is tied to the nearer side of its text box, and only to one beside it', () => {
  const marks = [{ points: [0.4, 0.5, 0.6, 0.5] }], rect = { left: 100, top: 0, w: 1000, h: 500 };
  assert.match(tieOf(marks, rect, { x: 800, y: 40 }), /^M704 250C.* 800 58$/);
  assert.match(tieOf(marks, rect, { x: 100, y: 40 }), /^M496 250C.* 312 58$/);
  assert.equal(tieOf(marks, rect, { x: 450, y: 40 }), null);
  assert.equal(tieOf([], rect, { x: 800, y: 40 }), null);
});
