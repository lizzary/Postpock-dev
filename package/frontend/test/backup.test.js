import assert from 'node:assert/strict';
import { test } from 'node:test';
import { backup } from '../src/data/api/backup.js';
import { emit, events } from '../src/data/api/events.js';
import { ApiError } from '../src/data/api/http.js';
import { snapshotTrouble } from '../src/data/domain/snapshots.js';
import { errorText } from '../src/i18n/errors.js';
import { labelOf, layStudio } from '../src/ui/art/land/turned.js';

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
  // the dialog stays open and says why, so that nothing is announced
  const { problem, ...result } = await backup.load('old');
  assert.deepEqual(result, { ok: false, error: 'checksum' });
  assert.equal(problem.details.id, 'load');
  assert.deepEqual(errors, []);
  assert.deepEqual(calls, [
    ['/api/snapshots/old/load', { saveBefore: true }], ['/api/snapshots/old/load', { saveBefore: false }],
  ]);
});

const about = { id: 'snap', name: 'Winter', createdAt: '2026-12-30T19:06:34Z' }, newer = { snapshot: about, version: { reason: 'newer', found: '1.4.0' } };
const say = (key, values) => (key.startsWith('backup.trouble.') ? [key.slice(15), ...Object.values(values ?? {}).filter(Boolean)].join(' ') : key === 'api.internal' ? 'internal' : key);

test('what is the matter with snapshots is the same for a request and for a task, and other errors say nothing about them', () => {
  const request = snapshotTrouble(new ApiError(422, { code: 'snapshotVersion', message: 'please update', data: newer }));
  assert.deepEqual(request, { kind: 'newer', found: '1.4.0', snapshot: about, report: 'please update' });
  assert.deepEqual(snapshotTrouble({ code: 'snapshotVersion', details: { type: 'snapshot-create', message: 'please update', data: newer } }), request);
  assert.equal(snapshotTrouble(new ApiError(422, { code: 'checksum' })).kind, 'damaged');
  assert.equal(snapshotTrouble(new ApiError(422, { code: 'checksum', data: { reason: 'access' } })).kind, 'access');
  for (const error of [null, new ApiError(500), new ApiError(507, { code: 'diskFull' }), new TypeError('fetch failed')]) assert.equal(snapshotTrouble(error), null);
});

test('an error about snapshots names the one it is about, and a download with a wrong checksum is not one', () => {
  assert.equal(errorText(say, new ApiError(422, { code: 'snapshotVersion', data: newer })), 'of Winter newer 1.4.0');
  assert.equal(errorText(say, { code: 'checksum', details: { type: 'snapshot-load' } }), 'damaged');
  assert.equal(errorText(say, { code: 'checksum', details: { type: 'model-download' } }), 'internal');
});

test('snapshots that cannot be read are not announced, whatever is asked about them', async (t) => {
  const errors = [];
  t.after(events.subscribe((topic, error) => { if (topic === 'error') errors.push(error.code); }));
  t.mock.method(globalThis, 'fetch', async (url) => (url.includes('/snapshots') ? Response.json({ code: 'snapshotVersion', data: newer }, { status: 422 }) : Response.json({ authors: [], platforms: [], overview: {} })));
  await assert.rejects(backup.overview(), { code: 'snapshotVersion' });
  await assert.rejects(backup.changes('snap'), { code: 'snapshotVersion' });
  assert.equal(snapshotTrouble((await backup.inspect('D:\\New.ppsnap')).problem).found, '1.4.0');
  assert.equal((await backup.load('snap')).problem.code, 'snapshotVersion');
  assert.deepEqual(errors, []);
  assert.equal((await backup.create('Now')).problem, undefined);
  assert.deepEqual(errors, ['snapshotVersion']);              // this one was meant to do something, and has no place of its own for it
});

test('the piece of paper the page writes on stays within the picture, and a bare canvas has none', () => {
  for (const [w, h] of [[640, 360], [560, 340], [390, 560], [360, 520]]) {
    const front = layStudio(w, h, false).canvases.at(-1), { x, y, w: wide, h: high } = labelOf(front);
    assert.ok(x - wide / 2 > 0 && x + wide / 2 < w && y - high / 2 > 0 && y + high / 2 < h, `${w} × ${h}`);
    assert.equal(layStudio(w, h, true).canvases.at(-1).label, undefined);
  }
});
