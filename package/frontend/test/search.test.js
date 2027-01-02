import assert from 'node:assert/strict';
import { test } from 'node:test';
import { setImmediate } from 'node:timers/promises';
import { emit } from '../src/data/api/events.js';
import { favoriteSearch, mediaSearch, search } from '../src/data/api/search.js';

const query = { text: '山', domains: { title: true, files: true, image: true, authors: ['a'], platforms: ['x'] }, fuzzy: true, picture: '/media/file_2/small' };
const lines = (...frames) => frames.map((f) => JSON.stringify(f)).join('\r\n');
const start = { type: 'start', running: ['words', 'meaning', 'scenes', 'picture'], skipped: {} };
const end = { type: 'end' };
const words = {
  type: 'result', method: 'words', total: 72, authors: [{ id: 'a', name: { text: '山田', ranges: [{ start: 0, end: 1 }] } }],
  posts: [{
    id: 'p', authorId: 'a', authorName: '山田', coverId: 'file_1', fields: ['title', 'file'],
    title: { text: '𠮷山', ranges: [{ start: 2, end: 3 }] }, excerpt: { text: '', ranges: [] },
    files: [{ id: 'f', name: { text: '山.txt', ranges: [{ start: 0, end: 1 }] }, kind: 'attachment' }], notes: [],
  }],
};
function collect(api, input) {
  const states = [], last = Promise.withResolvers();
  const stop = api.run(input, (state) => {
    states.push(state);
    if (state.done) last.resolve(state);
  });
  return { states, stop, done: last.promise };
}

test('one NDJSON response shows partial hits before EOF across UTF-8 and line boundaries', async (t) => {
  let stream;
  const calls = [];
  t.mock.method(globalThis, 'fetch', async (url, opts) => {
    calls.push([url, opts.method, JSON.parse(opts.body)]);
    return new Response(new ReadableStream({ start(c) { stream = c; } }));
  });
  const run = collect(search, query);
  const bytes = Buffer.from(lines(start, { type: 'status', method: 'meaning', status: 'loading' }, {
    type: 'result', method: 'scenes', images: [{ id: 'file_1', name: '山', extension: 'png', role: 'cover', postId: 'p' }],
  }, words) + '\n');
  const split = bytes.indexOf('山') + 1;
  stream.enqueue(bytes.subarray(0, split));
  await setImmediate();
  assert.equal(run.states.at(-1).ways[1].state, 'loading');
  stream.enqueue(bytes.subarray(split));
  await setImmediate();
  assert.equal(run.states.at(-2).scenes[0].name, '山.png');
  assert.equal(run.states.at(-2).scenes[0].cover, true);
  const partial = run.states.at(-1);
  assert.equal(partial.done, false);
  assert.equal(partial.ways[0].found, 73);
  assert.deepEqual(partial.posts[0].titleRanges, [[2, 3]]);
  assert.deepEqual(partial.posts[0].matched, ['title', 'files']);
  assert.equal(partial.posts[0].post.cover.url, '/media/file_1');
  assert.equal(partial.posts[0].files[0].name, '山.txt');
  stream.enqueue(Buffer.from(lines(
    { type: 'status', method: 'picture', status: 'failed', code: 'modelGone' },
    { type: 'status', method: 'meaning', status: 'searching' },
    { type: 'result', method: 'meaning', total: 1, posts: [{ id: 'm', title: 'Hill', excerpt: 'green', field: 'body' }] }, end,
  )));
  stream.close();
  const final = await run.done;
  assert.deepEqual(final.posts.map((h) => h.post.id), ['p', 'm']);
  assert.equal(final.posts[1].similar, true);
  assert.equal(final.posts[1].snippet.text, 'green');
  assert.equal(final.ways[3].code, 'modelGone');
  assert.equal(partial.ways[3].state, 'running');
  assert.equal(run.states.at(-2).done, false);
  assert.deepEqual(calls, [['/api/search', 'POST', {
    text: '山', fields: ['title', 'image', 'file'], fuzzy: true, authorIds: ['a'], platformIds: ['x'], pictureId: 'file_2',
  }]]);
});

test('favorite hits keep rank and highlight offsets and prefer exact matches', async (t) => {
  t.mock.method(globalThis, 'fetch', async (url, opts) => {
    assert.equal(url, '/api/favorites/search');
    assert.deepEqual(JSON.parse(opts.body).authorIds, ['a']);
    return new Response(lines(start,
      { type: 'result', method: 'picture', total: 2, favorites: [{ id: 'a' }, { id: 'b' }], hasIndexedPictures: true },
      { type: 'result', method: 'words', total: 1, favorites: [{ id: 'b', field: 'title', excerpt: { offset: 5, text: '山', ranges: [{ start: 0, end: 1 }] } }] },
      { type: 'result', method: 'scenes', total: 2, favorites: [{ id: 'x' }, { id: 'a' }] },
      { type: 'result', method: 'meaning', total: 1, favorites: [{ id: 'a' }] }, end));
  });
  const { hits, searched } = await collect(favoriteSearch, { ...query, fields: query.domains }).done;
  assert.deepEqual(hits.map((h) => [h.id, h.way]), [['b', 'words'], ['a', 'meaning'], ['x', 'scenes']]);
  assert.deepEqual(hits[0].titleRanges, [[5, 6]]);
  assert.equal(searched, true);
});

