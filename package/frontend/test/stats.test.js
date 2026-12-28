import assert from 'node:assert/strict';
import { test } from 'node:test';
import { stats } from '../src/data/api/stats.js';
import { chartDays } from '../src/ui/pages/stats/nightLayout.js';

test('calendar curves use exact server day labels and seven-day windows', async (t) => {
  const days = Array.from({ length: 8 }, (_, i) => ({
    day: '2024-03-0' + (i + 1), postCount: i, fileCount: 1, bytes: 100, seconds: 8, views: 1,
  }));
  const storage = { posts: 12, index: 35, snapshots: 60, files: 31, other: 7 };
  const snapshots = [{ id: 's', name: 'One', createdAt: '2024-03-08T00:04:15+12:00' }];
  t.mock.method(globalThis, 'fetch', async () => Response.json({
    days, snapshots, space: { ...storage, total: 145 }, freeBytes: 332, averageDailyBytes: 12.4,
  }));
  const result = await stats.overview();
  assert.equal(result.days.length, 8);
  assert.equal(result.days.at(-1).day, '2024-03-08');
  const chart = chartDays(result.days);
  assert.deepEqual(chart.at(-1).week, { posts: 28, files: 7, bytes: 700, seconds: 56, views: 7 });
  assert.equal(chart.at(-1).total.files, 8);
  assert.equal(chart[0].total.files, 1);
  assert.deepEqual(result.snapshots, snapshots);
  assert.deepEqual(result.storage, storage);
  assert.equal(result.totalBytes, 145);
  assert.equal(result.disk.free, 332);
  assert.equal(result.growth, 12.4);
});

test('file filters use the backend size bands, extensionless selector and bounded pages', async (t) => {
  const calls = [];
  t.mock.method(globalThis, 'fetch', async (url) => {
    const { searchParams } = new URL(url, 'http://localhost');
    const page = Number(searchParams.get('page') || 1);
    calls.push(page);
    assert.equal(searchParams.get('pageSize'), '200');
    assert.equal(searchParams.get('size'), 'lt1MiB');
    assert.equal(searchParams.get('type'), 'other');
    assert.equal(searchParams.get('extension'), '.');
    assert.equal(searchParams.get('authorId'), 'writer');
    assert.equal(searchParams.has('platformId'), false);
    const files = Array.from({ length: page === 1 ? 200 : 12 }, (_, i) => ({
      id: 'file_' + ((page - 1) * 200 + i), name: 'No extension', extension: '', type: 'other', role: 'attachment', size: 11,
    }));
    return Response.json({
      total: 212, bytes: 2332, files, extensions: [{ extension: '', fileCount: 212, bytes: 2332 }],
      sizes: [{ size: 'lt1MiB', minBytes: 0, fileCount: 212, bytes: 2332 }, { size: 'ge1GiB', minBytes: 2 ** 30, fileCount: 0, bytes: 0 }],
    });
  });
  const result = await stats.files({ authorId: 'writer', ext: '', kind: 'other', size: 'lt1MiB', limit: 205 });
  assert.deepEqual(calls, [1, 2]);
  assert.equal(result.total, 212);
  assert.equal(result.items.length, 205);
  assert.equal(result.items.at(-1).id, 'file_204');
  assert.deepEqual(result.exts, [{ ext: '', files: 212, bytes: 2332 }]);
  assert.deepEqual(result.sizes[0], { id: 'ge1GiB', from: 2 ** 30, files: 0, bytes: 0 });
});

test('usage posts only positive whole seconds, caps them and can finish on page exit', async (t) => {
  const recorded = [];
  t.mock.method(globalThis, 'fetch', async (url, init) => {
    recorded.push([url, init.method, JSON.parse(init.body), init.keepalive]);
    return Response.json(null);
  });
  for (const seconds of [-1, NaN, 0, 5, 186]) await stats.addUse(seconds);
  assert.deepEqual(recorded, [5, 120].map((seconds) => ['/api/stats/usage', 'POST', { seconds }, true]));
});
