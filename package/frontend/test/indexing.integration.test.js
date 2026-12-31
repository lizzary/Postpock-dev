import assert from 'node:assert/strict';
import { cp } from 'node:fs/promises';
import { createRequire } from 'node:module';
import { join } from 'node:path';
import { test } from 'node:test';
import { setTimeout } from 'node:timers/promises';
import { watchPage, withBackend } from '../test-support/backend.js';
import { request } from '../src/data/api/http.js';
import { indexing } from '../src/data/api/indexing.js';
import { readIndexSettings } from '../src/data/api/indexSettings.js';
import { readTasks, tasks } from '../src/data/api/tasks.js';

const post = (path, body) => request(path, { method: 'POST', body });
const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=', 'base64');
async function finish(taskId) {
  for (;;) {
    await readTasks();
    const task = tasks.getSnapshot().find((t) => t.id === taskId);
    if (!['queued', 'running'].includes(task.state)) return task;
    await setTimeout(50);
  }
}

async function prepare() {
  await post('/setup', {});
  const { id } = await post('/authors', { name: 'Writer', platformId: 'x' });
  const body = [];
  for (const [name, bytes] of [['garden.png', png], ['book.txt', 'text'], ['other.bin', 'binary']]) {
    const response = await fetch('/api/uploads?name=' + name, { method: 'POST', body: bytes });
    assert.ok(response.ok);
    body.push({ type: bytes === png ? 'image' : 'file', fileId: (await response.json()).id });
  }
  const { taskId, postId } = await post('/authors/' + id + '/posts', { title: 'Garden', body });
  assert.equal((await finish(taskId)).state, 'done');
  return request('/posts/' + postId);
}

test('Go service: index map, exact file selection, model catalog, GPU probe and persistent rules', {
  skip: !process.env.POSTPOCK_TEST_EXE, timeout: 60_000,
}, (t) => withBackend(t, async () => {
  const article = await prepare();
  const [pic, doc] = article.files;
  await request('/files/' + pic.id + '/notes', { method: 'PUT', body: { notes: [{ text: 'Blue', x: 0.5, y: 0.5 }] } });
  await readIndexSettings();
  const { models, ready } = indexing.getSnapshot();
  assert.equal(models.length, 7);
  assert.deepEqual(ready, { text: null, image: null });
  const [author] = await indexing.map();
  assert.equal(author.name, 'Writer');
  assert.equal(author.platform, 'X');
  const [row] = author.posts;
  assert.equal(row.cover, '/media/' + pic.id);
  assert.equal(row.others, 1);
  // the note belongs to the picture, which therefore has two indexes
  assert.deepEqual(row.files.map((f) => [f.kind, f.text, f.image]), [['image', 'none', 'none'], ['attachment', 'none', undefined]]);
  assert.deepEqual(await indexing.author(author.id), { unindexed: 1, states: { [article.id]: 'none' } });
  const tray = await indexing.files(article.id);
  assert.deepEqual(tray.map((f) => f.name), ['garden.png', 'book.txt', 'other.bin']);
  assert.equal(tray[0].size, png.length);
  assert.deepEqual(tray.map((f) => [f.kind, f.notes, f.text, f.image]), [['image', 1, 'none', 'none'], ['attachment', 0, 'none', undefined], ['attachment', 0, undefined, undefined]]);
  assert.equal((await indexing.submit([row.id, doc.id])).unavailable, 2);
  assert.equal((await indexing.submit([doc.id])).unavailable, 1);
  assert.equal((await indexing.submit([pic.id])).unavailable, 2); // The picture itself, and the text of its note.
  await Promise.all([
    indexing.updateSettings({ onSync: { enabled: true } }),
    indexing.updateSettings({ onSync: { files: false } }),
    indexing.updateSettings({ auto: { rules: { count: { on: true, x: 7 }, age: { x: 12, background: true } } } }),
    indexing.updateSettings({ auto: { enabled: false } }),
  ]);
  await indexing.muteReminders();
  await readIndexSettings();
  const { settings, waiting, schedule } = indexing.getSnapshot();
  assert.equal(waiting, 1);
  assert.equal(schedule.nextCount, 7);
  assert.ok(Date.parse(schedule.timeDueAt) > Date.now());
  assert.deepEqual(settings.onSync, { enabled: true, image: true, text: true, files: false });
  assert.equal(settings.remindersOff, true);
  assert.equal(settings.auto.enabled, false);
  assert.deepEqual(settings.auto.rules.count, { on: true, x: 7, remind: true, background: false });
  assert.equal(settings.auto.rules.age.x, 12);
  assert.equal(settings.auto.rules.age.background, true);
  // the rule acts at every post, if that is what is asked for
  await indexing.updateSettings({ auto: { rules: { count: { x: 1 } } } });
  await readIndexSettings();
  assert.equal(indexing.getSnapshot().settings.auto.rules.count.x, 1);
  assert.equal(indexing.getSnapshot().schedule.nextCount, 2);
  const probe = await indexing.checkGpu();
  assert.equal((await finish(probe.taskId)).state, 'done');
  await readIndexSettings();
  const { gpu } = indexing.getSnapshot();
  assert.equal(gpu.steps.length, 4);
  assert.ok(['ok', 'failed'].includes(gpu.steps[0].state));
  assert.equal(gpu.ready, false);
}));

test('Chrome: article index controls, file tray, model list and automatic rules use the Go service', {
  skip: !(process.env.POSTPOCK_TEST_EXE && process.env.POSTPOCK_BROWSER_TEST), timeout: 60_000,
}, (t) => withBackend(t, async ({ base, dir }) => {
  await cp('dist', join(dir, 'frontend'), { recursive: true });
  const article = await prepare();
  const { chromium } = createRequire(import.meta.url)('playwright');
  const browser = await chromium.launch({ channel: 'chrome', headless: true });
  const errors = [];
  try {
    const page = await browser.newPage({ locale: 'zh-CN', reducedMotion: 'reduce', viewport: { width: 1440, height: 960 } });
    page.setDefaultTimeout(8500);
    watchPage(page, base, errors);
    await page.goto(base + '/#/post/' + article.id);
    await page.route('**/api/index/posts/*/files', (route) => route.abort(), { times: 1 });
    await page.getByRole('button', { name: '未索引', exact: true }).click();
    const sheet = page.getByRole('dialog', { name: '索引', exact: true });
    await sheet.getByRole('button', { name: '重试', exact: true }).click();
    await sheet.getByText('other.bin').waitFor();
    const pic = sheet.getByRole('checkbox', { name: /garden.png/ });
    assert.equal(await pic.isChecked(), true);
    await pic.click();
    await sheet.getByText('已选 1 篇文章、1 个文件').waitFor();
    await sheet.getByRole('button', { name: /索引模型/ }).click();
    for (const model of await request('/models')) await sheet.getByText(model.name, { exact: true }).waitFor();
    await sheet.getByRole('button', { name: /自动索引/ }).click();
    const changed = page.waitForResponse('**/api/index/settings');
    await sheet.getByRole('switch', { name: '新建文章时' }).click();
    assert.equal((await (await changed).json()).onCreate.text, true);
    await sheet.getByRole('button', { name: /GPU 加速/ }).click();
    const accepted = page.waitForResponse('**/api/gpu/check');
    await sheet.getByRole('button', { name: '检查环境' }).click();
    assert.equal((await finish((await (await accepted).json()).taskId)).state, 'done');
    await sheet.getByRole('button', { name: '重新检查' }).first().waitFor();
    assert.deepEqual(errors, []);
  } finally { await browser.close(); }
}));
