import assert from 'node:assert/strict';
import { afterEach, test } from 'node:test';
import { emit } from '../src/data/api/events.js';
import { indexing } from '../src/data/api/indexing.js';
import { countUp, idsOf, isLacking, partsOf } from '../src/ui/features/indexing/parts.js';

const step = (status) => ({ status, required: 'v1' });
const gpu = {
  adapters: [{ uuid: 'first', available: true, memory: 8 }, { uuid: 'larger', available: true, memory: 16 }],
  installed: true, enabled: false, devices: [], downloadBytes: 300,
  driver: step('passed'), cuda: step('passed'), cudnn: step('passed'), runtime: step('passed'),
};
const overview = {
  total: 6, indexed: 1, unindexed: 3, waiting: 5, lastIndexedAt: '2026-12-30T10:00:00Z', schedule: { nextCount: 10, timeDueAt: '2027-01-06T10:00:00Z' },
  settings: { onCreate: {}, onSync: {}, count: { every: 10 }, time: { every: 168 }, reminders: true },
};
function initial() {
  emit('index', structuredClone(overview));
  emit('models', []);
  emit('gpu', structuredClone(gpu));
}
afterEach(() => emit('reset'));

test('progress events refresh affected authors, including changes during the initial read', async (t) => {
  const queries = [];
  const row = (key, status = 'none') => ({
    id: 'post_' + key, authorId: key, author: key, status, text: { status }, parts: { files: [] },
  });
  t.mock.method(globalThis, 'fetch', async (path) => {
    if (!path.startsWith('/api/index/posts?')) return Response.json([]);
    queries.push(path);
    return Response.json(path.endsWith('&authorId=B') ? [row('B', 'indexed')] : [row('A'), row('B')]);
  });
  emit('tasks', [{ id: 'run', type: 'index', state: 'active' }]);
  const initial = indexing.map();
  emit('indexStatus', { postIds: ['post_B'] });
  const before = await initial;
  const after = await indexing.map();
  assert.equal(after[0], before[0]);
  assert.equal(after[1].posts[0].state, 'indexed');
  emit('indexStatus', {});
  await indexing.map();
  assert.deepEqual(queries, [
    '/api/index/posts?parts=true', '/api/index/posts?parts=true&authorId=B', '/api/index/posts?parts=true',
  ]);
});

test('index submissions keep the exact file selection and distinguish reindexing', async (t) => {
  t.mock.method(globalThis, 'fetch', async (path, options) => {
    assert.equal(path, '/api/index/runs');
    assert.deepEqual(JSON.parse(options.body), {
      postIds: ['post_a'], fileIds: ['file_b'], files: false, reindex: true,
    });
    return Response.json({ accepted: 2, skipped: 0, unavailable: 0, taskId: 'run' });
  });
  const result = await indexing.submit(['post_a', 'file_b', 'file_b'], { again: true });
  assert.equal(result.taskId, 'run');
});

test('frames and notes of one file are counted apart, but chosen together', async (t) => {
  const file = (id, kind, text, image) => ({ id, kind, status: image ?? text, text, image });
  const post = { id: 'post_a', state: 'stale', status: 'indexed', files: [
    file('file_v', 'video', 'indexed', 'stale'), file('file_p', 'image', undefined, 'indexed'), file('file_a', 'audio', 'none'), file('file_d', 'attachment', 'failed'),
  ] };
  assert.deepEqual(idsOf(post), ['post_a', 'file_v', 'file_p', 'file_a', 'file_d']);
  assert.deepEqual(partsOf(post).filter(isLacking).map((x) => [x.id, x.kind]), [['file_v', 'image'], ['file_a', 'text']]);
  const { coverage, stale } = countUp([{ posts: [post] }]);
  assert.equal(stale, 1);
  assert.deepEqual(Object.entries(coverage).map(([k, c]) => [k, c.indexed, c.total]), [['posts', 1, 1], ['documents', 0, 1], ['notes', 1, 2], ['images', 1, 1], ['videos', 0, 1]]);
  t.mock.method(globalThis, 'fetch', async () => Response.json([
    { id: 'file_v', name: 'clip.mp4', size: 5, kind: 'video', index: 'image', notes: 2, status: 'failed', reason: 'frameUnavailable', text: { status: 'indexed' }, image: { status: 'failed', reason: 'frameUnavailable' } },
    { id: 'file_z', name: 'all.zip', size: 5, kind: 'attachment', notes: 0, status: 'none' },
  ]));
  const [video, zip] = await indexing.files('post_a');
  assert.deepEqual([video.text, video.image, video.errors.image, video.notes, video.url], ['indexed', 'failed', 'frameUnavailable', 2, '/media/file_v']);
  assert.deepEqual([zip.text, zip.image, zip.url], [undefined, undefined, null]);
});

test('choosing a model tells how much has to be indexed with it', async (t) => {
  initial();
  t.mock.method(globalThis, 'fetch', async (path) => Response.json(path === '/api/index' ? { ...overview, pending: 24 } : [{ id: 'm', name: 'Images', kind: 'image', state: 'installed', inUse: true }]));
  assert.equal((await indexing.chooseModel('m')).ok, true);
  assert.equal(await indexing.leftToDo(), 24);
  assert.equal(indexing.getSnapshot().pending, 24);
  assert.equal(indexing.getSnapshot().ready.image, 'Images');
});

