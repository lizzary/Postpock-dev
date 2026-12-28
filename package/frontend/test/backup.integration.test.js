import assert from 'node:assert/strict';
import { join } from 'node:path';
import { test } from 'node:test';
import { setTimeout } from 'node:timers/promises';
import { withBackend } from '../test-support/backend.js';
import { initializeAccess } from '../src/data/api/access.js';
import { backup } from '../src/data/api/backup.js';
import { events } from '../src/data/api/events.js';
import { request } from '../src/data/api/http.js';
import { library } from '../src/data/api/library.js';
import { readTasks, tasks } from '../src/data/api/tasks.js';

const post = (path, body) => request(path, { method: 'POST', body });
async function finish({ taskId, done }) {
  assert.ok(taskId);
  for (;;) {
    await readTasks();
    const task = tasks.getSnapshot().find((x) => x.id === taskId);
    assert.ok(task);
    if (!['queued', 'running'].includes(task.state)) {
      assert.equal(task.state, 'done', JSON.stringify(task));
      if (done) assert.ok((await done).ok);
      return task;
    }
    await setTimeout(30);
  }
}

test('Go snapshots: partial save, historical preview, undo, archive, clear and restore', {
  skip: !process.env.POSTPOCK_TEST_EXE, timeout: 30_000,
}, (t) => withBackend(t, async ({ dir }) => {
  await initializeAccess();
  const one = await post('/authors', { name: 'First', platformId: 'fanbox' });
  const two = await post('/authors', { name: 'Second', platformId: 'x' });
  const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=', 'base64');
  const uploaded = await fetch('/api/uploads?name=cover.png', { method: 'POST', body: png });
  const article = await post('/authors/' + one.id + '/posts', {
    title: 'Picture', body: [{ type: 'image', fileId: (await uploaded.json()).id }],
  });
  await finish(article);
  const before = await backup.overview();
  assert.equal(before.dbPath, join(dir, 'data'));
  assert.ok(before.estimatedBytes >= png.length);
  assert.equal(before.pending.authors.length, 2);
  assert.equal(before.working.files.items[0].name, 'cover.png');
  assert.equal(before.working.groups[0].items[0].inLibrary, true);
  assert.match(before.working.groups[0].items[0].cover, /^\/media\/file_/);
  await finish(await backup.create(' Pictures ', [one.id]));
  const partial = await backup.overview();
  assert.deepEqual(partial.pending.authors, [{ id: two.id, changes: 1 }]);
  assert.deepEqual(partial.snapshots[0].totals, { authors: 1, posts: 1 });
  await finish(await backup.create('All', [two.id]));
  const complete = await backup.overview();
  assert.deepEqual(complete.snapshots.map((x) => x.name), ['Pictures', 'All']);
  assert.equal(complete.pending.total, 0);
  assert.equal(complete.head, complete.snapshots[1].id);
  assert.ok(complete.storage);
  const ids = complete.snapshots.map((x) => x.id);
  const { path } = await finish(await backup.exportTo({ ids, dir }));
  const archive = await backup.inspect(path);
  assert.equal(archive.name, 'PostPock.ppsnap');
  assert.ok(archive.snapshots.every((x) => x.present));
  assert.deepEqual(await backup.remove(complete.head), { ok: true, erased: false });
  assert.equal((await backup.overview()).head, partial.head);
  assert.ok((await backup.restore(complete.head)).ok);
  assert.equal((await backup.overview()).head, complete.head);
  await library.deleteAuthor(one.id);
  const historical = await backup.changes(partial.head);
  assert.equal(historical.groups[0].items[0].name, 'Picture');
  assert.equal(historical.groups[0].items[0].inLibrary, false);
  assert.equal((await fetch(partial.snapshots[0].previews[0])).status, 200);
  await backup.remove(complete.head);
  assert.equal((await backup.remove(partial.head)).error, 'last');
  assert.deepEqual(await backup.remove(partial.head, { last: true }), { ok: true, erased: true });
  assert.equal((await backup.overview()).storage, 0);
  assert.equal((await backup.restore(complete.head)).ok, false);
  assert.ok((await backup.inspect(path)).snapshots.every((x) => !x.present));
  await finish(await backup.importFrom(path, ids));
  const imported = await backup.overview();
  assert.equal(imported.head, null);
  assert.ok(imported.snapshots.every((x) => x.source === 'imported'));
  assert.equal(await library.post(article.postId), null);
  const progress = [], resets = [];
  t.after(events.subscribe((topic) => { if (topic === 'reset') resets.push(topic); }));
  const loaded = await backup.load(partial.head, { saveFirst: true, onProgress: (task) => progress.push(task.state) });
  assert.ok(loaded.ok);
  assert.equal(progress.at(-1), 'done');
  assert.deepEqual(resets, ['reset']);
  assert.equal((await library.post(article.postId)).title, 'Picture');
  const restored = await backup.overview();
  assert.equal(restored.head, partial.head);
  assert.equal(restored.snapshots.length, 3);
}));
