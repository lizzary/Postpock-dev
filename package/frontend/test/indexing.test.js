import assert from 'node:assert/strict';
import { afterEach, test } from 'node:test';
import { emit } from '../src/data/api/events.js';
import { indexing } from '../src/data/api/indexing.js';

const step = (status) => ({ status, required: 'v1' });
const gpu = {
  adapters: [{ uuid: 'first', available: true, memory: 8 }, { uuid: 'larger', available: true, memory: 16 }],
  installed: true, enabled: false, devices: [], downloadBytes: 300,
  driver: step('passed'), cuda: step('passed'), cudnn: step('passed'), runtime: step('passed'),
};
const overview = {
  total: 4, indexed: 1, unindexed: 3,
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

test('reminders come from the library and disappear on mute or library reset', async (t) => {
  initial();
  t.mock.method(globalThis, 'fetch', async (path, { body }) => {
    if (path === '/api/posts/covers?limit=3') return Response.json([{ coverId: 'file_cover' }]);
    assert.equal(path, '/api/index/reminder/dismiss');
    assert.deepEqual(JSON.parse(body), { never: true });
    return Response.json(null);
  });
  emit('index', { ...structuredClone(overview), reminder: { at: 'now', count: true, time: true } });
  assert.deepEqual(indexing.getSnapshot().reminder.rules, ['count', 'age']);
  await indexing.muteReminders();
  assert.equal(indexing.getSnapshot().settings.remindersOff, true);
  assert.equal(indexing.getSnapshot().reminder, null);
  emit('reset');
  assert.equal(indexing.getSnapshot(), null);
});
