import assert from 'node:assert/strict';
import { test } from 'node:test';
import { withBackend } from '../test-support/backend.js';
import { homeView, library, views } from '../src/data/api/library.js';
import { request } from '../src/data/api/http.js';
import { readTasks, waitTask } from '../src/data/api/tasks.js';
import { sortAuthors } from '../src/data/domain/order.js';

async function addPost(author, title, publishedAt) {
  const { taskId, postId } = await library.createPost(author.id, { title, publishedAt, blocks: [] });
  const done = waitTask(taskId);
  await readTasks();
  await done;
  return postId;
}

test('Go service: catalog, preferences, browsing, deletion, undo and snapshot before removal', {
  skip: !process.env.POSTPOCK_TEST_EXE, timeout: 30_000,
}, (t) => withBackend(t, async () => {
  const start = await library.home();
  assert.equal(start.stats.posts, 0);
  assert.equal(start.lastViewed, null);
  const platform = await library.createPlatform({
    name: 'Archive', icon: 'letter-A', color: '#36709b', site: 'https://example.org/',
    authorUrl: 'https://example.org/{handle}',
  });
  assert.equal(platform.icon, 'letter-A');
  assert.equal(platform.kind, 'custom');
  assert.equal(platform.authorUrl, 'https://example.org/{handle}');
  await library.setPlatformOrder([platform.id, ...start.platforms.map((p) => p.id)]);
  assert.equal((await library.platforms())[0].id, platform.id);
  const changed = await library.updatePlatform(platform.id, { ...platform, icon: null, site: '' });
  assert.equal(changed.icon, null);
  assert.equal(changed.site, null);

  const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=', 'base64');
  const avatar = await (await fetch('/api/uploads?name=avatar.png', { method: 'POST', body: png })).json();
  const form = {
    platformId: platform.id, name: 'Author', handle: 'one', bio: '', url: '', avatar, banner: 'default:tide',
    cover: null, coverFocus: { x: 0.37, y: 0.5 },
  };
  const a = await library.createAuthor(form);
  assert.match(a.avatar, /^\/media\/file_/);
  assert.equal((await fetch(a.avatar + '/small')).status, 200);
  const edited = await library.updateAuthor(a.id, { ...form, avatar: a.avatar, handle: 'two', bio: 'Updated' }, a);
  assert.equal(edited.url, 'https://example.org/two');
  assert.equal(edited.banner, 'default:tide');
  assert.equal(edited.avatar, a.avatar);
  assert.equal(edited.coverFocus.x, 0.37);
  assert.equal((await library.author(a.id)).platform.id, platform.id);
  const b = await library.createAuthor({ ...form, name: 'Other', avatar: null, handle: '' });
  await homeView.save({ sort: 'custom', authorOrder: [b.id, a.id] });
  await Promise.all(['title', 'published-asc', 'archived-desc'].map((sort) => views.save(a.id, { columns: 1, sort })));
  assert.deepEqual(await views.get(a.id), { columns: 1, sort: 'archived-desc' });
  assert.deepEqual(await request('/views/author:' + a.id), { columns: 1, sort: 'archivedAt', order: 'desc' });
  assert.equal(await views.get(b.id), null);
  const older = await addPost(a, 'Chapter 10', '2026-01-01T00:00:00Z');
  const newer = await addPost(a, 'Chapter 2', '2026-02-01T00:00:00Z');
  assert.deepEqual(await library.postIds(a.id), [newer, older]);
  const page = await library.posts(a.id, { sort: 'title', page: 2, pageSize: 1 });
  assert.equal(page.pageCount, 2);
  assert.equal(page.items[0].id, older);
  assert.equal((await library.posts(a.id, { sort: 'published-asc', page: 1, pageSize: 1 })).items[0].id, older);
  await library.recordView(newer);
  const home = await library.home();
  assert.equal(home.stats.posts, 2);
  assert.equal(home.lastViewed.post.id, newer);
  assert.ok(home.lastViewed.viewedAt);
  assert.equal(sortAuthors(home.authors, home.view.sort, home.view.authorOrder)[0].id, b.id);
  assert.equal(sortAuthors(home.authors, 'recent')[0].id, a.id);
  assert.deepEqual(await library.sampleCovers(8), []);
  assert.ok([older, newer].includes((await library.randomPost()).id));
  const deletion = await library.deletePosts([newer, older]);
  assert.equal(deletion.deleted, 2);
  assert.equal((await library.home()).lastViewed, null);
  assert.deepEqual((await library.restorePosts(deletion.tokens)).sort(), [newer, older].sort());
  assert.deepEqual(await library.restorePosts(deletion.tokens), []);
  assert.equal((await library.wouldDelete({ authorId: a.id })).posts, 2);
  const progress = [];
  await library.deleteAuthor(a.id, { snapshot: true, onProgress: (task) => progress.push(task.state) });
  assert.equal(progress.at(-1), 'done');
  assert.equal(await library.author(a.id), null);
  const impact = await library.wouldDelete({ platformId: platform.id });
  assert.equal(impact.authors, 1);
  assert.ok(impact.snapshot?.id);
  assert.deepEqual((await library.home()).view.authorOrder, [b.id]);
  await library.deletePlatform(platform.id, { snapshot: false });
  assert.equal((await library.authors()).length, 0);
  assert.equal((await library.platforms()).length, start.platforms.length);
}));
