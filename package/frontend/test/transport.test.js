import { test } from 'node:test';
import assert from 'node:assert/strict';
import { connectEvents, emit, events } from '../src/data/api/events.js';
import { request } from '../src/data/api/http.js';
import { fileUrl, previewUrl } from '../src/data/api/files.js';
import { tasks, readTasks, waitTask } from '../src/data/api/tasks.js';
import { errorText } from '../src/i18n/errors.js';
import zh from '../src/i18n/zh-CN.js';
import en from '../src/i18n/en.js';

test('the client preserves problem data and distinguishes a wrong password from an expired session', async (t) => {
  const seen = [];
  const off = events.subscribe((topic) => seen.push(topic));
  t.after(off);
  t.mock.method(globalThis, 'fetch', async (url, opts) => {
    assert.equal(opts.credentials, 'same-origin');
    assert.equal(url.startsWith('/api/'), true);
    return Response.json({ code: 'unauthorized', message: 'Not for display' }, { status: 401 });
  });
  await assert.rejects(request('/session', { method: 'POST', body: { password: 'bad' }, quiet: true }), { code: 'unauthorized' });
  await assert.rejects(request('/access/password', { method: 'PUT', quiet: ['unauthorized'] }), { status: 401 });
  await assert.rejects(request('/home'), { code: 'unauthorized', status: 401 });
  assert.deepEqual(seen, ['unauthorized']);
  // a folder on a network is not a failed connection, although both are called that
  for (const [reason, text] of [['access', (dict) => dict.api.access], ['network', (dict) => dict.databases.reasons.network]]) {
    globalThis.fetch.mock.mockImplementation(async () => Response.json({
      code: 'invalid', fields: ['path'], data: { reason }, message: 'Not for display',
    }, { status: 400 }));
    await assert.rejects(request('/host/folders?path=x'), (error) => {
      assert.deepEqual(error.fields, ['path']);
      for (const dict of [zh, en]) {
        const translate = (key) => key.split('.').reduce((o, part) => o?.[part], dict) ?? key;
        assert.equal(errorText(translate, error), text(dict));
      }
      return true;
    });
  }
  assert.deepEqual(seen, ['unauthorized', 'error', 'error']);
});

test('a reset discards a late successful response, even if the transport could not be aborted', async (t) => {
  const late = Promise.withResolvers();
  t.mock.method(globalThis, 'fetch', () => late.promise);
  const pending = request('/home');
  emit('reset');
  late.resolve(Response.json({ authors: ['old database'] }));
  await assert.rejects(pending, { name: 'AbortError' });
});

test('only one active event stream, exponential reconnect, pause while hidden and fresh snapshots after resume', async (t) => {
  const streams = [], received = [];
  const off = events.subscribe((topic, data) => received.push([topic, data]));
  class Source extends EventTarget {
    constructor(url) {
      super();
      assert.equal(url, '/api/events');
      streams.push(this);
    }
    close() { this.closed = true; }
    send(type, data) { this.dispatchEvent(new MessageEvent(type, { data: JSON.stringify(data) })); }
  }
  Object.assign(globalThis, { EventSource: Source, document: new EventTarget(), window: new EventTarget() });
  t.mock.timers.enable({ apis: ['setTimeout'] });
  let probes = 0;
  const stop = connectEvents(async () => {
    if (++probes === 1) throw new Error('offline');
    return true;
  });
  t.after(() => {
    stop();
    off();
    delete globalThis.EventSource;
    delete globalThis.document;
    delete globalThis.window;
  });
  streams[0].send('library', { postIds: ['post_1'] });
  streams[0].onerror();
  streams[0].send('tasks', []);
  assert.ok(streams[0].closed);
  t.mock.timers.tick(1000);
  await Promise.resolve();
  t.mock.timers.tick(1999);
  assert.equal(streams.length, 1);
  t.mock.timers.tick(1);
  await Promise.resolve();
  assert.equal(streams.length, 2);
  streams[1].onopen();
  document.hidden = true;
  document.dispatchEvent(new Event('visibilitychange'));
  t.mock.timers.tick(60_000);
  assert.ok(streams[1].closed);
  document.hidden = false;
  document.dispatchEvent(new Event('visibilitychange'));
  await Promise.resolve();
  assert.equal(streams.length, 3);
  streams[2].send('settings', { theme: 'dark' });
  assert.deepEqual(received, [['library', { postIds: ['post_1'] }], ['settings', { theme: 'dark' }]]);
  stop();
  assert.ok(streams[2].closed);
});

test('an already completed file edit is reported once, even when it beats the 202 response', async (t) => {
  const results = [];
  const off = events.subscribe((topic, data) => { if (topic === 'ingestDone') results.push(data); });
  t.after(off);
  const task = { id: 't1', type: 'ingest', postId: 'p', state: 'done' };
  emit('tasks', [task]);
  emit('ingest', { taskId: 't1', postId: 'p', editing: true });
  emit('tasks', [task]);
  await Promise.resolve();
  assert.equal(results.length, 1);
  assert.equal(results[0].code, null);
  assert.equal(results[0].postId, 'p');
});

test('task progress, failure, cancellation, history disappearing in another tab, and reset', async (t) => {
  const progress = [];
  const task = { id: 'new', state: 'active', authorId: 'a', author: 'Writer', stage: 'writing', done: 8, total: 12 };
  const failed = waitTask('new', (x) => progress.push(x.done));
  emit('tasks', [task]);
  const [row] = tasks.getSnapshot();
  assert.equal(row.state, 'running');
  assert.equal(row.authors[0].id, 'a');
  assert.equal(row.processed, 8);
  emit('tasks', [{ ...task, state: 'failed', error: 'diskFull' }]);
  await assert.rejects(failed, { code: 'diskFull' });
  assert.deepEqual(progress, [8, 8]);
  const paths = [];
  t.mock.method(globalThis, 'fetch', async (url, opts) => {
    paths.push([opts.method, url]);
    return Response.json(opts.method === 'GET' ? [] : null);
  });
  const missing = waitTask('gone');
  await readTasks();
  await assert.rejects(missing, { code: 'notFound' });
  await tasks.cancel('running');
  await tasks.clearHistory();
  assert.deepEqual(paths.filter(([method]) => method !== 'GET'), [['POST', '/api/tasks/running/cancel'], ['DELETE', '/api/tasks/history']]);
  const pending = waitTask('next');
  emit('reset');
  await assert.rejects(pending, { name: 'AbortError' });
  assert.deepEqual(tasks.getSnapshot(), []);
});

test('preview size thresholds preserve editor previews and original file URLs', () => {
  assert.equal(fileUrl('file_1'), '/media/file_1');
  assert.deepEqual([400, 401, 800, 801, 2200].map((px) => previewUrl(fileUrl('file_1'), px).split('/').pop()),
    ['small', 'medium', 'medium', 'large', 'large']);
  for (const url of ['default:tide', '/api/uploads/upload_1/preview', '/media/file_1/medium', null]) assert.equal(previewUrl(url, 64), url);
});
