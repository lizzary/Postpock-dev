import assert from 'node:assert/strict';
import { test } from 'node:test';
import { emit, events } from '../src/data/api/events.js';
import { importing } from '../src/data/api/importing.js';

const author = { id: 'author_1', platformId: 'x' };
const files = [{ path: 'C:\\a.md' }, { path: 'C:\\sub\\b.md' }, { path: 'C:\\c.md' }];

/** Accepts every import as task_1, task_2… → { sent, heard } */
function service(t) {
  const sent = [], heard = [];
  t.mock.method(globalThis, 'fetch', async (url, { body }) => {
    sent.push([url, JSON.parse(body)]);
    return Response.json({ taskId: 'task_' + sent.length }, { status: 202 });
  });
  const stop = events.subscribe((topic, data) => { if (['import', 'importDone', 'library', 'error'].includes(topic)) heard.push([topic, data]); });
  t.after(() => { stop(); emit('reset'); });
  return { sent, heard };
}
const settled = () => new Promise((resolve) => setImmediate(resolve));

test('an import names its files once, and tells which became posts and which did not', async (t) => {
  const { sent, heard } = service(t);
  assert.equal(await importing.start(author, files), 'task_1');
  assert.deepEqual(sent[0], ['/api/posts/import', { platformId: 'x', authorId: 'author_1', paths: files.map((f) => f.path) }]);
  assert.deepEqual(heard, [['import', { taskId: 'task_1' }]]);
  const task = { id: 'task_1', type: 'import', state: 'active', imports: [{ postId: 'post_1' }] };
  emit('tasks', [task]);
  await settled();
  assert.equal(heard.length, 1);
  Object.assign(task, { state: 'done', result: { saved: 2, failed: 1 }, imports: [{ postId: 'post_1' }, { name: 'b.md', reason: 'notFound' }, { postId: 'post_3' }] });
  emit('tasks', [task]);
  await settled();
  assert.deepEqual(heard.slice(1), [
    ['library', { postIds: ['post_1', 'post_3'], authorIds: ['author_1'] }],
    ['importDone', { taskId: 'task_1', author, posts: ['post_1', 'post_3'], failed: 1 }],
  ]);

  const { rows, again } = importing.failures(task);
  assert.deepEqual(rows, [{ name: 'b.md', reason: 'notFound', file: files[1] }]);
  await again();
  assert.deepEqual(sent[1][1].paths, [files[1].path]);
  // Another device sees the same task, but only knows the name of the file.
  emit('reset');
  assert.deepEqual(importing.failures(task), { rows: [{ name: 'b.md', reason: 'notFound', file: undefined }], again: null });
});

test('an import without a single post has a reason for each file instead of a general error, and stopping one says nothing', async (t) => {
  const { heard } = service(t);
  await importing.start(author, files.slice(0, 1));
  emit('tasks', [{ id: 'task_1', type: 'import', state: 'failed', error: 'nothingSaved', result: { saved: 0, failed: 1 }, imports: [{ name: 'a.md', reason: 'invalidMarkdown' }] }]);
  await settled();
  assert.deepEqual(heard.slice(1), [['importDone', { taskId: 'task_1', author, posts: [], failed: 1 }]]);
  heard.length = 0;
  await importing.start(author, files);
  emit('tasks', [{ id: 'task_2', type: 'import', state: 'canceled', result: { saved: 0, failed: 0 } }]);
  await settled();
  assert.deepEqual(heard, [['import', { taskId: 'task_2' }]]);
});

test('searching a folder passes its path on as it is', async (t) => {
  const found = { files: [], truncated: false };
  const fetch = t.mock.method(globalThis, 'fetch', async () => Response.json(found));
  assert.deepEqual(await importing.find('C:\\文章 100%&'), found);
  assert.equal(new URL(fetch.mock.calls[0].arguments[0], 'http://x').searchParams.get('path'), 'C:\\文章 100%&');
});
