import assert from 'node:assert/strict';
import { test } from 'node:test';
import { setImmediate } from 'node:timers/promises';
import { emit } from '../src/data/api/events.js';
import { favoriteSearch, search } from '../src/data/api/search.js';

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
