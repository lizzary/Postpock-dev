import assert from 'node:assert/strict';
import { test } from 'node:test';
import { exporter } from '../src/data/api/exporter.js';
import { editorKeys } from '../src/data/domain/keys.js';

test('the editor groups only available keys and uses platform translations and date IDs', () => {
  const keys = [
    { id: 'publishedDate', kind: 'both', label: 'Published' },
    { id: 'publishedYearMonth', kind: 'aggregate', label: 'Year and month' },
    { id: 'custom:plan', kind: 'aggregate', label: 'Subscription' },
    { id: 'custom:link', kind: 'data', label: 'Link' },
    { id: 'width', kind: 'data', label: 'Image width' },
    { id: 'position', kind: 'data', label: 'Position in post' },
    { id: 'exportPosition', kind: 'data', label: 'Export number' },
  ];
  const result = editorKeys({ keys, customAvailable: true }, 'en', 'files');
  assert.deepEqual(result.custom.agg, [keys[2]]);
  assert.deepEqual(result.custom.data, [keys[3]]);
  assert.deepEqual(result.data.find((g) => g.id === 'published').keys, [keys[0]]);
  assert.deepEqual(result.agg[0].keys[0].formats.map((f) => f.id), ['publishedDate', 'publishedYearMonth']);
  assert.deepEqual(result.data.flatMap((g) => g.keys.map((k) => k.id)), ['width', 'publishedDate', 'position', 'exportPosition']);
  // What would be the same for every post, or empty, is not offered for them.
  const posts = editorKeys({ keys, customAvailable: true }, 'en', 'posts');
  assert.deepEqual(posts.data.flatMap((g) => g.keys.map((k) => k.id)), ['publishedDate', 'exportPosition']);
  assert.deepEqual([posts.agg, posts.custom], [result.agg, result.custom]);
  assert.deepEqual(exporter.filterText('a?/b*'), { text: 'a/b', removed: 2 });
  const templates = { postTemplate: [{ type: 'text', text: 'ok' }], template: [{ type: 'text', text: 'CON/./a./' }] };
  assert.deepEqual(exporter.validate({ mode: 'files', ...templates }), ['reserved', 'dotSegment', 'trailingDotOrSpace', 'missingFilename']);
  assert.deepEqual(exporter.validate({ mode: 'posts', ...templates }), []);
});

test('export sends the timestamp and filters of the displayed preview, with empty and all distinct', async (t) => {
  const calls = [];
  t.mock.method(globalThis, 'fetch', async (url, { body }) => {
    calls.push([url, JSON.parse(body)]);
    return Response.json(url.endsWith('preview') ? {
      files: 8, bytes: 9000, time: '2026-12-27T09:00:00+08:00',
      root: { name: '', count: 8, bytes: 9000, remaining: 7, directories: [], files: [{ name: 'File.png', size: 99 }] },
    } : { taskId: 'task_plan' });
  });
  const config = {
    mode: 'files', authorIds: ['a'], dates: { mode: 'range', from: '2026-01-01', to: '2026-01-01' },
    dayPosts: ['p'], fileTypes: ['png', ''], maxPerDir: 1,
    template: [{ type: 'key', id: 'publishedDate', fmt: 'publishedYearMonth' }, { type: 'text', text: '/' }, { type: 'key', id: 'exportTime' }],
  };
  const plan = await exporter.preview(config);
  assert.equal(plan.root.hidden, 7);
  assert.equal(plan.root.bytes, 9000);
  assert.equal(plan.root.files[0].kind, 'image');
  assert.deepEqual(calls[0], ['/api/exports/preview', {
    mode: 'files', authorIds: ['a'], from: '2026-01-01', to: '2026-01-01', postIds: ['p'], extensions: ['png', ''], limit: 1,
    template: [{ key: 'publishedYearMonth' }, { text: '/' }, { key: 'exportTime' }],
  }]);
  await exporter.start(plan);
  assert.deepEqual(calls[1], ['/api/exports', { ...calls[0][1], time: '2026-12-27T09:00:00+08:00' }]);
  await exporter.preview({ ...config, dayPosts: [], fileTypes: [] });
  assert.deepEqual(calls[2][1].extensions, []);
  assert.deepEqual(calls[2][1].postIds, []);
  await exporter.preview({ ...config, dates: { mode: 'all' }, fileTypes: null });
  for (const field of ['from', 'to', 'postIds', 'extensions']) assert.ok(!(field in calls[3][1]));
});

test('server template problems are presented once per kind and the plan is not downloadable', async (t) => {
  t.mock.method(globalThis, 'fetch', async () => Response.json({
    code: 'invalid', fields: ['template'], data: { problems: [{ code: 'mixedPlatforms' }, { code: 'mixedPlatforms' }, { code: 'unknownKey' }] },
  }, { status: 400 }));
  const result = await exporter.preview({ mode: 'files', dates: { mode: 'all' }, template: [] });
  assert.deepEqual(result, { errors: ['mixedPlatforms', 'unknownKey'] });
});

test('posts are exported whole under a template of their own, and their attachments are told apart from a folder with the same name', async (t) => {
  let sent;
  const folder = (name, files, directories = []) => ({ name, count: files.length, bytes: 9, remaining: 0, directories, files });
  t.mock.method(globalThis, 'fetch', async (_, { body }) => {
    sent = JSON.parse(body);
    const root = folder('', [], [folder('access(1)', [{ postId: 'post_1', name: 'One.md', size: 4 }], [folder('access', [{ postId: 'post_2', name: 'Two.md', size: 4 }])]), folder('access', [{ fileId: 'file_1', name: 'notes.md', size: 1 }])]);
    return Response.json({ posts: 2, files: 3, bytes: 9, time: '2026-12-29T09:00:00+08:00', root });
  });
  const config = {
    mode: 'posts', authorIds: ['a'], dates: { mode: 'all' }, dayPosts: null, fileTypes: ['png'], maxPerDir: 5,
    template: [{ type: 'key', id: 'position' }], postTemplate: [{ type: 'key', id: 'postTitle' }],
  };
  const plan = await exporter.preview(config);
  // The types chosen for files stay in the configuration, but must not leave posts out.
  assert.deepEqual(sent, { mode: 'posts', authorIds: ['a'], template: [{ key: 'postTitle' }], limit: 5 });
  assert.deepEqual([plan.posts, plan.files], [2, 3]);
  const [posts, access] = plan.root.dirs;
  assert.deepEqual([posts.attachments, posts.dirs[0].attachments, access.attachments], [false, false, true]);
  assert.deepEqual([posts.files[0].kind, access.files[0].kind], ['post', 'document']);
});

test('a saved configuration from before posts could be exported keeps its template for files', async (t) => {
  const template = [{ type: 'key', kind: 'data', id: 'name' }], postTemplate = [{ type: 'key', kind: 'data', id: 'postTitle' }];
  const old = { authorIds: ['a'], dates: { mode: 'all' }, dayPosts: null, fileTypes: ['png'], template, maxPerDir: 5 };
  const view = t.mock.method(globalThis, 'fetch', async () => Response.json(old));
  assert.deepEqual(await exporter.lastConfig('home'), { mode: 'posts', ...old });
  const saved = { mode: 'files', ...old, postTemplate };
  view.mock.mockImplementation(async () => Response.json(saved));
  assert.deepEqual(await exporter.lastConfig('home'), saved);
  view.mock.mockImplementation(async () => Response.json({ ...saved, mode: 'other', postTemplate: [{}] }));
  assert.deepEqual(await exporter.lastConfig('home'), { mode: 'posts', ...old });
});
