import assert from 'node:assert/strict';
import { cp } from 'node:fs/promises';
import { createRequire } from 'node:module';
import { join } from 'node:path';
import { test } from 'node:test';
import { watchPage, withBackend } from '../test-support/backend.js';
import { initializeAccess, settings } from '../src/data/api/access.js';
import { emit } from '../src/data/api/events.js';
import { request } from '../src/data/api/http.js';
import { libraries } from '../src/data/api/libraries.js';
import { library } from '../src/data/api/library.js';
import { stats } from '../src/data/api/stats.js';
import { readTasks, waitTask } from '../src/data/api/tasks.js';

const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=', 'base64');
const post = (path, body) => request(path, { method: 'POST', body });
async function article() {
  emit('reset');
  await post('/setup', {});
  await initializeAccess();
  const author = await post('/authors', { platformId: 'fanbox', name: 'Bluebird' });
  const upload = async (name, body) => {
    const res = await fetch('/api/uploads?name=' + name, { method: 'POST', body });
    assert.ok(res.ok);
    return (await res.json()).id;
  };
  const body = [
    { type: 'image', fileId: await upload('forest.PNG', png) },
    { type: 'file', fileId: await upload('bird.psd', 'layers') },
  ];
  const { taskId, postId } = await post('/authors/' + author.id + '/posts', { title: 'Tall trees', body });
  const done = waitTask(taskId);
  await readTasks();
  await done;
  const { coverId } = await request('/posts/' + postId);
  return { author, postId, cover: '/media/' + coverId };
}

test('Go service: storage, daily saves, usage, views, drill-down and scoped file filters', {
  skip: !process.env.POSTPOCK_TEST_EXE, timeout: 30_000,
}, (t) => withBackend(t, async () => {
  const { author, postId, cover } = await article();
  await library.recordView(postId);
  await library.recordView(postId);
  await stats.addUse(65);
  const result = await stats.overview();
  assert.equal(result.disk.libraries, libraries.getSnapshot().list.length);
  assert.equal(result.storage.files, png.length + 6);
  assert.ok(result.storage.other >= 0);
  const today = result.days.at(-1);
  assert.deepEqual(today, { day: today.day, posts: 1, files: 2, bytes: png.length + 6, views: 1, seconds: 65 });
  assert.equal(result.totalBytes, Object.values(result.storage).reduce((a, b) => a + b, 0));
  const [saved] = await stats.day(today.day);
  assert.equal(saved.id, postId);
  assert.equal(saved.author.name, author.name);
  assert.equal(saved.cover, cover);
  const whole = await stats.space();
  assert.equal(whole.sum.kinds.image.posts, 1);
  assert.equal(whole.parts[0].parts[0].id, author.id);
  const platform = await stats.space({ platformId: author.platformId });
  assert.equal(platform.parts[0].parts[0].cover, cover);
  const area = await stats.space({ authorId: author.id });
  assert.equal(area.author.name, author.name);
  assert.equal(area.platform.id, 'fanbox');
  assert.equal(area.parts[0].id, postId);
  assert.equal(area.parts[0].kinds.project.bytes, 6);
  assert.equal(await stats.space({ authorId: 'gone' }), null);
  const files = await stats.files({ authorId: author.id, kind: 'image', ext: 'png', size: 'lt1MiB' });
  assert.equal(files.total, 1);
  assert.equal(files.items[0].url, cover);
  assert.equal(files.sizes.at(-1).files, 1);
  assert.deepEqual((await stats.postFiles(postId)).map((x) => x.name), ['forest.PNG', 'bird.psd']);
}));

test('statistics landscape, nested table, usage and phone filters read the running Go service', {
  skip: !(process.env.POSTPOCK_TEST_EXE && process.env.POSTPOCK_BROWSER_TEST), timeout: 60_000,
}, (t) => withBackend(t, async ({ dir, base }) => {
  await cp('dist', join(dir, 'frontend'), { recursive: true });
  const { author, postId } = await article();
  const { chromium } = createRequire(import.meta.url)('playwright');
  const browser = await chromium.launch({ channel: 'chrome', headless: true });
  const errors = [];
  async function pageFor(mobile) {
    const page = await browser.newPage({
      locale: 'zh-CN', reducedMotion: 'reduce', hasTouch: mobile, isMobile: mobile,
      viewport: mobile ? { width: 390, height: 844 } : { width: 1280, height: 960 },
    });
    page.setDefaultTimeout(10_000);
    watchPage(page, base, errors);
    return page;
  }
  try {
    const desktop = await pageFor(false);
    const used = desktop.waitForResponse('**/api/stats/usage', { timeout: 25_000 });
    await desktop.goto(base + '/#/stats');
    await desktop.getByText('其他', { exact: true }).first().waitFor();
    const sky = desktop.getByRole('application', { name: /每天的记录/ });
    await sky.press('ArrowLeft');
    await sky.press('Enter');
    const day = desktop.getByRole('dialog');
    await day.getByRole('link', { name: 'Tall trees · Bluebird' }).waitFor();
    await desktop.keyboard.press('Escape');
    await day.waitFor({ state: 'hidden' });
    const table = desktop.locator('[data-explorer] table');
    for (const name of ['Fanbox', author.name, 'Tall trees']) {
      await table.getByRole('button', { name, exact: true }).click();
    }
    await table.getByText('bird.psd', { exact: true }).waitFor();
    assert.equal(await table.getByRole('link', { name: 'Tall trees' }).getAttribute('href'), '#/post/' + postId);
    assert.ok((await used).ok());
    assert.ok((await stats.overview()).days.at(-1).seconds > 0);
    await desktop.close();
    const phone = await pageFor(true);
    await phone.goto(base + '/#/stats/author/' + author.id);
    const scope = phone.locator('[data-explorer]');
    const filtered = phone.waitForResponse((r) => r.url().includes('/api/stats/files?') && new URL(r.url()).searchParams.get('type') === 'project');
    await scope.getByRole('button', { name: /工程文件/ }).tap();
    assert.ok((await filtered).ok());
    await scope.locator('ol').getByText('forest.PNG', { exact: true }).waitFor({ state: 'hidden' });
    await scope.locator('ol').getByText('bird.psd', { exact: true }).waitFor();
    await scope.getByRole('button', { name: /小于 1 MB/ }).tap();
    await scope.locator('ol a').first().tap();
    await phone.waitForURL('**/#/post/' + postId);
    await phone.close();

    // An author with only text still has an outline, but no file areas on the map.
    const writer = await post('/authors', { platformId: 'fanbox', name: 'Writer' });
    const { taskId } = await post('/authors/' + writer.id + '/posts', {
      title: 'Text only', body: [{ type: 'paragraph', runs: [{ text: 'No files' }] }],
    });
    const done = waitTask(taskId);
    await readTasks();
    await done;
    assert.ok((await settings.update({ language: 'en' })).ok);
    const tablet = await pageFor(true);
    await tablet.setViewportSize({ width: 768, height: 1024 });
    await tablet.route('**/api/stats/space?*', (route) => route.abort());
    await tablet.goto(base + '/#/stats/author/' + writer.id);
    const panel = tablet.locator('[data-explorer]');
    const retry = panel.getByRole('button', { name: 'Retry' });
    await retry.waitFor();
    await tablet.unroute('**/api/stats/space?*');
    await retry.tap();
    await panel.getByRole('link', { name: 'Text only' }).waitFor();
    await panel.getByText('There are no files like that here.').nth(1).waitFor();
    assert.ok(await tablet.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    assert.deepEqual(errors, []);
  } finally {
    await browser.close();
  }
}));
