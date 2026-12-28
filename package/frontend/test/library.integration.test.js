import assert from 'node:assert/strict';
import { cp } from 'node:fs/promises';
import { createRequire } from 'node:module';
import { join } from 'node:path';
import { test } from 'node:test';
import { watchPage, withBackend } from '../test-support/backend.js';
import { homeView, library, views } from '../src/data/api/library.js';
import { request } from '../src/data/api/http.js';
import { readTasks, waitTask } from '../src/data/api/tasks.js';
import { stars } from '../src/data/api/favorites.js';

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
  assert.deepEqual(home.view.authorOrder, [b.id, a.id]);
  assert.deepEqual(home.authorOrders.recent, [a.id, b.id]);
  assert.deepEqual(home.authorOrders.posts, [a.id, b.id]);
  assert.deepEqual(home.authorOrders.name, [a.id, b.id]);
  await request('/favorites', { method: 'PATCH', body: { add: [older, newer] } });
  await stars.saveView({ sort: 'custom' }, [older, newer]);
  assert.deepEqual((await stars.all()).items.map((x) => x.id), [older, newer]);
  await stars.saveView({ sort: 'name' });
  assert.deepEqual((await stars.all()).items.map((x) => x.id), [newer, older]);
  assert.deepEqual(await stars.order('custom'), [older, newer]);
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

test('Chrome: a second client can reorder platforms, authors and favorites after local changes', {
  skip: !(process.env.POSTPOCK_TEST_EXE && process.env.POSTPOCK_BROWSER_TEST), timeout: 60_000,
}, (t) => withBackend(t, async ({ dir, base }) => {
  await cp('dist', join(dir, 'frontend'), { recursive: true });
  await request('/setup', { method: 'POST', body: {} });
  const z = await library.createAuthor({ platformId: 'fanbox', name: 'Zebra' });
  const a = await library.createAuthor({ platformId: 'fanbox', name: 'Ant' });
  await library.createAuthor({ platformId: 'x', name: 'Tiger' });
  const newer = await addPost(z, 'Zebra', '2026-04-01T00:00:00Z');
  const older = await addPost(a, 'Ant', '2026-03-01T00:00:00Z');
  await request('/favorites', { method: 'PATCH', body: { add: [newer, older] } });
  const platforms = (await library.platforms()).map((p) => p.id);
  const { chromium } = createRequire(import.meta.url)('playwright');
  const browser = await chromium.launch({ channel: 'chrome', headless: true });
  try {
    const page = await browser.newPage({ locale: 'zh-CN', reducedMotion: 'reduce', viewport: { width: 1440, height: 960 } });
    page.setDefaultTimeout(8000);
    const errors = [];
    watchPage(page, base, errors);
    const written = (path) => page.waitForResponse((r) => r.url() === base + '/api/' + path && r.request().method() === 'PUT' && r.ok());
    const first = (list, id) => page.locator(list + ' [data-reorder-id="' + id + '"]:first-child').waitFor();
    await page.goto(base);
    const authors = '[data-wing="fanbox"]';
    await first(authors, z.id);
    await page.getByRole('button', { name: '排序', exact: true }).click();
    const sorted = written('views/home');
    await page.getByRole('option', { name: '按名字' }).click();
    await sorted;
    await first(authors, a.id);
    const tabs = '[role=tablist]';
    const tab = (id) => page.locator(tabs + ' [data-reorder-id="' + id + '"]');
    const moved = written('platforms/order');
    await tab('x').dragTo(tab('fanbox'), { targetPosition: { x: 8, y: 15 } });
    await moved;
    await first(tabs, 'x');
    await homeView.save({ sort: 'custom', authorOrder: [z.id, a.id] });
    await library.setPlatformOrder(platforms);
    await first(tabs, 'fanbox');
    await first(authors, z.id);

    await page.goto(base + '/#/favorites');
    const card = (id) => page.locator('[data-favorite="' + id + '"]');
    await card(older).click({ button: 'right' });
    const arranged = written('favorites/order');
    await page.getByRole('menuitem', { name: '移到最前' }).click();
    await arranged;
    await page.locator('[data-favorite="' + older + '"]:first-child').waitFor();
    await request('/favorites/order', { method: 'PUT', body: { ids: [newer, older] } });
    await page.locator('[data-favorite="' + newer + '"]:first-child').waitFor();
    assert.deepEqual(errors, []);
  } finally { await browser.close(); }
}));
