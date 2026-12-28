import assert from 'node:assert/strict';
import { test } from 'node:test';
import { emit } from '../src/data/api/events.js';
import { media, toMedia } from '../src/data/api/media.js';

function serve(t, handler) {
  emit('reset');
  t.mock.method(globalThis, 'fetch', async (path, { body }) => {
    if (path === '/api/authors' || path === '/api/platforms') return Response.json([]);
    return Response.json(handler(path, body && JSON.parse(body)));
  });
}

test('audio notes use millisecond timestamps on the wire, including the first frame', async (t) => {
  const audio = { id: 'file_x', extension: 'mp3', kind: 'audio', durationMs: 6200, author: {}, platform: {} };
  let notes;
  serve(t, (path, body) => {
    if (path === '/api/files/file_x/notes') return notes = body.notes;
    return [{ ...audio, notes }];
  });
  const file = await media.saveNotes(audio.id, [
    { id: 'n1', at: 0, title: 'Start', text: '' },
    { id: 'n2', at: 2.3452, title: 'Later', text: 'Example' },
  ]);
  assert.deepEqual(notes, [{ atMs: 0, title: 'Start', text: '' }, { atMs: 2345, title: 'Later', text: 'Example' }]);
  assert.equal(file.notes[1].at, 2.345);
  assert.equal(file.duration, 6.2);
  assert.equal(file.preview, null);
});

test('media detail requests deduplicate and batch IDs without changing their order', async (t) => {
  const batches = [];
  serve(t, (path, { ids }) => {
    batches.push(ids.length);
    return ids.map((id) => ({ id, kind: 'image', author: {}, platform: {} }));
  });
  const ids = Array.from({ length: 1001 }, (_, i) => 'file_' + i);
  const items = await media.items([...ids, ids[0]]);
  assert.deepEqual(batches, [500, 500, 1]);
  assert.deepEqual(items.map((f) => f.id), ids);
  assert.equal(items[0].url, '/media/file_0');
  assert.equal(items[0].preview, '/media/file_0/medium');
  assert.deepEqual(toMedia({ notes: null, id: 'file_2' }).notes, []);
});

test('post boundaries follow file positions, independent of the JSON key order', async (t) => {
  let sent;
  serve(t, (path, body) => {
    sent = body;
    return { ids: ['a', 'b', 'c'], postStarts: { b: 2, a: 0 }, counts: { image: 3 }, groups: [] };
  });
  const found = await media.find({ authors: ['author_1'], sort: 'published-asc', kind: 'image' });
  assert.deepEqual(sent, { authorIds: ['author_1'], sort: 'publishedAt', order: 'asc', kind: 'image' });
  assert.deepEqual(found.starts, [0, 2]);
});