test('notes and frames that were found lead to their file and moment', async (t) => {
  const mark = (text) => ({ text, offset: 0, ranges: [{ start: 0, end: 1 }] });
  const frame = '/media/file_v/frames/0';
  const note = { fileId: 'file_v', fileKind: 'video', position: 1, atMs: 0, thumbnailUrl: frame, excerpt: mark('山') };
  t.mock.method(globalThis, 'fetch', async (url) => new Response(url === '/api/search' ? lines(start,
    { ...words, posts: [{ ...words.posts[0], fields: ['notes'], files: [], notes: [note, { fileId: 'file_p', fileKind: 'image', position: 1, atMs: null, excerpt: mark('谷') }] }] },
    { type: 'result', method: 'meaning', total: 1, posts: [{ id: 'm', title: 'Hill', field: 'notes', fileId: 'file_a', fileKind: 'audio', atMs: 2500, excerpt: 'melody' }] },
    { type: 'result', method: 'scenes', images: [{ id: 'file_v', kind: 'video', name: 'clip', extension: 'mp4', postId: 'p', atMs: 0, thumbnailUrl: frame }, { id: 'file_w', kind: 'video', name: 'w', extension: 'mp4', postId: 'p', thumbnailUrl: '/media/file_w/medium' }] },
    { type: 'result', method: 'picture', images: [], hasIndexedPictures: true }, end)
    : lines(start, { type: 'result', method: 'words', total: 1, favorites: [{ id: 'post_a', field: 'notes', fileId: 'file_v', atMs: 0, thumbnailUrl: frame, excerpt: mark('山') }] },
      { type: 'result', method: 'meaning', total: 0, favorites: [] }, { type: 'result', method: 'scenes', total: 1, favorites: [{ id: 'file_w', field: 'image', fileId: 'file_w', thumbnailUrl: '/media/file_w/medium' }] },
      { type: 'result', method: 'picture', total: 0, favorites: [] }, end)));
  const { posts, scenes } = await collect(search, query).done;
  assert.deepEqual(posts[0].notes.map((n) => [n.fileId, n.kind, n.moment, n.snippet.text]), [['file_v', 'video', { at: 0, frame }, '山'], ['file_p', 'image', null, '谷']]);
  assert.equal(posts[0].notes[1].url, '/media/file_p');
  assert.deepEqual(posts[1].notes.map((n) => [n.fileId, n.moment, n.snippet.text]), [['file_a', { at: 2.5, frame: null }, 'melody']]);
  assert.equal(posts[1].snippet, undefined);
  assert.deepEqual(scenes.map((x) => [x.kind, x.moment]), [['video', { at: 0, frame }], ['video', null]]);
  const { hits } = await collect(favoriteSearch, { ...query, fields: query.domains }).done;
  assert.deepEqual(hits.map((h) => [h.id, h.fileId, h.moment]), [['post_a', 'file_v', { at: 0, frame }], ['file_w', 'file_w', null]]);
});

const MEDIA = { text: '山', fields: { title: true, image: true, notes: true, platforms: ['x'], authors: [] }, fuzzy: true, picture: '/media/file_2/small', kind: 'image' };
const found = (ids, postStarts, more) => ({ ids, ratios: ids.map((_, i) => i + 0.5), postStarts, hits: {}, titles: {}, ...more });
const called = { authors: [{ id: 'b', name: { text: '山本', ranges: [{ start: 0, end: 1 }] } }], platforms: [{ id: 'x', name: 'Mountain X' }, { id: 'y', name: 'Mountain Y' }] };