test('model progress, verification and failure follow the matching download task', () => {
  initial();
  const model = { id: 'm', name: 'Text', kind: 'text', size: 120, state: 'downloading', taskId: 'job', done: 5 };
  emit('models', [model]);
  const job = { id: 'job', type: 'model-download', subject: 'Text', state: 'active', total: 120 };
  emit('tasks', [{ ...job, stage: 'verifying', done: 120 }]);
  const current = () => indexing.getSnapshot().models[0];
  assert.equal(current().progress.stage, 'verifying');
  assert.equal(current().progress.done, 120);
  emit('models', [{ ...model, state: 'incomplete', taskId: undefined }]);
  emit('tasks', [{ ...job, state: 'failed', error: 'checksum' }]);
  assert.equal(current().error, 'checksum');
  assert.equal(current().state, 'failed');
  emit('models', [{ ...model, state: 'installed', taskId: undefined, inUse: true }]);
  assert.equal(current().state, 'ready');
  assert.equal(indexing.getSnapshot().ready.text, 'Text');
});

test('GPU checklist follows tasks, installs only after prerequisites, and saves UUID choices in order', async (t) => {
  initial();
  const current = () => indexing.getSnapshot().gpu;
  const runtime = () => current().steps.at(-1);
  assert.deepEqual(current().devices, ['larger']);
  const writes = [];
  t.mock.method(globalThis, 'fetch', async (path, { body }) => {
    assert.equal(path, '/api/gpu/use');
    writes.push(JSON.parse(body));
    return Response.json({ ...gpu, ...writes.at(-1) });
  });
  await Promise.all([indexing.setGpu({ devices: ['first'] }), indexing.setGpu({ enabled: true })]);
  assert.deepEqual(writes, [{ enabled: false, devices: ['first'] }, { enabled: true, devices: ['first'] }]);
  assert.equal(current().enabled, true);
  emit('tasks', [{ id: 'check', type: 'gpu-check', state: 'active', stage: 'checking' }]);
  assert.equal(current().checking, true);
  emit('gpu', { ...gpu, installed: false, runtime: step('failed') });
  emit('tasks', []);
  assert.equal(runtime().state, 'available');
  const task = { id: 'install', type: 'gpu-install', state: 'active', stage: 'downloading', done: 90, total: 300 };
  emit('tasks', [task]);
  assert.equal(runtime().progress.done, 90);
  assert.equal(current().ready, false);
  emit('tasks', [{ ...task, state: 'failed', error: 'diskFull' }]);
  assert.equal(runtime().error, 'diskFull');
  emit('gpu', { ...gpu, installed: false, cudnn: step('failed'), runtime: step('pending') });
  assert.equal(runtime().state, 'todo');
  assert.equal(current().ready, false);
});

test('reminders come from the service and disappear on mute or reset', async (t) => {
  initial();
  t.mock.method(globalThis, 'fetch', async (path, { body }) => {
    if (path === '/api/posts/covers?limit=3') return Response.json([{ coverId: 'file_cover' }]);
    assert.equal(path, '/api/index/reminder/dismiss');
    assert.deepEqual(JSON.parse(body), { never: true });
    return Response.json(null);
  });
  const remind = (at, more) => emit('index', { ...structuredClone(overview), ...more, reminder: { at, count: true, time: true } });
  remind('now');
  const { reminder } = indexing.getSnapshot();
  assert.deepEqual(reminder.rules, ['count', 'age']);
  assert.deepEqual([reminder.waiting, reminder.unindexed], [5, 3]);         // two of them have an index, but an old one
  await new Promise((r) => setTimeout(r));
  assert.deepEqual(indexing.getSnapshot().reminder.covers, ['/media/file_cover/small']);
  remind('a moment later');                                                 // another post: the covers do not go until there are new ones
  assert.deepEqual(indexing.getSnapshot().reminder.covers, ['/media/file_cover/small']);
  // of several databases only those count that the rules applied to
  const database = (id, waiting, unindexed, last, applied) => ({ databaseId: id, waiting, unindexed, lastIndexedAt: last, schedule: {}, reminder: applied ? { at: 'now', count: true } : null });
  remind('later', { databases: [database('a', 1, 1, null, false), database('b', 4, 2, '2026-12-30T10:00:00Z', true)] });
  assert.deepEqual([indexing.getSnapshot().reminder.waiting, indexing.getSnapshot().reminder.unindexed, indexing.getSnapshot().reminder.lastIndexedAt], [4, 2, '2026-12-30T10:00:00Z']);
  assert.deepEqual(indexing.getSnapshot().each.map((d) => d.waiting), [1, 4]);
  await indexing.muteReminders();
  assert.equal(indexing.getSnapshot().settings.remindersOff, true);
  assert.equal(indexing.getSnapshot().reminder, null);
  emit('reset');
  assert.equal(indexing.getSnapshot(), null);
});
