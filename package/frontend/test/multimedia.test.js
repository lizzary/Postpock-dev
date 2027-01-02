import assert from 'node:assert/strict';
import { test } from 'node:test';
import { MEDIA_PAGE_SIZES, mediaView } from '../src/data/domain/mediaView.js';
import { filesOn, layPage, listOf, opened, placeOf, postAt, questionOf } from '../src/ui/pages/multimedia/plan.js';
import { filesBetween, layWalls, placeIn } from '../src/ui/pages/multimedia/wallLayout.js';

const RATIOS = [0.7, 1.5, 1, 0, 1.78, 0.56, 1.2];
/** So many files in posts of three, in groups: [[count, what the group is about]]. */
function files(n, groups = []) {
  let start = 0;
  return {
    ids: Array.from({ length: n }, (_, i) => `f${i}`), ratios: Array.from({ length: n }, (_, i) => RATIOS[i % RATIOS.length]), starts: Array.from({ length: Math.ceil(n / 3) }, (_, i) => i * 3),
    groups: groups.map(([count, about]) => { start += count; return { start: start - count, count, ...about }; }),
  };
}
const place = (more) => ({ page: 1, pageSize: 30, whole: {}, columns: 4, ...more });
const ranges = (found, where) => layPage(found, where).sections.map((x) => [x.from, x.to]);

test('the page settings have a size that is one of the choices, and the last one is everything', () => {
  assert.deepEqual(mediaView(null), { columns: null, crop: false, titles: true, pageSize: 120 });
  assert.deepEqual(mediaView({ columns: 7, crop: true, titles: false, pageSize: 'all' }), { columns: 7, crop: true, titles: false, pageSize: 'all' });
  for (const pageSize of [0, 31, '30', null]) assert.equal(mediaView({ pageSize }).pageSize, 120);
  for (const columns of [1, 13, 2.5, '4']) assert.equal(mediaView({ columns }).columns, null);
  assert.equal(MEDIA_PAGE_SIZES.at(-1), 'all');
});

test('a page has so many files, whoever they are by, and an author goes on where the page before ended', () => {
  const found = files(100, [[40, { author: { id: 'a' } }], [5, { author: { id: 'b' } }], [55, { author: { id: 'c' } }]]);
  assert.deepEqual(ranges(found, place()), [[0, 30]]);
  assert.deepEqual(ranges(found, place({ page: 2 })), [[30, 40], [40, 45], [45, 60]]);
  assert.deepEqual(ranges(found, place({ page: 4 })), [[90, 100]]);
  const { page, pageCount, total } = layPage(found, place({ page: 9 }));          // there are fewer now than there were
  assert.deepEqual([page, pageCount, total], [4, 4, 100]);
  assert.deepEqual(layPage(found, place({ page: 3, pageSize: 'all' })), { ...layPage(found, place({ pageSize: 'all' })), page: 1, pageCount: 1, total: 100 });
  assert.deepEqual(ranges(found, place({ pageSize: 'all' })), [[0, 40], [40, 45], [45, 100]]);
  assert.deepEqual(ranges(files(10), place()), [[0, 10]]);
  assert.deepEqual(layPage(files(0), place()), { page: 1, pageCount: 1, total: 0, sections: [] });
});

const WAYS = [[25, { way: 'picture' }], [20, { way: 'scenes' }], [40, { way: 'words' }], [6, { way: 'meaning' }]];
const done = (...ids) => ids.map((id) => ({ id, state: 'done' }));

test('what was found by its look is folded as long as the words have found something, until it is unfolded', () => {
  const found = { ...files(91, WAYS), ways: done('words', 'meaning', 'scenes', 'picture') };
  const all = layPage(found, place({ pageSize: 120 }));
  assert.deepEqual(all.sections.map((x) => [x.group.way, x.to - x.from, x.left]), [['picture', 8, 17], ['scenes', 4, 16], ['words', 40, 0], ['meaning', 6, 0]]);
  assert.equal(all.total, 58);
  assert.deepEqual(layPage(found, place({ pageSize: 120, whole: { scenes: true } })).sections.map((x) => x.left), [17, 0, 0, 0]);
  // the way to the rest is where that would follow, not on the page before
  const wide = (page) => layPage(found, place({ page, columns: 12 })).sections.map((x) => [x.group.way, x.to - x.from, x.left]);
  assert.deepEqual([wide(1), wide(2).slice(0, 2)], [[['picture', 24, 1], ['scenes', 6, 0]], [['scenes', 6, 8], ['words', 24, 0]]]);
  // on a page with everything nothing is left out, and neither where there is nothing else to see
  assert.equal(layPage(found, place({ pageSize: 'all' })).total, 91);
  assert.equal(layPage({ ...files(45, WAYS.slice(0, 2)), ways: done('words', 'scenes', 'picture') }, place({ pageSize: 120 })).total, 45);
});

test('a way to search that is still on its way has a place kept for it, and none once it has found nothing or failed', () => {
  const ways = [{ id: 'words', state: 'done' }, { id: 'meaning', state: 'failed' }, { id: 'scenes', state: 'running' }, { id: 'picture', state: 'loading' }];
  const found = { ...files(40, [[40, { way: 'words' }]]), ways }, sections = (page) => layPage(found, place({ page })).sections.map((x) => [x.group.way, x.to - x.from, x.rows]);
  assert.deepEqual(sections(1), [['picture', 0, 2], ['scenes', 0, 1], ['words', 30, undefined]]);
  assert.deepEqual(sections(2), [['words', 10, undefined]]);
  assert.deepEqual(layPage({ ...found, ways: done('words', 'scenes', 'picture') }, place()).sections.map((x) => x.group.way), ['words']);
  // also while there is nothing else yet
  assert.deepEqual(layPage({ ...files(0), ways }, place()).sections.map((x) => x.group.way), ['picture', 'scenes']);
});

