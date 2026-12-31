import assert from 'node:assert/strict';
import { cp, readFile } from 'node:fs/promises';
import { createRequire } from 'node:module';
import { join } from 'node:path';
import { test } from 'node:test';
import { setTimeout } from 'node:timers/promises';
import { crc32, deflateSync } from 'node:zlib';
import { watchPage, withBackend } from '../test-support/backend.js';
import { request } from '../src/data/api/http.js';
import { media, multimediaView } from '../src/data/api/media.js';
import { readTasks, waitTask } from '../src/data/api/tasks.js';

const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=', 'base64');
const post = (path, body) => request(path, { method: 'POST', body });

test('Long author names and titles fit touch screens, and failed large previews use a small thumbnail', {
  skip: !(process.env.POSTPOCK_TEST_EXE && process.env.POSTPOCK_BROWSER_TEST), timeout: 45_000,
}, (t) => withBackend(t, async ({ base, dir }) => {
  await cp('dist', join(dir, 'frontend'), { recursive: true });
  await post('/setup', {});
  await request('/settings', { method: 'PATCH', body: { language: 'en' } });
  const article = await createArticle('fanbox', 'Chapter'.repeat(16), ['art.png']);
  const url = '/media/' + article.files[0].id;
  const { chromium } = createRequire(import.meta.url)('playwright');
  const browser = await chromium.launch({ channel: 'chrome', headless: true });
  const errors = [], images = [];
  try {
    const page = await browser.newPage({
      locale: 'en', reducedMotion: 'reduce', hasTouch: true, isMobile: true,
      viewport: { width: 768, height: 1024 },
    });
    page.setDefaultTimeout(8000);
    watchPage(page, base, errors);
    await page.route('**' + url + '**', (route) => {
      const path = new URL(route.request().url()).pathname;
      images.push(path);
      return path.endsWith('/small') ? route.continue() : route.abort();
    });
    for (const width of [768, 390]) {
      await page.setViewportSize({ width, height: 960 });
      for (const route of ['author/' + article.authorId, 'post/' + article.id]) {
        await page.goto(base + '/#/' + route);
        const title = route.startsWith('post/') ? article.title : article.title + ' author';
        await page.getByRole('heading', { name: title, exact: true, level: 1 }).waitFor();
        await page.locator('main img[src="' + url + '/small"]').first().evaluate((img) => img.decode());
        const overflow = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
        assert.ok(overflow <= 0, `${route} overflows by ${overflow} px at ${width}px`);
      }
    }
    assert.ok(images.some((path) => /\/(medium|large)$/.test(path)));
    assert.ok(!images.includes(url), 'cards never fetch an original as a fallback');
    assert.deepEqual(errors, []);
  } finally { await browser.close(); }
}));

/** A black picture of this size. */
function blank(width, height) {
  const chunk = (type, data) => {
    const body = Buffer.concat([Buffer.from(type), data]), out = Buffer.alloc(body.length + 8);
    out.writeUInt32BE(data.length);
    body.copy(out, 4);
    out.writeUInt32BE(crc32(body), body.length + 4);
    return out;
  };
  const head = Buffer.alloc(13);
  head.writeUInt32BE(width);
  head.writeUInt32BE(height, 4);
  head[8] = 8;                                             // bits for each pixel, all of them grey
  return Buffer.concat([png.subarray(0, 8), chunk('IHDR', head), chunk('IDAT', deflateSync(Buffer.alloc((width + 1) * height))), chunk('IEND', Buffer.alloc(0))]);
}

async function createArticle(platformId, title, names, bytes = png) {
  const { id } = await post('/authors', { platformId, name: title + ' author' });
  const body = [];
  for (const name of names) {
    const response = await fetch('/api/uploads?name=' + name, { method: 'POST', body: bytes });
    assert.ok(response.ok);
    body.push({ type: 'image', fileId: (await response.json()).id });
  }
  const { taskId, postId } = await post('/authors/' + id + '/posts', { title, body });
  const done = waitTask(taskId);
  await readTasks();
  await done;
  return request('/posts/' + postId);
}

