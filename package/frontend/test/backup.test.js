import assert from 'node:assert/strict';
import { test } from 'node:test';
import { backup } from '../src/data/api/backup.js';
import { emit, events } from '../src/data/api/events.js';

test('snapshot removal only sends confirmation after last, and handles a newly added snapshot', async (t) => {
  const replies = [[409, { code: 'last' }], [503, { code: 'busy' }], [200, { cleared: false }], [404, { code: 'notFound' }]];
  const seen = [], errors = [];
  t.after(events.subscribe((topic, error) => { if (topic === 'error') errors.push(error); }));
  t.mock.method(globalThis, 'fetch', async (url, { method }) => {
    seen.push([method, url]);
    const [status, result] = replies.shift();
    return Response.json(result, { status });
  });
  assert.deepEqual(await backup.remove('a'), { ok: false, error: 'last' });
  assert.deepEqual(await backup.remove('a', { last: true }), { ok: false, error: 'busy' });
  assert.deepEqual(await backup.remove('a', { last: true }), { ok: true, erased: false });
  assert.deepEqual(await backup.restore('a'), { ok: false, error: 'notFound' });
  assert.deepEqual(seen, [
    ['DELETE', '/api/snapshots/a'], ['DELETE', '/api/snapshots/a?confirm=true'],
    ['DELETE', '/api/snapshots/a?confirm=true'], ['POST', '/api/snapshots/a/restore'],
  ]);
  assert.deepEqual(errors, []);
});

test('a failed archive inspection can be retried, and import is limited to the confirmed IDs', async (t) => {
  const path = 'D:\\Archive\\Photos.ppsnap', calls = [];
  t.mock.method(globalThis, 'fetch', async (url, options) => {
    calls.push([url, JSON.parse(options.body)]);
    if (calls.length === 1) return Response.json({ code: 'invalid' }, { status: 400 });
    if (calls.length === 2) return Response.json([{ id: 'one', exists: true }, { id: 'two', exists: false }]);
    emit('tasks', [{ id: 'import', state: 'done' }]);
    return Response.json({ taskId: 'import' }, { status: 202 });
  });
  assert.equal((await backup.inspect(path)).error, 'invalid');
  const inspected = await backup.inspect(path);
  assert.equal(inspected.name, 'Photos.ppsnap');
  const fresh = inspected.snapshots.filter((x) => !x.present).map((x) => x.id);
  const accepted = await backup.importFrom(inspected.path, fresh);
  assert.ok((await accepted.done).ok);
  assert.deepEqual(calls.at(-1), ['/api/snapshots/import', { path, ids: ['two'] }]);
});

test('snapshot load follows its own task until reset and never retries a failed restore', async (t) => {
  const calls = [], stages = [], errors = [], started = Promise.withResolvers();
  t.after(events.subscribe((topic, error) => { if (topic === 'error') errors.push(error.code); }));
  t.mock.method(globalThis, 'fetch', async (url, options) => {
    calls.push([url, JSON.parse(options.body)]);
    return Response.json({ taskId: 'load' }, { status: 202 });
  });
  const report = (state, stage, error) => emit('tasks', [{ id: 'load', state, stage, error }]);
  report('queued', '');
  const load = backup.load('old', { saveFirst: true, onProgress: (p) => { stages.push(p.stage); started.resolve(); } });
  await started.promise;
  report('active', 'verifying');
  report('active', 'loading');
  emit('reset');
  assert.deepEqual(await load, { ok: false, error: 'AbortError' });
  assert.deepEqual(stages, ['', 'verifying', 'loading']);
  assert.deepEqual(errors, []);
  report('failed', 'verifying', 'checksum');
  assert.deepEqual(await backup.load('old'), { ok: false, error: 'checksum' });
  assert.deepEqual(errors, ['checksum']);
  assert.deepEqual(calls, [
    ['/api/snapshots/old/load', { saveBefore: true }], ['/api/snapshots/old/load', { saveBefore: false }],
  ]);
});