test('every file is found again on the page it is said to be on, unfolded if need be', () => {
  const lists = [files(91), files(91, [[50, { author: { id: 'a' } }], [41, { author: { id: 'b' } }]]), { ...files(91, WAYS), ways: done('words', 'meaning', 'scenes', 'picture') }];
  for (const found of lists) for (const pageSize of MEDIA_PAGE_SIZES) for (const whole of [{}, { scenes: true }]) for (let i = 0; i < 91; i++) {
    const to = placeOf(found, i, place({ pageSize, whole }));
    assert.ok(ranges(found, place({ pageSize, ...to })).some(([from, end]) => from <= i && i < end), `${i} of ${pageSize}`);
    if (whole.scenes) assert.ok(to.whole.scenes);             // what was unfolded stays that way
  }
});

test('the first files of a page are read ahead, however many there are on it', () => {
  const found = files(1000, [[700, { author: { id: 'a' } }], [300, { author: { id: 'b' } }]]);
  assert.deepEqual(filesOn(found, place({ pageSize: 'all' })), found.ids.slice(0, 120));
  assert.deepEqual(filesOn(found, place({ page: 24 })), found.ids.slice(690, 720));
});

const LAID = { headed: true, gone: new Set(), width: 1300, columns: 5, crop: false, titled: true, tallest: 800 };

test('of a long page only the rows near the window are drawn, and none of those is missing', () => {
  const found = files(900, [[500, { author: { id: 'a' } }], [400, { author: { id: 'b' } }]]), { sections } = layPage(found, place({ pageSize: 'all' }));
  for (const how of [{}, { crop: true }, { titled: false, columns: 2 }, { headed: false, width: 358 }]) {
    const { walls, height } = layWalls(found, sections, { ...LAID, ...how });
    assert.equal(height, walls.at(-1).y + walls.at(-1).height);
    for (let top = -1400; top < height + 800; top += 311) {
      const near = [top, top + 1500];
      for (const wall of walls) {
        const at = (x) => wall.y + wall.head + x.y, seen = wall.laid.tiles.flatMap((x, k) => (at(x) < near[1] && at(x) + x.h > near[0] ? [k] : [])), [first, end] = filesBetween(wall, near);
        assert.ok(seen.every((k) => k >= first && k < end), `${top}: ${seen} in ${first}–${end}`);
        assert.ok(end - first <= seen.length + 24, 'not many more than can be seen');
      }
    }
  }
});

test('where a file hangs is known without drawing it, and what is gone leaves no gap', () => {
  const found = files(90, [[50, { author: { id: 'a' } }], [40, { author: { id: 'b' } }]]), { sections } = layPage(found, place({ page: 2 }));
  const laid = layWalls(found, sections, LAID), [a, b] = laid.walls;
  assert.deepEqual([a.files[0].i, b.files[0].i], [30, 50]);
  assert.equal(placeIn(laid, 55).top, b.y + b.head + b.laid.tiles[5].y);
  assert.equal(placeIn(laid, 5), null);                        // on another page
  const less = layWalls(found, sections, { ...LAID, gone: new Set(['f31', 'f55']) });
  assert.deepEqual(less.walls.map((w) => w.files.length), [19, 9]);
  assert.equal(placeIn(less, 55), null);
  assert.deepEqual(less.walls[0].laid, layWalls({ ...found, ids: found.ids.filter((id) => id !== 'f31'), ratios: found.ratios.filter((_, i) => i !== 31), starts: found.starts.map((x) => x - (x > 31)), groups: [] }, [{ group: a.group, from: 30, to: 49 }], LAID).walls[0].laid);
  // files of one post stay together where a page or a group begins in the midst of it
  assert.deepEqual(a.files.slice(0, 7).map((f) => f.post), [10, 10, 10, 11, 11, 11, 12]);
  assert.deepEqual(postAt(found, 50), { k: 16, from: 48, count: 3 });
});

test('a place is kept in as many rows as are going to hang there', () => {
  const { walls } = layWalls(files(0), [{ group: { way: 'scenes' }, from: 0, to: 0, left: 0, rows: 2 }], LAID);
  assert.deepEqual([walls[0].laid.rows.length, walls[0].files.length], [2, 10]);
});

test('the library is asked for what the page is about, and a search stays within that', () => {
  const author = { authorId: 'a' }, state = { ...opened(author), kind: 'video', noted: true }, can = { text: true, image: true };
  assert.equal(state.scope, 'author:a');
  assert.deepEqual(listOf(author, state), { platforms: [], authors: ['a'], kind: 'video', noted: true, sort: 'library' });
  assert.deepEqual(listOf({ platformId: 'x' }, { ...opened({ platformId: 'x' }), sort: 'random', seed: 7 }), { platforms: ['x'], authors: [], sort: 'random', seed: 7 });
  assert.equal(questionOf(author, state, can), null);
  assert.equal(questionOf(author, { ...state, text: '   ' }, can), null);
  const asked = questionOf(author, { ...state, text: ' moon ', fuzzy: true }, can);
  assert.deepEqual(asked, { text: 'moon', fields: { title: true, image: true, notes: true }, platforms: [], authors: ['a'], kind: 'video', noted: true, fuzzy: true, picture: null });
  // what needs a model is not asked for without it
  const without = { ...state, text: 'moon', fuzzy: true, like: { url: '/media/f1', name: 'f1' } };
  assert.deepEqual([questionOf(author, without, {}).fuzzy, questionOf(author, without, {}).picture], [undefined, null]);
  assert.equal(questionOf(author, { ...without, text: '' }, { text: true }), null);
  assert.equal(questionOf(author, { ...without, text: '' }, can).picture, '/media/f1');
});
