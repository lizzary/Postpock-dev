import assert from 'node:assert/strict';
import { test } from 'node:test';
import { emit } from '../src/data/api/events.js';
import { media, toMedia } from '../src/data/api/media.js';
import { loadMedia, saveNotes } from '../src/bridge/media.js';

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

test('interleaved results preserve every article boundary, server rank and scoped preview', async (t) => {
  let sent;
  serve(t, (path, body) => {
    assert.equal(path, '/api/media/query');
    sent = body;
    return {
      ids: ['a', 'b', 'c', 'd'], postStarts: { first: 0, second: 1 }, continuedAt: [3],
      counts: { image: 4 }, similarCount: 2, hasIndexedPictures: true,
      groups: [{ start: 0, count: 4, authorId: 'writer' }],
      authors: [{ id: 'writer', name: 'Artist', platformId: 'x', count: 4, previewId: 'b' }],
    };
  });
  const found = await media.find({
    platforms: ['x'], sort: 'size-desc', text: 'Sky', fuzzy: true, like: '/media/file_x/large',
    fields: { title: true, name: false, notes: true }, noted: true, unindexed: true,
  });
  assert.deepEqual(sent, {
    platformIds: ['x'], sort: 'size', order: 'desc', text: 'Sky', fuzzy: true, pictureId: 'file_x',
    fields: ['title', 'author', 'notes'], noted: true, unindexed: true,
  });
  assert.deepEqual(found.ids, ['a', 'b', 'c', 'd']);
  assert.deepEqual(found.starts, [0, 1, 3]);
  assert.deepEqual(found.groups, []);
  assert.equal(found.similar, 2);
  assert.equal(found.searched, true);
  assert.deepEqual(found.parts, [{ type: 'author', id: 'writer', name: 'Artist', count: 4, preview: '/media/b/small' }]);
});

test('scoped picture picks sample distinct posts in shuffled order', async (t) => {
  serve(t, (path, body) => {
    if (path === '/api/media/items') return body.ids.map((id) => ({ id, kind: 'image', author: {}, platform: {} }));
    assert.equal(body.sort, 'random');
    assert.equal(body.kind, 'image');
    assert.deepEqual(body.authorIds, ['writer']);
    assert.equal(body.seed, 37);
    return { ids: ['b', 'a', 'c'], postStarts: { first: 2, second: 0 } };
  });
  const picks = await media.pick({ authors: ['writer'] }, { count: 3, seed: 37 });
  assert.deepEqual(picks.map(({ id }) => id), ['b', 'c']);
});

test('files are submitted for indexing as a whole, once each, without the text of their post', async (t) => {
  const calls = [];
  serve(t, (path, body) => {
    assert.equal(path, '/api/index/runs');
    calls.push(body);
    return { taskId: 'task_1', accepted: 3, skipped: 0, unavailable: 1 };
  });
  const { accepted, unavailable } = await media.submitIndex(['file_a', 'file_b', 'file_a']);
  assert.deepEqual([accepted, unavailable], [3, 1]);
  assert.deepEqual(calls, [{ fileIds: ['file_a', 'file_b'] }]);
});

test('text boxes beside a picture and marks across its border are kept where they are', async (t) => {
  const points = [-0.1, 0.4, 0.5, 1.2], note = { text: 'Beside it', x: -0.3202614379, y: 1.05, marks: [{ pen: 'red', width: 0.0075, points }] };
  let notes = [];
  serve(t, (path, body) => {
    if (path === '/api/files/file_p/notes') return notes = body.notes;
    return [{ id: 'file_p', kind: 'image', post: {}, author: { id: 'a' }, platform: { id: 'x' }, notes }];
  });
  const file = await media.saveNotes('file_p', [{ id: 'new', ...note }]);
  assert.deepEqual(notes, [{ text: note.text, x: note.x, y: note.y, strokes: [{ color: '#ff7d6b', width: 0.0075, points: [[-0.1, 0.4], [0.5, 1.2]] }] }]);
  assert.deepEqual(file.notes, [{ id: 'note-0', text: note.text, x: note.x, y: note.y, marks: [{ ...note.marks[0], color: '#ff7d6b' }] }]);
});

