import assert from 'node:assert/strict';
import { test } from 'node:test';
import { connections, readConnections } from '../src/data/api/connections.js';
import { emit, events } from '../src/data/api/events.js';

const x = { platformId: 'x', state: 'expired', account: { id: '7', name: 'Reader' }, authorCount: 3, progress: null };
const fanbox = { platformId: 'fanbox', state: 'disconnected', account: null, authorCount: 0, progress: null };
const stage = (stage, values) => ({ kind: 'signIn', stage, ...values });
const current = () => connections.getSnapshot()[0];

test('a late snapshot cannot replace a newer login event with a stale account', async (t) => {
  t.after(() => emit('reset'));
  const pending = Promise.withResolvers();
  t.mock.method(globalThis, 'fetch', async (path) => path === '/api/connections'
    ? pending.promise : Response.json([{ id: 'x', name: 'X' }]));
  const initial = readConnections();
  emit('connections', [{ ...x, state: 'connected', account: { id: 'new', handle: 'writer' } }]);
  pending.resolve(Response.json([x]));
  await initial;
  assert.equal(current().name, 'X');
  assert.equal(current().account, 'writer');
  assert.equal(current().state, 'connected');
});

test('login stages leave the previous account in place and progress alone does not invalidate library queries', async (t) => {
  t.after(() => emit('reset'));
  t.mock.method(globalThis, 'fetch', async (path) => {
    if (path === '/api/platforms') return Response.json([{ id: 'x', name: 'X' }, { id: 'fanbox', name: 'FANBOX' }]);
    assert.equal(path, '/api/connections');
    return Response.json([x, fanbox]);
  });
  await readConnections();
  assert.equal(current().name, 'X');
  assert.equal(current().status, 'expired');
  const changes = [];
  t.after(events.subscribe((topic) => { if (topic === 'connectionChange') changes.push(current().status); }));
  const other = { ...fanbox, progress: stage('waiting') };
  const push = (progress) => emit('connections', [{ ...x, progress }, other]);
  push(stage('preparing', { downloaded: 32, totalBytes: 0 }));
  assert.deepEqual(current().driver, { done: 32, total: 0 });
  push(stage('preparing', { downloaded: 128, totalBytes: 512 }));
  assert.deepEqual(current().driver, { done: 128, total: 512 });
  assert.equal(current().state, 'expired');
  assert.equal(current().account, 'Reader');
  assert.equal(connections.getSnapshot()[1].status, 'awaiting');
  push(stage('waiting', { windowClosed: true, expiresAt: '2026-12-28T23:00:00Z' }));
  assert.equal(current().closed, true);
  const old = current().opened;
  push(stage('waiting', { windowClosed: false, expiresAt: '2026-12-28T23:01:00Z' }));
  assert.notEqual(current().opened, old);
  assert.equal(current().closed, false);
  push(stage('closing'));
  assert.equal(current().step, 'closing');
  push(stage('account'));
  assert.equal(current().step, 'account');
  push(stage('authors', { authors: 12 }));
  push(stage('authors', { authors: 43 }));
  assert.equal(current().found, 43);
  assert.equal(current().authors, 3);
  emit('connections', [{ ...x, state: 'connected', authorCount: 43 }, other]);
  assert.equal(current().authors, 43);
  assert.equal(current().step, null);
  assert.deepEqual(changes, ['preparing', 'awaiting', 'verifying', 'connected']);
});

test('manual close confirms the current window, and only a repeated blocked stage prompts again', async (t) => {
  t.after(() => emit('reset'));
  const calls = [];
  t.mock.method(globalThis, 'fetch', async (url, { method, body }) => {
    assert.equal(body, undefined);
    calls.push(method + ' ' + url);
    return method === 'DELETE' ? Response.json(null) : Response.json({ platformId: 'x', windowOnServer: true }, { status: 202 });
  });
  assert.equal((await connections.startLogin('x')).windowOnServer, true);
  emit('connections', [{ ...x, progress: stage('waiting') }]);
  await connections.confirmLogin('x');
  const blocked = () => emit('connections', [{ ...x, progress: stage('blocked') }]);
  blocked();
  assert.equal(current().again, false);
  await connections.confirmLogin('x');
  blocked();
  assert.equal(current().again, true);
  await connections.cancelLogin('x');
  emit('connections', [x]);
  assert.equal(current().status, 'expired');
  assert.equal(current().again, false);
  await connections.disconnect('x');
  assert.deepEqual(calls, [
    'POST /api/connections/x/sign-in', 'POST /api/connections/x/sign-in/continue',
    'POST /api/connections/x/sign-in/continue', 'DELETE /api/connections/x/sign-in', 'DELETE /api/connections/x',
  ]);
});

test('refresh progress stays separate from login, including an unchanged count and a failed refresh', (t) => {
  t.after(() => emit('reset'));
  const saved = { ...x, state: 'connected' };
  emit('connections', [saved]);
  let changes = 0;
  t.after(events.subscribe((topic) => { if (topic === 'connectionChange') changes++; }));
  for (const authors of [1, 2, 3]) {
    emit('connections', [{ ...saved, progress: { kind: 'refresh', stage: 'authors', authors } }]);
    assert.equal(current().status, 'connected');
    assert.equal(current().step, null);
    assert.equal(current().progress.authors, authors);
  }
  emit('connections', [saved]);
  assert.equal(changes, 2);
  emit('connections', [{ ...saved, error: 'accountChanged' }]);
  assert.equal(current().error, 'accountChanged');
  assert.equal(current().accountId, '7');
  assert.equal(current().status, 'connected');
  emit('reset');
  assert.deepEqual(connections.getSnapshot(), []);
});
