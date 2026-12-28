import assert from 'node:assert/strict';
import { test } from 'node:test';
import { emit, events } from '../src/data/api/events.js';
import { postInput, presentPost } from '../src/data/api/postBody.js';
import { createPost, findTitles, post, updatePost } from '../src/data/api/posts.js';
import { importFile, releaseImage } from '../src/data/api/uploads.js';

const wire = (value) => JSON.parse(JSON.stringify(value));

test('post bodies keep source links apart from derived titles and preserve nested runs, captions and posters', () => {
  const link = { url: 'https://x.com/post/status/5', platformId: 'x', remoteId: '5' };
  const internal = { kind: 'internal', postId: 'post_5', title: 'Newest title', coverId: 'file_5' };
  const raw = {
    title: 'Article', authorId: 'a', coverId: 'file_1', language: 'zh', subtitle: '', revision: 4,
    files: [
      { id: 'file_1', extension: 'PNG', kind: 'image', role: 'image', size: 80 },
      { id: 'file_2', extension: 'mp4', kind: 'video', role: 'video', size: 320, durationMs: 12600 },
      { id: 'file_3', extension: 'png', kind: 'image', role: 'videoCover', size: 32 },
      { id: 'file_4', extension: 'png', kind: 'image', role: 'linkImage', size: 50 },
      { id: 'file_6', extension: 'avif', kind: 'attachment', role: 'attachment', size: 20 },
    ],
    body: [
      { type: 'quote', children: [{ type: 'orderedList', children: [
        { type: 'paragraph', runs: [{ text: 'Hello', bold: true, size: 20, link }] },
        { type: 'unorderedList', children: [{ type: 'paragraph', runs: [{ text: 'world' }] }] },
      ] }] },
      { type: 'image', fileId: 'file_1', description: 'caption' },
      { type: 'video', fileId: 'file_2', posterId: 'file_3' },
      { type: 'linkCard', fileId: 'file_4', title: 'Original title', link },
      { type: 'linkCard', link: { postId: 'post_9' } },
      { type: 'file', fileId: 'file_6' },
    ],
    links: [internal, internal, { kind: 'missing' }],
  };
  const detail = presentPost(raw, { id: 'a', platformId: 'x', platform: { id: 'x' } });
  assert.deepEqual(detail.counts, { images: 1, videos: 1, audio: 0, files: 1 });
  assert.equal(detail.size, 420);
  assert.equal(detail.cover.url, '/media/file_1');
  const [quote, image, video, card, missing, attachment] = detail.blocks;
  assert.equal(quote.blocks[0].items[0][0].children[0].postId, 'post_5');
  assert.equal(image.caption, 'caption');
  assert.equal(video.file.duration, 12.6);
  assert.equal(video.file.poster, '/media/file_3');
  assert.equal(card.image, '/media/file_5');
  assert.equal(card.title, 'Newest title');
  assert.equal(missing.missing, true);
  assert.equal(attachment.file.kind, 'attachment');
  const blocks = detail.blocks.map(({ file, ...block }) => file ? { ...block, fileId: file.id, url: file.url } : block);
  const { data } = postInput({ revision: 4, title: 'Edited', blocks });
  assert.deepEqual(wire(data), { revision: 4, title: 'Edited', body: raw.body });
});

test('a partial edit keeps the cover and body unless explicitly changed, and uses RFC3339', () => {
  const publishedAt = '2026-04-02T15:33:01+08:00';
  assert.deepEqual(wire(postInput({ revision: 1, publishedAt }).data), { revision: 1, publishedAt });
  assert.deepEqual(wire(postInput({ revision: 2, blocks: [], cover: null }).data), { revision: 2, body: [], coverId: '' });
  assert.equal(postInput({ publishedAt: '2026-04-02T12:00' }).data.publishedAt, new Date('2026-04-02T12:00').toISOString());
});