test('a file tells its indexes apart, and which notes have the picture of their moment', async (t) => {
  const video = {
    id: 'file_v', kind: 'video', extension: 'mp4', author: {}, platform: {}, indexStatus: 'stale',
    textIndex: { status: 'indexed' }, imageIndex: { status: 'failed', reason: 'frameUnavailable' }, frames: [0, 1500],
    notes: [{ atMs: 0, text: 'Start' }, { atMs: 1500, title: 'Sky', text: '' }, { atMs: 2345, text: 'New' }],
  };
  let sent;
  serve(t, (path, body) => {
    if (path !== '/api/files/file_v/notes') return [video];
    sent = body.notes;
    return sent;
  });
  const [file] = await media.items([video.id]);
  assert.deepEqual(file.index, { state: 'stale', text: { state: 'indexed', error: undefined }, image: { state: 'failed', error: 'frameUnavailable' } });
  assert.deepEqual(file.notes.map((n) => n.frame), ['/media/file_v/frames/0', '/media/file_v/frames/1500', null]);
  // the address of a picture is not a part of the note
  await media.saveNotes(video.id, [{ ...file.notes[1], text: 'Blue' }]);
  assert.deepEqual(sent, [{ title: 'Sky', text: 'Blue', atMs: 1500 }]);
  // a recording is only in the index for text, and only with notes
  assert.deepEqual(toMedia({ id: 'file_a', kind: 'audio', indexStatus: 'stale', textIndex: { status: 'stale' } }).index, { state: 'stale', image: null, text: { state: 'stale', error: undefined } });
  assert.equal(toMedia({ id: 'file_a', kind: 'audio', indexStatus: 'none' }).index, null);
});

test('what was found in a video or a recording is a moment, except for its cover', async (t) => {
  serve(t, () => ({
    ids: ['v', 'w', 'a', 'p'], postStarts: { first: 0 }, counts: {}, groups: [], frames: {
      v: { atMs: 0, thumbnailUrl: '/media/v/frames/0?databaseId=db_1' }, w: { thumbnailUrl: '/media/w/medium' }, a: { atMs: 61500 },
    },
  }));
  const { moments } = await media.find({ postId: 'first', like: '/media/file_x' });
  assert.deepEqual(moments, { v: { at: 0, frame: '/media/v/frames/0?databaseId=db_1' }, a: { at: 61.5, frame: null } });
  assert.deepEqual((await media.find({ postId: 'first' })).moments.v.at, 0);
});

test('successive edits are serialized per file and queued notes never cross a database switch', async (t) => {
  emit('reset');
  const file = { id: 'file_1', kind: 'audio', notes: [] };
  t.mock.method(media, 'items', async () => [file]);
  await loadMedia([file.id]);
  const calls = [], pending = Promise.withResolvers();
  t.mock.method(media, 'saveNotes', async (id, notes) => {
    calls.push(notes);
    if (calls.length === 1) await pending.promise;
    return { ...file, notes };
  });
  const first = [{ at: 0, title: 'Start' }], second = [...first, { at: 1, title: 'Next' }];
  const one = saveNotes(file.id, first), two = saveNotes(file.id, second);
  assert.deepEqual(calls, [first]);
  pending.resolve();
  assert.deepEqual((await one).notes, first);
  assert.deepEqual((await two).notes, second);
  assert.deepEqual(calls, [first, second]);
  const old = saveNotes(file.id, []), late = saveNotes(file.id, second);
  emit('reset');
  assert.deepEqual(await Promise.all([old, late]), [null, null]);
  assert.deepEqual(calls, [first, second, []]);
});
