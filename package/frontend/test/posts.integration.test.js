import assert from 'node:assert/strict';
import { test } from 'node:test';
import { mkdir } from 'node:fs/promises';
import { join } from 'node:path';
import { setTimeout } from 'node:timers/promises';
import { withBackend } from '../test-support/backend.js';
import { request } from '../src/data/api/http.js';
import { library } from '../src/data/api/library.js';
import { media, multimediaView } from '../src/data/api/media.js';
import { findTitles } from '../src/data/api/posts.js';
import { readTasks, tasks } from '../src/data/api/tasks.js';
import { importFile, releaseImage } from '../src/data/api/uploads.js';

// Node has File and fetch but no XMLHttpRequest. Forward the original bytes to
// the same test server as every other request, without fabricating responses.
class Upload {
  upload = {};
  open(method, path) { this.method = method; this.path = path; }
  async send(body) {
    const response = await fetch(this.path, { method: this.method, body });
    this.status = response.status;
    this.response = await response.json();
    this.onload();
    this.onloadend();
  }
}

async function finish({ taskId }) {
  for (;;) {
    await readTasks();
    const task = tasks.getSnapshot().find((item) => item.id === taskId);
    assert.ok(task, 'task is tracked by the Go scheduler');
    if (!['queued', 'running'].includes(task.state)) {
      assert.equal(task.state, 'done', JSON.stringify(task));
      return;
    }
    await setTimeout(40);
  }
}

test('Go service: preview access follows the current database and ends on discard or reopen', {
  skip: !process.env.POSTPOCK_TEST_EXE, timeout: 30_000,
}, (t) => withBackend(t, async ({ dir }) => {
  const other = join(dir, 'other');
  await mkdir(other);
  const upload = async () => {
    const data = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=', 'base64');
    const response = await fetch('/api/uploads?name=image.png', { method: 'POST', body: data });
    return '/api/uploads/' + (await response.json()).id;
  };
  const discarded = await upload();
  assert.equal((await fetch(discarded, { method: 'DELETE' })).status, 200);
  assert.equal((await fetch(discarded + '/preview')).status, 404);
  const url = await upload() + '/preview';
  assert.equal((await fetch(url, { method: 'HEAD' })).status, 200);
  for (const path of [other, join(dir, 'data')]) {
    await request('/database', { method: 'PUT', body: { path } });
    assert.equal((await fetch(url)).status, 404);
  }
}));