test('multimedia, lightbox notes, index requests and downloads use the Go service on desktop and phone', {
  skip: !(process.env.POSTPOCK_TEST_EXE && process.env.POSTPOCK_BROWSER_TEST), timeout: 70_000,
}, (t) => withBackend(t, async ({ base, dir }) => {
  await cp('dist', join(dir, 'frontend'), { recursive: true });
  await post('/setup', {});
  const first = await createArticle('fanbox', 'Garden', ['rose.png', 'lily.png']);
  const second = await createArticle('x', 'Sky', ['cloud.png']);
  const [rose, lily] = first.files;
  const [cloud] = second.files;
  const whole = await media.find({});
  assert.deepEqual(whole.ids, [rose.id, lily.id, cloud.id]);
  assert.deepEqual(whole.parts.map((p) => [p.name, p.count]), [['Fanbox', 2], ['X', 1]]);
  assert.deepEqual(whole.starts, [0, 2]);

  const { chromium } = createRequire(import.meta.url)('playwright');
  const browser = await chromium.launch({ channel: 'chrome', headless: true });
  const errors = [];
  const queries = [];
  async function openPage(mobile, route) {
    const page = await browser.newPage({
      locale: 'zh-CN', reducedMotion: 'reduce', hasTouch: mobile, isMobile: mobile,
      viewport: mobile ? { width: 390, height: 844 } : { width: 1440, height: 960 },
    });
    page.setDefaultTimeout(8500);
    watchPage(page, base, errors);
    page.on('request', (req) => { if (req.url() === base + '/api/media/query') queries.push(req.postDataJSON()); });
    await page.goto(base + '/#/' + route);
    return page;
  }
  const click = (container, name) => container.getByRole('button', { name, exact: true }).click();
  const tile = (page, file) => page.locator(`[data-media="${file.id}"] [data-face]`);
  const annotate = async (page, label) => {
    const dialog = page.getByRole('dialog');
    await click(dialog, '添加备注 (N)');
    await click(dialog, '添加文本框');
    await dialog.getByPlaceholder('写下备注').fill(label);
    const saved = page.waitForResponse('**/api/files/*/notes');
    await click(dialog, '完成');
    assert.equal((await (await saved).json())[0].text, label);
  };
  try {
    const desktop = await openPage(false, 'multimedia');
    await tile(desktop, lily).waitFor();
    assert.equal(queries.length, 1, 'the unfiltered wall already contains room totals');
    const viewer = desktop.getByRole('dialog');
    const saved = desktop.waitForResponse((r) => r.request().method() === 'PUT' && r.url().endsWith('/api/views/media'));
    await desktop.getByRole('radio', { name: '裁切为方形' }).click();
    assert.ok((await saved).ok());
    assert.equal((await multimediaView.get('all')).crop, true);
    await tile(desktop, lily).click();
    await annotate(desktop, 'White lily');
    await click(viewer, '下一个');
    await desktop.getByRole('dialog', { name: /Sky.*cloud.png/ }).waitFor();
    const single = desktop.waitForEvent('download');
    await click(viewer, '下载');
    assert.deepEqual(await readFile(await (await single).path()), png);
    await click(viewer, '关闭 (Esc)');
    await viewer.waitFor({ state: 'hidden' });
    const search = desktop.getByPlaceholder('搜索文章标题、文件名或备注');
    await search.fill('White');
    await tile(desktop, rose).waitFor({ state: 'hidden' });
    assert.equal(await tile(desktop, lily).count(), 1);
    await search.fill('');
    await search.press('Escape');
    await tile(desktop, rose).click({ modifiers: ['Control'] });
    const selection = desktop.getByRole('region', { name: '选择' });
    await click(selection, '全选 3 个');
    const submitted = desktop.waitForResponse('**/api/index/runs');
    await click(selection, '索引');
    assert.equal((await (await submitted).json()).unavailable, 4);
    const archive = desktop.waitForEvent('download');
    await click(selection, '下载');
    assert.equal((await readFile(await (await archive).path())).readUInt32LE(), 0x04034b50);
    await desktop.close();

    const phone = await openPage(true, 'multimedia/author/' + first.authorId);
    await tile(phone, rose).tap();
    await annotate(phone, 'Red rose');
    assert.deepEqual((await media.find({ authors: [first.authorId], noted: true, text: 'Red' })).ids, [rose.id]);
    await phone.goto(base + '/#/post/' + first.id);
    await phone.locator(`article button[data-media="${rose.id}"]`).tap();
    const dialog = phone.getByRole('dialog');
    await dialog.getByText('1 / 2').waitFor();
    await click(dialog, '详情 (I)');
    await dialog.getByText('Red rose', { exact: true }).waitFor();
    assert.deepEqual(errors, []);
  } finally {
    await browser.close();
  }
}));

