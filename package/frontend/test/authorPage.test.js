import assert from 'node:assert/strict';
import { test } from 'node:test';
import { emit } from '../src/data/api/events.js';
import { library, views } from '../src/data/api/library.js';
import { PAGE_SIZES, authorView } from '../src/data/domain/authorView.js';
import { LEAST, MOST, hangRows, mostPerRow, pageOf, rangeOf, textFor } from '../src/ui/pages/author/arrange.js';

const FIRST = { sort: 'published-desc', layout: 'grid', perRow: 5, perRowPhone: 2, crop: true, pageSize: 30 };

test('posts stand 5 to a row with cropped covers until something else is chosen, also where only the order was', () => {
  assert.deepEqual(authorView(null), FIRST);
  // from before there was a choice of how many: 2 was written down with every other change, so only 1 was meant
  assert.deepEqual(authorView({ columns: 2, sort: 'title' }), { ...FIRST, sort: 'title' });
  assert.equal(authorView({ columns: 1 }).layout, 'single');
  assert.equal(authorView({ columns: 1, layout: 'grid' }).layout, 'grid');
  assert.deepEqual(authorView({ perRow: 2, perRowPhone: 3, crop: false, pageSize: 120 }), { ...FIRST, perRow: 2, perRowPhone: 3, crop: false, pageSize: 120 });
  for (const odd of [{ perRow: 1 }, { perRow: 9 }, { perRow: 4.5 }, { perRow: '4' }, { pageSize: 0 }, { pageSize: 1000 }, { layout: 'x' }, { perRowPhone: 5 }]) assert.deepEqual(authorView(odd), FIRST, JSON.stringify(odd));
  // the service does not hand out more at once
  assert.ok(PAGE_SIZES.every((n) => n <= 200));
});

test('the order of an author is kept by the names of the service, which sorts the multimedia page by it', async (t) => {
  let saved = null;
  t.mock.method(globalThis, 'fetch', async (path, { method, body } = {}) => {
    assert.equal(path, '/api/views/author:a');
    if (method === 'PUT') saved = JSON.parse(body);
    return Response.json(saved);
  });
  assert.deepEqual(await views.get('a'), FIRST);
  const view = { ...FIRST, sort: 'archived-desc', perRow: 7 };
  await views.save('a', view);
  const { sort, ...rest } = view;
  assert.deepEqual(saved, { ...rest, sort: 'archivedAt', order: 'desc' });
  assert.deepEqual(await views.get('a'), view);
  emit('reset');
});

test('covers that are shown as they are come with their proportions, and a slow one does not hold up the page', async (t) => {
  const posts = ['a', 'b', 'slow', 'gone'].map((name) => ({ id: 'post_' + name, coverId: 'file_' + name })).concat({ id: 'post_words', coverId: null });
  const shapes = { a: [300, 400], b: [400, 225] }, asked = [];
  t.mock.method(globalThis, 'fetch', async () => Response.json({ total: posts.length, posts }));
  globalThis.Image = class {
    set src(url) {
      asked.push(url);
      const name = url.match(/file_(\w+)\/small$/)[1], [w, h] = shapes[name] ?? [];
      if (w) { this.naturalWidth = w; this.naturalHeight = h; queueMicrotask(() => this.onload()); } else if (name === 'gone') queueMicrotask(() => this.onerror());
    }
  };
  t.after(() => { delete globalThis.Image; emit('reset'); });
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const query = { page: 1, pageSize: 30, sort: 'published-desc' };
  assert.equal('ratio' in (await library.posts('a', query)).items[0].cover, false);
  assert.deepEqual(asked, [], 'cropped covers are not measured');

  const reading = library.posts('a', { ...query, whole: true });
  await new Promise((resolve) => { setImmediate(resolve); });
  t.mock.timers.tick(5000);
  const { items } = await reading;
  assert.deepEqual(items.map((p) => p.cover && p.cover.ratio), [0.75, 400 / 225, undefined, undefined, null]);
  asked.length = 0;
  const again = library.posts('a', { ...query, whole: true });
  await new Promise((resolve) => { setImmediate(resolve); });
  t.mock.timers.tick(5000);
  await again;
  assert.deepEqual(asked.map((url) => url.split('/')[2]), ['file_slow', 'file_gone'], 'only what is not known is asked for again');
});

test('uncropped covers fill their rows at one height, and no card slips into the next row', () => {
  let seed = 5;
  const random = () => (seed = (seed * 16807) % 2147483647) / 2147483647;
  for (let round = 0; round < 400; round++) {
    const n = 2 + Math.floor(random() * 7), phone = round % 4 === 0, ratios = Array.from({ length: 1 + Math.floor(random() * 40) }, () => (random() < 0.1 ? undefined : 0.2 + random() * random() * 5));
    const hung = hangRows(ratios, n, phone);
    assert.equal(hung.length, ratios.length);
    for (let i = 0; i < hung.length; i += n) {
      const row = hung.slice(i, i + n), width = row.reduce((sum, c) => sum + c.share, 0), heights = row.map((c) => c.share / c.ratio);
      assert.ok(width <= 1, `${width} of a row`);
      if (row.length === n) assert.ok(width > 0.9995, `${width} of a row that is full`);
      assert.ok(Math.max(...heights) / Math.min(...heights) < 1.001, 'one height');
    }
  }
  // what comes in the usual shapes is not touched; what is much longer or wider has a ground of its own
  assert.deepEqual(hangRows([9 / 16, 2 / 3, 1, 16 / 9, 21 / 9], 5).map((c) => c.ratio), [9 / 16, 2 / 3, 1, 16 / 9, 21 / 9]);
  assert.deepEqual(hangRows([0.2, 9], 2).map((c) => c.ratio), [0.56, 2.4]);
  // a few posts are not blown up to the width of the page
  assert.ok(hangRows([0.75, 0.75], 5).every((c) => Math.abs(c.share - 0.2) < 0.001));
});

test('as many cards to a row as their titles can be read in, and never fewer than two', () => {
  assert.deepEqual([1520, 1304, 1000, 764, 400, 200].map((w) => mostPerRow(w, false)), [8, 8, 6, 4, 2, 2]);
  assert.equal(mostPerRow(358, true), 3);
  // whatever the handle can be set to is kept, and nothing else
  for (const [key, most] of [['perRow', MOST], ['perRowPhone', mostPerRow(358, true)]]) {
    for (let n = LEAST; n <= most; n++) assert.equal(authorView({ [key]: n })[key], n);
    for (const n of [LEAST - 1, most + 1]) assert.equal(authorView({ [key]: n })[key], FIRST[key]);
  }
  assert.deepEqual([[1310, 2], [1310, 3], [1310, 5], [1310, 8], [358, 2]].map(([w, n]) => textFor(w, n)), ['l', 'm', 's', 'xs', 'xs']);
});

test('a post is found again on the page it goes to when there are more or fewer on each', () => {
  for (const from of PAGE_SIZES) for (const to of PAGE_SIZES) for (let i = 0; i < 400; i += 7) {
    const page = pageOf(i, to), [first, last] = rangeOf(page, to, 400);
    assert.ok(first <= i + 1 && i + 1 <= last, `${i} of ${from} → ${to}`);
  }
  assert.deepEqual(rangeOf(5, 30, 128), [121, 128]);
  assert.deepEqual(rangeOf(1, 30, 0), [0, 0]);
});
