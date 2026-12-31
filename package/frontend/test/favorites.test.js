import assert from 'node:assert/strict';
import { test } from 'node:test';
import { COVERS, backOf, layShelves } from '../src/ui/art/land/bookcase.js';
import { layBookcase, setOut } from '../src/ui/pages/favorites/bookcaseLayout.js';

/** The header in windows from a sliver at the side of the screen to a very wide one, measured as Bookcase.jsx does it. */
const WINDOWS = [];
// a scrollbar is not a part of what is shown, but the style sheets count it
for (const bar of [0, 16]) for (let shown = 40; shown <= 3840; shown = Math.ceil(shown * 1.03)) for (const high of [600, 900, 1300]) {
  const narrow = shown + bar <= 760, gutter = shown <= 700 ? 16 : Math.min(64, Math.max(20, shown * 0.042)), x0 = Math.round(Math.max(gutter, (shown - 1520) / 2)), h = narrow ? 404 : Math.round(Math.min(540, Math.max(410, high * 0.51)));
  WINDOWS.push({ w: Math.ceil(shown / 24) * 24, h, shown, narrow, x0, x1: shown - x0, under: narrow ? 126 : 300 });
}
const PLANS = WINDOWS.map((size) => ({ size, at: `${size.shown}x${size.h}${size.narrow ? ' (phone)' : ''}`, plan: layBookcase(size) }));
const BOARD = 9, UPRIGHT = 26;     // px: nothing but wood is between two shelves, and there is no more of it than this
/** The box around a book: [left, top, right, bottom]. */
const boxOf = (book, y) => { const at = backOf(book, y), points = [at(0, 0), at(1, 0), at(1, 1), at(0, 1)], xs = points.map(([x]) => x), ys = points.map(([, v]) => v); return [Math.min(...xs), Math.min(...ys), Math.max(...xs), Math.max(...ys)]; };

test('the shelves of the bookcase fill the picture from edge to edge, in every window', () => {
  for (const { size: { w, h }, at, plan: { shelves } } of PLANS) {
    const bays = [...Map.groupBy(shelves, (s) => s.bay).values()];
    assert.ok(bays[0][0].x0 <= UPRIGHT / 2 && bays.at(-1)[0].x1 >= w - UPRIGHT / 2, `${at}: from one side to the other`);
    for (const [i, bay] of bays.entries()) {
      assert.ok(!i || (bay[0].x0 > bays[i - 1][0].x1 && bay[0].x0 - bays[i - 1][0].x1 <= UPRIGHT), `${at}: an upright between two bays`);
      const down = bay.toSorted((a, b) => a.y1 - b.y1);
      assert.ok(down[0].y0 <= BOARD && down.at(-1).y1 >= h, `${at}: from the top to the foot`);
      for (const [k, { y0, y1 }] of down.entries()) assert.ok(y1 - y0 > 30 && (!k || Math.abs(y0 - down[k - 1].y1 - BOARD) < 0.01), `${at}: a board between two shelves`);
    }
  }
});

test('its shelves are packed, and no book is where there is wood', () => {
  for (const { at, plan: { shelves } } of PLANS) for (const { key, x0, x1, y0, y1, books } of shelves) {
    const own = `${at}, ${key}`, boxes = books.map((v) => boxOf(v, y1)).sort((a, b) => a[0] - b[0]);
    assert.ok(books.every((v) => v.thick > 0 && v.long > 0 && COVERS[v.bound]), own);
    assert.ok(boxes.every(([left, top, right, bottom]) => left > x0 - 1 && right < x1 + 1 && top > y0 && bottom < y1 + 1), `${own}: within the shelf`);
    let free = 0, to = x0;
    for (const [left, , right] of boxes) { free += Math.max(0, left - to); to = Math.max(to, right); }
    assert.ok(free + x1 - to < 0.12 * (x1 - x0), `${own}: ${free + x1 - to} of ${x1 - x0} are free`);
  }
});

test('the painter comes to the same bookcase as the page, from the job alone', () => {
  for (const { size: { w, h }, at, plan } of PLANS.filter((_, i) => i % 9 === 0)) assert.deepEqual(layShelves({ w, h, ...JSON.parse(JSON.stringify(plan.job)) }), plan.shelves, at);
});

test('favorites stand on shelves for large books, each on its own and beside the words', () => {
  const SHAPES = [0.75, 1.6, 0.68, 2.1, 1, 0.8, 1.5, 0.7, 1.33, 0.9];
  for (const [nr, { size, at, plan: { places } }] of PLANS.entries()) for (const n of [0, 1, 2, 3, 40]) {
    const things = Array.from({ length: n }, (_, i) => ({ item: { id: `file_${nr % 10}_${i}` }, shape: SHAPES[(i + nr) % SHAPES.length], rim: i % 3 ? 5 : 0 })), out = setOut(things, places);
    assert.ok(places.length >= (size.narrow ? 1 : 2) && out.length === Math.min(n, places.length), `${at}, ${n}`);
    assert.deepEqual(out.map((c) => c.item.id), things.slice(0, out.length).map((x) => x.item.id));
    assert.equal(new Set(out.map((c) => c.shelf.key)).size, out.length, `${at}: never two on one`);
    for (const { item, rim, x, y, w, h, tilt, shelf } of out) {
      const own = `${at}, ${item.id}`, lift = Math.sin((Math.abs(tilt) * Math.PI) / 180) * (w + 2 * rim);
      assert.ok(shelf.large && y + h + rim === shelf.y1 && y - rim - lift > shelf.y0, `${own}: on its board, under the next one`);
      assert.ok(x - rim > shelf.x0 && x + w + rim < shelf.x1 && lift < 3.4, `${own}: between the uprights`);
      assert.ok(w > 40 && h > 40 && x > 0 && x + w < Math.max(240, size.shown), `${own}: to be seen`);
      assert.ok(size.narrow ? y - rim > size.under : x - rim > size.x0 + 352, `${own}: not on the words`);
    }
  }
});