test('a text box that was put beside a picture stays there, for reading and for writing', {
  skip: !(process.env.POSTPOCK_TEST_EXE && process.env.POSTPOCK_BROWSER_TEST), timeout: 45_000,
}, (t) => withBackend(t, async ({ base, dir }) => {
  await cp('dist', join(dir, 'frontend'), { recursive: true });
  await post('/setup', {});
  const article = await createArticle('fanbox', 'Tower', ['tower.png'], blank(600, 900)), [file] = article.files;
  const { chromium } = createRequire(import.meta.url)('playwright');
  const browser = await chromium.launch({ channel: 'chrome', headless: true });
  const errors = [];
  try {
    const page = await browser.newPage({ locale: 'zh-CN', reducedMotion: 'reduce', viewport: { width: 1440, height: 900 } });
    page.setDefaultTimeout(8000);
    watchPage(page, base, errors);
    await page.goto(base + '/#/post/' + article.id);
    await page.locator(`article button[data-media="${file.id}"]`).click();
    const dialog = page.getByRole('dialog'), picture = dialog.locator('[data-frame] > img').last(), box = dialog.locator('[data-note]'), label = dialog.locator('[data-frame] button', { hasText: 'Beside' });
    const click = (name) => dialog.getByRole('button', { name, exact: true }).click();
    const save = async () => { const saved = page.waitForResponse('**/api/files/*/notes'); await click('完成'); return (await (await saved).json())[0]; };
    /** Where something is, once the details beside it have come or gone. */
    const rest = async (what) => {
      for (let was; ;) {
        const is = await what.boundingBox();
        if (was && is.x === was.x && is.y === was.y) return is;
        was = is;
        await setTimeout(80);
      }
    };
    await click('添加备注 (N)');
    await click('添加文本框');
    await dialog.getByPlaceholder('写下备注').fill('Beside');
    const to = await rest(picture), from = await rest(box);
    // it is taken by its upper edge, and follows from there
    await page.mouse.move(from.x + 14, from.y + 16);
    await page.mouse.down();
    await page.mouse.move(to.x - 240 + 14, to.y + 200 + 16, { steps: 5 });
    await page.mouse.up();
    const put = await rest(box);
    assert.ok(put.x + put.width < to.x, 'it is beside the picture');
    assert.ok((await save()).x < 0);

    const near = (a, b, what) => { for (const k of ['x', 'y']) assert.ok(Math.abs(a[k] - b[k]) < 1.5, `${what}: ${JSON.stringify([a, b])}`); };
    await click('添加备注 (N)');
    near(await rest(box), put, 'opened again');
    await page.keyboard.press('Escape');
    await box.waitFor({ state: 'detached' });
    await click('详情 (I)');
    await label.waitFor();
    const read = await rest(label), shown = await rest(picture);
    assert.ok(read.x + read.width <= shown.x + 1 && read.x > 0, `beside the picture in the details: ${JSON.stringify([read, shown])}`);
    // pressed, it is written on, where it was
    await label.click();
    assert.equal(await box.locator('textarea').inputValue(), 'Beside');
    await page.waitForFunction(() => document.activeElement.matches('[data-note] textarea'));
    near(await rest(box), put, 'opened from the details');
    assert.deepEqual(errors, []);
  } finally { await browser.close(); }
}));