test('uploads use server content types and IDs, with a fresh ID when retrying a staged edit', async (t) => {
  const sent = [], requests = [], announcements = [];
  t.after(events.subscribe((topic, data) => { if (topic === 'ingest') announcements.push(data); }));
  class FakeXHR {
    upload = {};
    open(method, path) { this.path = path; this.method = method; }
    send(file) {
      sent.push([this.method, this.path, file]);
      this.upload.onprogress({ lengthComputable: true, total: 4, loaded: 2 });
      this.status = 200;
      this.response = { id: 'upload_' + sent.length, name: file.name, kind: 'attachment', size: file.size };
      this.onload();
      this.onloadend();
    }
  }
  globalThis.XMLHttpRequest = FakeXHR;
  t.after(() => { delete globalThis.XMLHttpRequest; });
  t.mock.method(globalThis, 'fetch', async (path, options) => {
    requests.push([options.method, path, options.body && JSON.parse(options.body)]);
    return Response.json({ taskId: 'task_' + requests.length, postId: 'p' }, { status: 202 });
  });
  const file = new File(['data'], '图 & #1.avif', { type: 'image/avif' });
  const progress = [];
  const staged = await importFile(file, (value) => progress.push(value));
  assert.deepEqual(sent[0], ['POST', '/api/uploads?name=' + encodeURIComponent(file.name), file]);
  assert.deepEqual(progress, [0.5]);
  assert.equal(staged.kind, 'attachment');
  assert.equal(staged.name, '图 & #1');
  const blocks = [{ type: 'file', fileId: staged.id, url: staged.url }];
  const first = await updatePost('p', { revision: 1, blocks });
  assert.deepEqual(requests[0], ['PATCH', '/api/posts/p', { revision: 1, body: [{ type: 'file', fileId: 'upload_1' }] }]);
  emit('ingestDone', { taskId: first.taskId, code: 'conflict' });
  assert.equal(await first.done, 'conflict');
  const second = await updatePost('p', { revision: 2, blocks });
  assert.equal(requests[1][2].body[0].fileId, 'upload_2');
  emit('ingestDone', { taskId: second.taskId, code: null });
  assert.equal(await second.done, null);
  releaseImage(staged.url);
  assert.equal(requests.length, 2);
  const unused = await importFile(file);
  releaseImage(unused.url);
  assert.deepEqual(requests[2], ['DELETE', '/api/uploads/upload_3', undefined]);
  const created = await createPost('a', { title: 'One', blocks: [] });
  assert.deepEqual(requests[3], ['POST', '/api/authors/a/posts', { title: 'One', body: [] }]);
  assert.deepEqual(announcements.at(-1), { ...created, editing: false });
});

test('a stale revision is returned to the editor, and a missing post resolves to null', async (t) => {
  const errors = [];
  t.after(events.subscribe((topic, error) => { if (topic === 'error') errors.push(error); }));
  t.mock.method(globalThis, 'fetch', async (_, { method }) => method === 'PATCH'
    ? Response.json({ code: 'conflict' }, { status: 409 }) : Response.json({ code: 'notFound' }, { status: 404 }));
  await assert.rejects(updatePost('p', { revision: 4, title: 'changed' }), { code: 'conflict' });
  assert.equal(await post('missing'), null);
  assert.deepEqual(errors, []);
});

test('link picker asks the server for title matches only', async (t) => {
  t.mock.method(globalThis, 'fetch', async (path, options) => {
    assert.equal(path, '/api/search');
    assert.deepEqual(JSON.parse(options.body), { text: 'Title', fields: ['title'] });
    return new Response([
      { type: 'start' }, { type: 'result', method: 'words', posts: [
        { id: 'post_1', title: { text: 'Title' }, excerpt: { text: 'Hello' }, authorName: 'Writer', coverId: 'file_1' },
      ] }, { type: 'end' },
    ].map((frame) => JSON.stringify(frame)).join('\n'));
  });
  const [match] = await findTitles('Title');
  assert.equal(match.title, 'Title');
  assert.equal(match.author.name, 'Writer');
  assert.equal(match.cover.url, '/media/file_1');
});
