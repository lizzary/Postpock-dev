import assert from 'node:assert/strict';
import { test } from 'node:test';
import { emit } from '../src/data/api/events.js';
import { sync } from '../src/data/api/sync.js';
import { daysOf } from '../src/data/domain/listRange.js';

test('a directory is reread after refresh even when the account count stayed the same', async (t) => {
  t.after(() => emit('reset'));
  const connection = { platformId: 'x', account: { id: '7', name: 'Reader' }, state: 'connected', authorCount: 1 };
  const refresh = (authors) => emit('connections', [{ ...connection, progress: { kind: 'refresh', stage: 'authors', authors } }]);
  let remote = '20', reads = 0;
  t.mock.method(globalThis, 'fetch', async (url, options) => {
    if (url === '/api/authors') return Response.json([]);
    if (url === '/api/sync/scope') return Response.json([{ id: 'x', name: 'X', authors: [] }]);
    if (url === '/api/connections/x/authors/refresh') {
      assert.equal(options.method, 'POST');
      assert.equal(options.body, undefined);
      return Response.json({ platformId: 'x' }, { status: 202 });
    }
    assert.equal(url, '/api/connections/x/authors');
    reads++;
    return Response.json([{ id: remote, handle: 'name', inLibrary: false }]);
  });
  emit('connections', [connection]);
  assert.equal((await sync.scope()).authors[0].remoteId, '20');
  assert.equal((await sync.refreshAuthors('x')).platformId, 'x');
  refresh(0);
  assert.ok((await sync.scope()).platforms[0].refreshing);
  const before = reads;
  refresh(1);
  await sync.scope();
  assert.equal(reads, before);
  remote = '21';
  emit('connections', [connection]);
  assert.equal((await sync.scope()).authors[0].remoteId, '21');
  assert.equal(reads, before + 1);
  emit('reset');
  assert.deepEqual((await sync.scope()).authors, []);
});

test('fetching lists asks for everything unless it is given a range, and never sends an open end', async (t) => {
  const calls = [];
  t.mock.method(globalThis, 'fetch', async (url, { body }) => {
    if (url === '/api/tasks') return Response.json([]);
    calls.push([url, JSON.parse(body)]);
    return Response.json({ taskIds: ['a'] }, { status: 202 });
  });
  const authorIds = ['one', 'two'];
  await sync.fetchLists(authorIds);
  await sync.fetchLists(authorIds, { sinceLastSync: true });
  await sync.fetchLists(authorIds, daysOf('d7', '2026-12-28'));
  await sync.fetchLists(authorIds, { from: '2025-03-03', to: '2025-03-12' });
  assert.deepEqual(calls, [
    ['/api/sync/lists', { authorIds }],
    ['/api/sync/lists', { authorIds, sinceLastSync: true }],
    ['/api/sync/lists', { authorIds, from: '2026-12-22' }],
    ['/api/sync/lists', { authorIds, from: '2025-03-03', to: '2025-03-12' }],
  ]);
});

test('saving and updating share identities, and only updating can ask for the original again', async (t) => {
  const calls = [];
  t.mock.method(globalThis, 'fetch', async (url, { method, body }) => {
    if (url === '/api/tasks') return Response.json([]);
    calls.push([url, method, JSON.parse(body)]);
    return Response.json({ taskIds: ['a', 'b'] }, { status: 202 });
  });
  const first = { authorId: 'one', remoteId: '42' }, second = { authorId: 'two', remoteId: '42' };
  const selected = [{ ...first, modified: {}, title: 'Local' }, second];
  const { taskIds } = await sync.save(selected);
  assert.deepEqual(taskIds, ['a', 'b']);
  await sync.fetchUpdates(selected);
  await sync.fetchUpdates([selected[0]], { restore: true });
  assert.deepEqual(calls, [
    ['/api/sync/runs', 'POST', { items: [first, second] }],
    ['/api/sync/updates', 'POST', { items: [first, second] }],
    ['/api/sync/updates', 'POST', { items: [{ ...first, restore: true }] }],
  ]);
});

const first = { authorId: 'one', remoteId: '42' };
const second = { authorId: 'two', remoteId: '42' };
const intent = (key) => sync.pending.getSnapshot().get(key)?.ignored;

test('ignore sends only identity pairs and undo reverses only the changes the service reported', async (t) => {
  t.after(() => emit('reset'));
  const calls = [];
  t.mock.method(globalThis, 'fetch', async (path, { method, body }) => {
    calls.push([path, method, JSON.parse(body)]);
    return Response.json({ changed: [second] });
  });
  const selected = [first, { ...second, title: 'New', status: 'unsynced' }];
  const operation = sync.ignore(selected, true);
  assert.equal(intent('one:42'), true);
  assert.equal(intent('two:42'), true);
  const saved = await operation;
  assert.deepEqual(saved.changed, [selected[1]]);
  await saved.undo();
  assert.equal(intent('two:42'), false);
  assert.deepEqual(calls, [
    ['/api/sync/ignored', 'PUT', { ignored: true, items: [first, second] }],
    ['/api/sync/ignored', 'PUT', { ignored: false, items: [second] }],
  ]);
});

test('rapid ignore, unignore and sync use click order, including stale reads and a failed write', async (t) => {
  t.after(() => emit('reset'));
  const start = Promise.withResolvers(), reply = Promise.withResolvers();
  const calls = [];
  t.mock.method(globalThis, 'fetch', async (path, { body }) => {
    if (path.startsWith('/api/sync/lists?')) return Response.json([
      { authorId: 'one', items: [{ remoteId: '42', ignored: false, status: 'unsynced' }] },
    ]);
    if (path === '/api/tasks') return Response.json([]);
    if (path === '/api/sync/runs') {
      calls.push('sync');
      return Response.json({ taskIds: ['a'] }, { status: 202 });
    }
    calls.push(JSON.parse(body).ignored);
    if (calls.length === 1) { start.resolve(); return reply.promise; }
    return Response.json({ changed: [first] });
  });
  const failed = sync.ignore([first, second], true);
  await start.promise;
  const next = sync.ignore([first], false);
  const sent = sync.save([first]);
  const stale = await sync.lists(['one']);
  assert.deepEqual(calls, [true]);
  assert.equal(intent('one:42'), false);
  reply.resolve(Response.json({ code: 'busy' }, { status: 409 }));
  await assert.rejects(failed, { code: 'busy' });
  await Promise.all([next, sent]);
  assert.deepEqual(calls, [true, false, 'sync']);
  assert.equal(intent('two:42'), undefined);
  sync.acknowledge(stale);
  assert.equal(intent('one:42'), false);
  sync.acknowledge(await sync.lists(['one']));
  assert.equal(sync.pending.getSnapshot().size, 0);
});

test('a database switch clears optimistic flags and discards queued work and old undo actions', async (t) => {
  const calls = [];
  const start = Promise.withResolvers(), reply = Promise.withResolvers();
  t.mock.method(globalThis, 'fetch', async (path, { body }) => {
    calls.push(JSON.parse(body));
    if (calls.length === 1) return Response.json({ changed: [first] });
    start.resolve();
    return reply.promise;
  });
  const saved = await sync.ignore([first], true);
  const active = sync.ignore([second], true);
  await start.promise;
  const queued = sync.ignore([second], false);
  emit('reset');
  reply.resolve(Response.json({ changed: [second] }));
  await assert.rejects(active, { name: 'AbortError' });
  assert.equal(await queued, null);
  assert.equal(await saved.undo(), null);
  assert.equal(sync.pending.getSnapshot().size, 0);
  assert.equal(calls.length, 2);
});