test('Go service: article files, view data, conflict recovery and file edits', {
  skip: !process.env.POSTPOCK_TEST_EXE, timeout: 30_000,
}, async (t) => withBackend(t, async () => {
  globalThis.XMLHttpRequest = Upload;
  t.after(() => { delete globalThis.XMLHttpRequest; });
  const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=', 'base64');
  const picture = await importFile(new File([png], '画 #1.png', { type: 'image/png' }));
  assert.equal(picture.kind, 'image');
  assert.equal(picture.width, 1);
  assert.equal(picture.url, `/api/uploads/${picture.id}/preview`);
  const preview = await fetch(picture.url);
  assert.equal(preview.headers.get('cache-control'), 'no-store');
  assert.deepEqual(Buffer.from(await preview.arrayBuffer()), png);
  const attachment = await importFile(new File(['sample'], '文档 & notes.txt', { type: 'text/plain' }));
  assert.equal(attachment.kind, 'attachment');
  assert.equal((await fetch(attachment.url)).status, 404);
  const { id: authorId } = await request('/authors', { method: 'POST', body: { platformId: 'fanbox', name: 'Writer' } });
  const accepted = await library.createPost(authorId, {
    title: 'Blue garden', subtitle: 'Library test', publishedAt: '2026-12-01T12:00',
    blocks: [
      { type: 'heading', level: 2, children: [{ text: 'Part 1', bold: true }] },
      { type: 'image', fileId: picture.id, url: picture.url, caption: 'Photo' },
      { type: 'quote', blocks: [{ type: 'paragraph', children: [{ text: 'Example', href: 'https://example.org/' }] }] },
      { type: 'file', fileId: attachment.id, url: attachment.url },
    ],
  });
  releaseImage(picture.url);
  releaseImage(attachment.url);
  await finish(accepted);
  assert.equal((await fetch(picture.url)).status, 404);
  const id = accepted.postId;
  const original = await library.post(id);
  assert.equal(original.author.name, 'Writer');
  assert.equal(original.platform.id, 'fanbox');
  assert.equal(original.blocks[1].file.url, original.cover.url);
  assert.equal(original.blocks[2].blocks[0].children[0].href, 'https://example.org/');
  assert.equal(original.blocks[3].file.name, '文档 & notes');
  assert.equal((await fetch(original.cover.url + '/small')).status, 200);
  assert.equal((await fetch(original.blocks[3].file.url)).headers.get('content-type'), 'application/octet-stream');
  assert.equal((await findTitles('garden'))[0].id, id);

  const lightbox = await media.find({ postId: id });
  assert.deepEqual(lightbox.ids, [original.cover.id]);
  assert.deepEqual(lightbox.starts, [0]);
  const [item] = await media.items(lightbox.ids);
  assert.equal(item.url, original.cover.url);
  assert.equal(item.author.name, 'Writer');
  assert.equal((await fetch(item.preview)).status, 200);
  // a text box beside the picture and a stroke across its border stay where they were put
  const marks = [{ pen: 'red', width: 0.01, points: [-0.1, 0.4, 1.2, 0.5] }];
  await media.saveNotes(item.id, [{ text: 'Notes on the garden', x: -0.2, y: 1.3, marks }]);
  const [kept] = (await media.items([item.id]))[0].notes;
  assert.deepEqual([kept.x, kept.y], [-0.2, 1.3]);
  assert.equal(kept.marks[0].pen, 'red');
  assert.deepEqual(kept.marks[0].points, marks[0].points);
  assert.deepEqual((await media.find({ authors: [authorId], noted: true })).ids, lightbox.ids);
  assert.equal((await media.pick({}, { count: 1, seed: 37 }))[0].id, item.id);
  assert.deepEqual((await media.saveNotes(item.id, [])).notes, []);
  await multimediaView.save('author:' + authorId, { columns: 6 });
  assert.equal((await multimediaView.get('author:' + authorId)).columns, 6);

  const one = await fetch((await media.download([item.id])).url);
  assert.match(one.headers.get('content-disposition'), /attachment/);
  assert.deepEqual(Buffer.from(await one.arrayBuffer()), png);
  const bundle = await fetch((await media.download([id, item.id])).url);
  assert.equal(bundle.headers.get('content-type'), 'application/zip');
  assert.equal(Buffer.from(await bundle.arrayBuffer()).readUInt32LE(), 0x04034b50);

  const edited = await library.updatePost(id, { revision: original.revision, title: 'First change' });
  assert.equal(edited.revision, original.revision + 1);
  assert.equal(edited.blocks.length, 4);
  const cover = await importFile(new File([png], 'Cover.png'));
  assert.equal(cover.possibleDuplicate, true);
  const patch = { revision: original.revision, title: 'Final change', cover };
  await assert.rejects(library.updatePost(id, patch), { code: 'conflict' });
  assert.equal((await library.post(id)).title, 'First change');
  const pending = await library.updatePost(id, { ...patch, revision: edited.revision });
  await finish(pending);
  assert.equal(await pending.done, null);
  releaseImage(cover.url);
  const saved = await library.post(id);
  assert.equal(saved.title, 'Final change');
  assert.notEqual(saved.cover.id, original.cover.id);
  const reset = await library.updatePost(id, { revision: saved.revision, cover: null });
  assert.equal(reset.cover.id, original.cover.id);
  const other = await library.createPost(authorId, { title: 'Links', publishedAt: '2026-12-02T12:00', blocks: [{ type: 'linkCard', postId: id }] });
  await finish(other);
  const linked = await library.post(other.postId);
  assert.equal(linked.blocks[0].title, 'Final change');
  assert.equal(linked.older.id, id);
  assert.equal((await library.post(id)).newer.id, other.postId);
}));