test('files that several ways have found hang once: with the words if they have them, else where they come first', async (t) => {
  const calls = [];
  t.mock.method(globalThis, 'fetch', async (url, opts) => {
    calls.push([url, JSON.parse(opts.body)]);
    return new Response(lines(start,
      { type: 'result', method: 'picture', files: found(['p1', 'w2', 'p2'], { c: 0, a: 1, d: 2 }), hasIndexedPictures: true },
      { type: 'result', method: 'words', files: found(['w1', 'w2', 'w3'], { a: 0, b: 2 }, { titles: { a: [{ start: 2, end: 3 }] } }), ...called },
      { type: 'result', method: 'scenes', files: found(['p2', 'w1'], { d: 0, a: 1 }) },
      { type: 'result', method: 'meaning', files: found(['w3', 'm1'], { b: 0 }) }, end));
  });
  const run = collect(mediaSearch, MEDIA), last = await run.done;
  assert.deepEqual(calls, [['/api/media/search', { text: '山', fuzzy: true, kind: 'image', pictureId: 'file_2', fields: ['title', 'image', 'notes'], platformIds: ['x'], authorIds: [] }]]);
  assert.deepEqual(last.groups, [{ way: 'picture', start: 0, count: 2 }, { way: 'words', start: 2, count: 3 }, { way: 'meaning', start: 5, count: 1 }]);
  assert.deepEqual(last.ids, ['p1', 'p2', 'w1', 'w2', 'w3', 'm1']);
  assert.deepEqual(last.ratios, [0.5, 2.5, 0.5, 1.5, 2.5, 1.5]);
  // another post begins wherever one does among what hangs there, also when its first file hangs somewhere else
  assert.deepEqual(last.starts, [0, 1, 2, 4, 5]);
  assert.deepEqual(last.titles, { a: [[2, 3]] });
  assert.equal(last.searched, true);
  // what is counted is what hangs there. All that fits the words hung there before
  const ways = Object.fromEntries(last.ways.map(({ id, ...w }) => [id, [w.found, w.repeated]]));
  assert.deepEqual(ways, { words: [5, undefined], meaning: [1, false], scenes: [0, true], picture: [2, false] });
  // the page is about the platform already, so that is nothing that was found
  assert.deepEqual([last.platforms.map((p) => p.id), last.authors], [['y'], ['b']]);
  // before the words were there, the file with them hung among those that look like the picture
  assert.deepEqual(run.states.find((x) => x.ways[3].state === 'done').ids, ['p1', 'w2', 'p2']);
});

test('a file on the multimedia page says by which words and at which moment it was found', async (t) => {
  const frame = '/media/v/frames/0?databaseId=db_1';
  t.mock.method(globalThis, 'fetch', async () => new Response(lines(start,
    { type: 'result', method: 'words', authors: [], files: found(['v', 'p'], { a: 0 }, { hits: { v: { atMs: 0, thumbnailUrl: frame, field: 'notes', excerpt: { text: 'a 山', offset: 9, ranges: [{ start: 2, end: 3 }] } }, p: { field: 'image', excerpt: { text: '山.png', offset: 0, ranges: [{ start: 0, end: 1 }] } } } }) },
    { type: 'result', method: 'meaning', files: found([], {}) },
    { type: 'result', method: 'scenes', files: found(['w', 'a'], { b: 0 }, { hits: { w: { thumbnailUrl: '/media/w/medium' }, a: { atMs: 61500 } } }) },
    { type: 'result', method: 'picture', files: found([], {}) }, end)));
  const { moments, reasons } = await collect(mediaSearch, MEDIA).done;
  assert.deepEqual(moments, { v: { at: 0, frame }, a: { at: 61.5, frame: null } });           // the cover of w is no moment
  assert.deepEqual(reasons, { v: { field: 'notes', text: 'a 山', ranges: [[2, 3]] }, p: { field: 'image', text: '山.png', ranges: [[0, 1]] } });
});

test('skipped methods, HTTP failures, malformed and interrupted responses all settle', async (t) => {
  const responses = [
    new Response(lines({ type: 'start', running: [], skipped: { picture: 'modelMissing' } }, end)),
    Response.json({ code: 'invalid' }, { status: 400 }),
    new Response(lines(start, words)), new Response(lines(start, words) + '\n{broken'),
  ];
  t.mock.method(globalThis, 'fetch', async () => responses.shift());
  const skipped = await collect(search, { ...query, text: '' }).done;
  assert.deepEqual(skipped.ways, []);
  assert.equal(skipped.skipped.picture, 'modelMissing');
  assert.equal((await collect(search, query).done).ways[0].code, 'invalid');
  for (let i = 0; i < 2; i++) {
    const result = await collect(search, query).done;
    assert.equal(result.posts.length, 1);
    assert.equal(result.ways[0].state, 'done');
    assert.equal(result.ways[1].code, 'badResponse');
  }
});

test('closing the search or receiving reset cancels the fetch and ignores late frames', async (t) => {
  let stream, signal;
  t.mock.method(globalThis, 'fetch', async (_, options) => {
    signal = options.signal;
    return new Response(new ReadableStream({ start(c) { stream = c; } }));
  });
  for (const reset of [false, true]) {
    const run = collect(search, query);
    stream.enqueue(Buffer.from(lines(start) + '\n'));
    await setImmediate();
    if (reset) emit('reset'); else run.stop();
    assert.equal(signal.aborted, true);
    stream.enqueue(Buffer.from(lines(words, end)));
    stream.close();
    await setImmediate();
    assert.equal(run.states.length, 1);
  }
});
