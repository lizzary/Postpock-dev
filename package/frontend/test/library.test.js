import assert from 'node:assert/strict';
import { test } from 'node:test';
import { authorInput, platformInput, toAuthor, toPlatform } from '../src/data/api/catalog.js';
import { emit } from '../src/data/api/events.js';
import { homeView, library } from '../src/data/api/library.js';
import { sortAuthors } from '../src/data/domain/order.js';

test('catalog distinguishes built-ins without a connector and follows the same name order as the media query', () => {
  assert.equal(toPlatform({ id: 'fantia', builtin: true, connectable: false }).connection, 'unsupported');
  assert.equal(toPlatform({ id: 'x', builtin: true, connectable: true }).connection, 'disconnected');
  const authors = ['雪', 'B', '桜', 'a', 'A', 'É'].map((name) => ({ name }));
  assert.deepEqual(sortAuthors(authors, 'name').map((a) => a.name), ['a', 'A', 'B', 'É', '桜', '雪']);
});

test('a letter icon and platform ID placeholder can be edited and cleared', () => {
  const platform = toPlatform({ id: 'example', name: 'Example', icon: 'letter-A', authorUrl: 'https://example.org/{id}' });
  assert.equal(platform.icon, 'letter-A');
  assert.equal(platform.authorUrl, 'https://example.org/{handle}');
  assert.equal(platformInput(platform).authorUrl, 'https://example.org/{id}');
  assert.equal(platformInput({ icon: null }).icon, '');
});

test('only changed profile fields are marked as local edits, including vertical crop and image removal', () => {
  const raw = { id: 'author_abc', name: 'Writer', platformId: 'x', handle: 'name', url: 'https://x.com/name',
    avatar: 'file_avatar', header: null, cover: 'file_cover', crop: 0.75, bio: null };
  const author = toAuthor(raw);
  assert.match(author.banner, /^default:/);
  assert.equal(toAuthor({ ...raw }).banner, author.banner);
  assert.deepEqual(authorInput({ ...author, bio: '' }, author), {});
  assert.deepEqual(authorInput({
    ...author, coverFocus: { x: 0.5, y: 0.2 }, banner: { id: 'upload_new', url: 'blob:local' }, cover: null,
  }, author), { crop: 0.2, header: 'upload_new', cover: '' });
});

test('all 401 selected articles are deleted in server-sized batches and undo returns only recoverable IDs', async (t) => {
  const ids = Array.from({ length: 401 }, (_, i) => 'post_' + i);
  const sizes = [];
  t.mock.method(globalThis, 'fetch', async (path, options) => {
    const body = JSON.parse(options.body);
    if (path === '/api/posts/delete') {
      sizes.push(body.ids.length);
      return Response.json({ token: 'undo_' + sizes.length, expiresAt: '2026-12-28T21:30:00Z' });
    }
    assert.equal(path, '/api/posts/restore');
    if (body.token === 'undo_2') return Response.json({ code: 'conflict' }, { status: 409 });
    return Response.json(body.token === 'undo_1' ? ids.slice(0, 200) : [ids[400]]);
  });
  const result = await library.deletePosts(ids);
  assert.deepEqual(sizes, [200, 200, 1]);
  assert.equal(result.deleted, 401);
  assert.deepEqual(await library.restorePosts(result.tokens), [...ids.slice(0, 200), ids[400]]);
});

test('a failed batch leaves earlier successful deletions undoable', async (t) => {
  const ids = Array.from({ length: 201 }, (_, i) => 'post_' + i);
  t.mock.method(globalThis, 'fetch', async (_, options) => JSON.parse(options.body).ids.length === 200
    ? Response.json({ token: 'first', expiresAt: '2026-12-28T21:30:00Z' })
    : Response.json({ code: 'notFound' }, { status: 404 }));
  const result = await library.deletePosts(ids);
  assert.deepEqual(result.tokens, ['first']);
  assert.equal(result.deleted, 200);
});

test('reset cancels the outstanding preference and prevents queued writes to another database', async (t) => {
  const writes = [];
  t.mock.method(globalThis, 'fetch', (_, { signal, body }) => {
    writes.push(JSON.parse(body).sort);
    if (writes.length > 1) return Response.json(null);
    return new Promise((_, reject) => signal.addEventListener('abort', () => reject(signal.reason)));
  });
  const first = homeView.save({ sort: 'recent' });
  const pending = homeView.save({ sort: 'name' });
  emit('reset');
  await Promise.all([first, pending, homeView.save({ sort: 'posts' })]);
  assert.deepEqual(writes, ['recent', 'posts']);
});

test('when deleting the last page, fetch the new last page without changing the sort', async (t) => {
  const queries = [];
  t.mock.method(globalThis, 'fetch', async (url) => {
    const query = new URL(url, 'http://localhost').searchParams;
    queries.push(Object.fromEntries(query));
    return Response.json({ total: 11, posts: query.get('page') === '2' ? [] : [{ id: 'post_1', coverId: 'file_photo' }] });
  });
  const result = await library.posts('author_1', { sort: 'archived-desc', page: 2, pageSize: 12 });
  assert.equal(result.page, 1);
  assert.equal(result.items[0].cover.url, '/media/file_photo');
  assert.deepEqual(queries[1], { page: '1', pageSize: '12', sort: 'archivedAt', order: 'desc' });
});
