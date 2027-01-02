import assert from 'node:assert/strict';
import { test } from 'node:test';
import { MEDIA_PAGE_SIZES } from '../src/data/domain/mediaView.js';
import { PAGE_SIZES } from '../src/data/domain/authorView.js';
import { isPaged, numbersOf, pageCountOf, pageOf, rangeOf, sizesFor } from '../src/ui/lib/pages.js';

test('something is found again on the page it goes to when there is more or less on each', () => {
  for (const sizes of [PAGE_SIZES, MEDIA_PAGE_SIZES]) for (const to of sizes) for (let i = 0; i < 400; i += 7) {
    const page = pageOf(i, to), [first, last] = rangeOf(page, to, 400);
    assert.ok(first <= i + 1 && i + 1 <= last, `${i} → ${to}`);
    assert.ok(page <= pageCountOf(400, to));
  }
  assert.deepEqual(rangeOf(5, 30, 128), [121, 128]);
  assert.deepEqual(rangeOf(1, 'all', 128), [1, 128]);
  assert.deepEqual([rangeOf(1, 30, 0), rangeOf(1, 'all', 0)], [[0, 0], [0, 0]]);
  assert.deepEqual([pageCountOf(0, 30), pageCountOf(30, 30), pageCountOf(31, 30), pageCountOf(1e5, 'all')], [1, 1, 2, 1]);
});

test('only sizes that make a difference are offered, the one that is set, and the one for everything', () => {
  for (const now of [12, 30]) assert.deepEqual(sizesFor(PAGE_SIZES, 25, now), [12, 20, 30]);
  assert.deepEqual(sizesFor(PAGE_SIZES, 20, 12), [12, 20]);
  assert.deepEqual(sizesFor(PAGE_SIZES, 1000, 30), PAGE_SIZES);
  assert.deepEqual(sizesFor(MEDIA_PAGE_SIZES, 75, 120), [30, 60, 120, 'all']);
  assert.deepEqual(sizesFor(MEDIA_PAGE_SIZES, 75, 'all'), [30, 60, 'all']);
  assert.deepEqual(sizesFor(MEDIA_PAGE_SIZES, 1e5, 30), MEDIA_PAGE_SIZES);
  assert.equal(isPaged(30, MEDIA_PAGE_SIZES), false);
  assert.equal(isPaged(31, MEDIA_PAGE_SIZES), true);
});

test('page numbers leave out what is far away, and always have the first, the last and this one', () => {
  assert.deepEqual(numbersOf(1, 7), [1, 2, 3, 4, 5, 6, 7]);
  assert.deepEqual(numbersOf(6, 20), [1, '…a', 5, 6, 7, '…b', 20]);
  assert.deepEqual(numbersOf(6, 20, true), [1, '…a', 6, '…b', 20]);
  assert.deepEqual(numbersOf(1, 9, true), [1, 2, '…b', 9]);
  for (const few of [false, true]) for (let n = 1; n < 30; n++) for (let p = 1; p <= n; p++) {
    const out = numbersOf(p, n, few);
    assert.ok([1, p, n].every((x) => out.includes(x)) && new Set(out).size === out.length && out.length <= (few ? 5 : 7), `${p} of ${n}: ${out}`);
  }
});
