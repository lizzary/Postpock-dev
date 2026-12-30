import assert from 'node:assert/strict';
import { test } from 'node:test';
import { COVERS } from '../src/ui/art/land/hall.js';
import { layHall, lookOut } from '../src/ui/pages/favorites/hallLayout.js';

/** The header in windows from a sliver at the side of the screen to a very wide one, measured as Hall.jsx does it. */
const WINDOWS = [];
for (let shown = 40; shown <= 3840; shown = Math.ceil(shown * 1.013)) for (const high of [600, 900, 1300]) {
  const narrow = shown <= 760, gutter = Math.min(64, Math.max(20, shown * 0.042)), x0 = Math.round(Math.max(gutter, (shown - 1520) / 2)), h = narrow ? 404 : Math.round(Math.min(540, Math.max(410, high * 0.51)));
  WINDOWS.push({ w: Math.ceil(shown / 24) * 24, h, shown, x0, x1: shown - x0, under: narrow ? 126 : 300 });
}
const SHAPES = [0.75, 1.6, 0.68, 2.1, 1, 0.8, 1.5, 0.7, 1.33, 0.9];
const things = (n, from = 0) => Array.from({ length: n }, (_, i) => ({ item: { id: `file_${from}_${i}` }, shape: SHAPES[(i + from) % SHAPES.length] }));

test('the books of the library stand side by side up to the pile with the candle, in every window', () => {
  for (const size of WINDOWS) {
    const { desk: { books, pile, candle }, foot, front, narrow, hall } = layHall(size), at = `${size.shown}x${size.h}`;
    assert.ok(books.length > 6 && books.every((v, i) => v.long > 0 && COVERS[v.bound] && (!i || v.x >= books[i - 1].x + books[i - 1].wide)), at);
    assert.ok(books.at(-1).x + books.at(-1).wide <= pile[0].x && pile.every((v) => v.x + v.long <= Math.max(240, size.x1) + 1), at);
    assert.ok(narrow ? books[0].x < 0 : books[0].x > size.x0 + 352, `${at}: beside the words, or on a phone from outside the picture`);
    // all of it is in the picture of its own, down to where they stand
    assert.ok(front.y <= foot - Math.max(...books.map((v) => v.long)) && front.y <= candle.y - candle.tall && front.y + front.h > foot && front.x + front.w >= pile[0].x + pile[0].long, at);
    assert.ok(foot > hall.edge && foot < size.h - 70, `${at}: on the desk, over where that melts into the page`);
  }
});

test('favorites look out from behind the books, and nowhere is their lower edge to be seen', () => {
  for (const [nr, size] of WINDOWS.entries()) {
    const plan = layHall(size), { desk: { books, pile }, foot, up, room } = plan;
    for (const n of [1, 2, 3, 40]) {
      const those = things(n, nr % 10), out = lookOut(those, plan), at = `${size.shown}x${size.h}, ${n}`;
      assert.ok(out.length >= 1 && out.length <= Math.min(n, 8), at);
      assert.deepEqual(out.map((c) => c.item.id), those.slice(0, out.length).map((x) => x.item.id));
      for (const { item, x, y, w, h, tilt, peek, clear } of out) {
        // all of these are in whole pixels, so a book that is only touched does not count
        const own = `${at}, ${item.id}`, lean = (Math.abs(tilt) * Math.PI) / 180, before = (from, to) => books.filter((v) => v.x + v.wide > from + 1 && v.x < to - 1);
        assert.ok(x >= 0 && x + w <= pile[0].x && y >= room.top - 1 && peek > 30, own);
        // the higher one of its lower corners, and the whole edge when it has come up and stands straight
        const edge = Math.min(y + h - (w / 2) * Math.sin(lean), y + h - up) + 2, lowest = foot - Math.min(...before(x, x + w).map((v) => v.long * (v.lean ? 0.84 : 1)));
        assert.ok(edge >= lowest, `${own}: ${edge} is over ${lowest}`);
        // what is written at its left side is over the books that stand there
        assert.ok(y + h - clear <= foot - Math.max(...before(x, x + 84).map((v) => v.long)) + 2, own);
      }
    }
  }
  assert.deepEqual(lookOut([], layHall(WINDOWS[0])), []);
});
