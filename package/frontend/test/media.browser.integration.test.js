import assert from 'node:assert/strict';
import { cp, readFile } from 'node:fs/promises';
import { createRequire } from 'node:module';
import { join } from 'node:path';
import { test } from 'node:test';
import { setTimeout } from 'node:timers/promises';
import { watchPage, withBackend } from '../test-support/backend.js';
import { blank, png } from '../test-support/pictures.js';
import { request } from '../src/data/api/http.js';
import { media, multimediaView } from '../src/data/api/media.js';
import { mediaSearch } from '../src/data/api/search.js';
import { readTasks, waitTask } from '../src/data/api/tasks.js';

const post = (path, body) => request(path, { method: 'POST', body });
const find = (query) => new Promise((resolve) => mediaSearch.run(query, (found) => { if (found.done) resolve(found); }));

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
    await desktop.getByRole('button', { name: /^排列方式/ }).click();
    await desktop.getByRole('radio', { name: '裁切为方形' }).click();
    assert.ok((await saved).ok());
    assert.equal((await multimediaView.get('all')).crop, true);
    await desktop.keyboard.press('Escape');
    await tile(desktop, lily).click();
    await annotate(desktop, 'White lily');
    await click(viewer, '下一个');
    await desktop.getByRole('dialog', { name: /Sky.*cloud.png/ }).waitFor();
    const single = desktop.waitForEvent('download');
    await click(viewer, '下载');
    assert.deepEqual(await readFile(await (await single).path()), png);
    await click(viewer, '关闭 (Esc)');
    await viewer.waitFor({ state: 'hidden' });
    const search = desktop.getByPlaceholder('搜索标题、图像或备注');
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
    const red = await find({ text: 'Red', fields: { title: true, image: true, notes: true, platforms: [], authors: [first.authorId] }, noted: true });
    assert.deepEqual(red.ids, [rose.id]);
    assert.deepEqual([red.reasons[rose.id].field, red.reasons[rose.id].ranges], ['notes', [[0, 3]]]);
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

test('the multimedia page is turned over at both of its ends, has everything on one page if asked to, and searches what it shows', {
  skip: !(process.env.POSTPOCK_TEST_EXE && process.env.POSTPOCK_BROWSER_TEST), timeout: 70_000,
}, (t) => withBackend(t, async ({ base, dir }) => {
  await cp('dist', join(dir, 'frontend'), { recursive: true });
  await post('/setup', {});
  const names = (n, what) => Array.from({ length: n }, (_, i) => `${what}${i + 1}.png`);
  const garden = await createArticle('fanbox', 'Garden', names(20, 'rose')), sky = await createArticle('x', 'Sky', names(15, 'cloud'));
  const ids = [...garden.files, ...sky.files].map((f) => f.id);
  const { chromium } = createRequire(import.meta.url)('playwright');
  const browser = await chromium.launch({ channel: 'chrome', headless: true });
  const errors = [];
  try {
    const page = await browser.newPage({ locale: 'zh-CN', reducedMotion: 'reduce', viewport: { width: 1440, height: 900 } });
    page.setDefaultTimeout(8000);
    watchPage(page, base, errors);
    await page.goto(base + '/#/multimedia');
    const foot = page.locator('main footer'), top = page.getByRole('group', { name: '分页' }), first = page.locator('main [data-pick]').first();
    const shows = (range) => foot.getByText(range, { exact: true }).waitFor();
    const press = (where, name) => where.getByRole('button', { name, exact: true }).click();
    await shows('第 1–35 个，共 35 个');

    // fewer to a page, and at its lower end on to the next one, which begins with its first file
    await press(top, '第 1 页，共 1 页');
    await page.getByRole('radio', { name: '30', exact: true }).click();
    await shows('第 1–30 个，共 35 个');
    await page.keyboard.press('Escape');
    await foot.scrollIntoViewIfNeeded();
    await page.getByText('第 1–10 个，共 15 个', { exact: true }).waitFor();      // the second author goes on on the next page
    await press(foot, '下一页');
    await shows('第 31–35 个，共 35 个');
    assert.equal(await first.getAttribute('data-pick'), ids[30]);
    assert.ok(await first.evaluate((el) => el.getBoundingClientRect().top > 0), 'its first row is in view');
    // with more to a page again what was looked at is still there
    await press(foot, '每页数量');
    assert.deepEqual(await page.getByRole('option').allInnerTexts(), ['每页 30 个', '全部'], 'sizes that make no difference are not offered');
    await page.getByRole('option', { name: '全部' }).click();
    await shows('第 1–35 个，共 35 个');
    const stays = page.locator(`main [data-pick="${ids[30]}"]`);
    assert.ok(await stays.evaluate((el) => { const r = el.getBoundingClientRect(); return r.top > 0 && r.bottom < innerHeight; }), 'and where it was');
    await press(foot, '每页数量');
    await page.getByRole('option', { name: '每页 30 个' }).click();
    await shows('第 31–35 个，共 35 个');
    // at the upper end: back, and everything at once
    await press(top, '上一页');
    await shows('第 1–30 个，共 35 个');
    await press(top, '第 1 页，共 2 页');
    await page.getByRole('radio', { name: '全部', exact: true }).last().click();
    await shows('第 1–35 个，共 35 个');
    await top.getByRole('button', { name: '全部在一页' }).waitFor();
    await page.keyboard.press('Escape');
    await page.reload();
    await shows('第 1–35 个，共 35 个');
    assert.equal((await multimediaView.get('all')).pageSize, 'all');

    // what is searched for takes the place of the list, in the fields that are chosen
    const box = page.getByRole('search'), input = box.getByRole('textbox');
    await input.fill('sky');
    const words = page.getByRole('region', { name: '文字相符' });
    await words.getByText('15 个文件').waitFor();
    assert.equal(await page.locator('main [data-pick]').evaluateAll((all, mine) => all.every((el) => mine.includes(el.dataset.pick)), ids.slice(20)), true);
    await press(box, '标题');
    await page.getByText('没有包含这些文字的内容').waitFor();
    await page.getByRole('navigation', { name: '平台与作者' }).getByRole('link', { name: /Sky author/ }).waitFor();         // the name of an author does, and leads there
    await input.fill('cloud12');
    await words.getByText('1 个文件').waitFor();                                // the name of a picture belongs to the pictures
    await input.press('Enter');
    await page.waitForFunction((id) => document.activeElement.closest('[data-pick]')?.dataset.pick === id, ids[31]);

    // and only in what the page is about, until that is taken off
    await page.goto(base + '/#/multimedia/author/' + garden.authorId);
    await page.locator(`main [data-pick="${ids[0]}"]`).waitFor();
    await input.fill('cloud12');
    await page.getByText('没有找到相关内容').waitFor();
    await box.getByRole('button', { name: /查看全部多媒体/ }).click();
    await page.locator(`main [data-pick="${ids[31]}"]`).waitFor();
    assert.equal(await input.inputValue(), 'cloud12');
    assert.deepEqual(errors, []);
  } finally { await browser.close(); }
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
