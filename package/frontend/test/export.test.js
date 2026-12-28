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
  ];
  const result = editorKeys({ keys, customAvailable: true }, 'en');
  assert.deepEqual(result.custom.agg, [keys[2]]);
  assert.deepEqual(result.custom.data, [keys[3]]);
  assert.deepEqual(result.data[0].keys, [keys[0]]);
  assert.deepEqual(result.agg[0].keys[0].formats.map((f) => f.id), ['publishedDate', 'publishedYearMonth']);
  assert.deepEqual(exporter.filterText('a?/b*'), { text: 'a/b', removed: 2 });
  assert.deepEqual(exporter.validate([{ type: 'text', text: 'CON/./a./' }]), ['reserved', 'dotSegment', 'trailingDotOrSpace', 'missingFilename']);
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
    authorIds: ['a'], dates: { mode: 'range', from: '2026-01-01', to: '2026-01-01' },
    dayPosts: ['p'], fileTypes: ['png', ''], maxPerDir: 1,
    template: [{ type: 'key', id: 'publishedDate', fmt: 'publishedYearMonth' }, { type: 'text', text: '/' }, { type: 'key', id: 'exportTime' }],
  };
  const plan = await exporter.preview(config);
  assert.equal(plan.root.hidden, 7);
  assert.equal(plan.root.bytes, 9000);
  assert.equal(plan.root.files[0].resource, 'image');
  assert.deepEqual(calls[0], ['/api/exports/preview', {
    authorIds: ['a'], from: '2026-01-01', to: '2026-01-01', postIds: ['p'], extensions: ['png', ''], limit: 1,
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
  const result = await exporter.preview({ dates: { mode: 'all' }, template: [] });
  assert.deepEqual(result, { errors: ['mixedPlatforms', 'unknownKey'] });
});
