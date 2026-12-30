import { test } from 'node:test';
import { createRequire } from 'node:module';
import { cp, mkdir } from 'node:fs/promises';
import { join } from 'node:path';
import assert from 'node:assert/strict';
import { watchPage, withBackend } from '../test-support/backend.js';

test('Browser enters a fresh Go library, saves a file post and switches directories', {
  skip: !(process.env.POSTPOCK_TEST_EXE && process.env.POSTPOCK_BROWSER_TEST), timeout: 100_000,
}, (t) => withBackend(t, async ({ base, dir }) => {
  const { chromium } = createRequire(import.meta.url)('playwright');
  await cp('dist', join(dir, 'frontend'), { recursive: true });
  await mkdir(join(dir, 'Second'));
  const browser = await chromium.launch({ channel: 'chrome', headless: true });
  const context = await browser.newContext({ locale: 'zh-CN', reducedMotion: 'reduce', viewport: { width: 1440, height: 960 } });
  const page = await context.newPage();
  page.setDefaultTimeout(6500);
  const errors = [], requests = [];
  watchPage(page, base, errors);
  page.on('request', (req) => {
    const path = new URL(req.url()).pathname;
    if (path.startsWith('/api/') || path.startsWith('/media/')) requests.push(req.method() + ' ' + path);
  });
  page.on('console', (message) => {
    if (message.type() === 'error' && !message.text().includes('Failed to load resource')) errors.push(message.text().slice(0, 500));
  });
  const button = (name) => page.getByRole('button', { name, exact: true }).first();
  const click = (name) => button(name).click();
  const title = page.getByPlaceholder('标题', { exact: true });
  const image = {
    name: 'test.png', mimeType: 'image/png',
    buffer: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=', 'base64'),
  };
  try {
    await page.goto(base);
    await click('开始设置');
    await page.getByRole('switch', { name: '开启密码登录' }).click();
    for (const field of [0, 1]) await page.locator('input[type=password]').nth(field).fill('local-test');
    for (let i = 0; i < 3; i++) await click('下一步');
    await click('开始使用');
    await click('设置');
    await click('访问与安全');
    await click('立即锁定');
    const login = page.locator('input[type=password]');
    await login.fill('local-test');
    await login.press('Enter');
    await click('新增自定义平台');
    await page.locator('[role=dialog] input[data-autofocus]').first().fill('Drawing');
    await click('创建平台');
    await click('新增作者');
    await page.locator('[role=dialog] input[data-autofocus]').first().fill('Test author');
    await click('创建作者');
    await click('添加文章');
    await title.fill('UI article');
    await page.locator('.ProseMirror').fill('Hello from the article editor');
    // Fail the first transfer before any bytes reach the server.
    await page.route('**/api/uploads?*', (route) => route.abort(), { times: 1 });
    const choosing = page.waitForEvent('filechooser');
    await click('添加封面');
    await (await choosing).setFiles(image);
    await button('重试').waitFor();
    assert.equal(await button('0%').isEnabled(), false);
    const uploaded = page.waitForResponse((res) => res.url().includes('/api/uploads?'));
    await click('重试');
    assert.equal((await (await uploaded).json()).kind, 'image');
    await button('更换封面').waitFor();
    await page.locator('img[src^="/api/uploads/"]').first().evaluate((img) => img.decode());
    const doc = page.waitForEvent('filechooser');
    await click('文件');
    const attached = page.waitForResponse((res) => res.url().includes('/api/uploads?'));
    await (await doc).setFiles({ name: 'note.txt', mimeType: 'text/plain', buffer: Buffer.from('draft') });
    assert.equal((await (await attached).json()).kind, 'attachment');
    await click('添加');
    await click('打开');
    await page.getByText('Hello from the article editor', { exact: true }).first().waitFor();
    await page.getByText(/note.*txt/).first().waitFor();
    await click('编辑');
    await title.fill('Edited UI article');
    const second = await page.context().newPage();
    second.setDefaultTimeout(6000);
    await second.goto(page.url());
    await second.getByRole('button', { name: '编辑', exact: true }).first().click();
    await second.getByPlaceholder('标题', { exact: true }).fill('Concurrent edit');
    await second.getByRole('button', { name: '保存', exact: true }).click();
    await second.getByText('Concurrent edit', { exact: true }).first().waitFor();
    await second.close();
    await click('保存');
    await button('重新载入').waitFor();
    await click('覆盖');
    await page.getByText('Edited UI article', { exact: true }).first().waitFor();
    await page.setViewportSize({ width: 390, height: 844 });
    await page.reload();
    await page.getByText('Edited UI article', { exact: true }).first().waitFor();
    await page.locator('main img[src^="/media/"]').first().waitFor();
    assert.ok(requests.some((path) => /^GET \/media\/file_.*\/(small|medium|large)$/.test(path)));
    await page.setViewportSize({ width: 1440, height: 960 });
    await click('任务');
    await click('清空历史');
    await page.getByText('当前没有任务', { exact: true }).waitFor();
    await page.keyboard.press('Escape');
    await click('删除');
    await click('撤销');
    await page.getByText('Edited UI article', { exact: true }).first().waitFor();
    const revoke = await context.request.delete(base + '/api/session', { headers: { Origin: base } });
    assert.equal(revoke.status(), 200);
    await login.fill('local-test');
    await login.press('Enter');
    await page.getByText('Edited UI article', { exact: true }).first().waitFor();
    const spectator = await context.newPage();
    spectator.setDefaultTimeout(7000);
    await spectator.goto(page.url());
    await spectator.getByText('Edited UI article', { exact: true }).first().waitFor();
    await click('设置');
    await click('数据与备份');
    await page.getByText('管理', { exact: true }).first().click();
    await click('换成另一个文章库');
    await page.getByText('Second', { exact: true }).click();
    await click('选择此文件夹');
    await button('新增作者').waitFor();
    assert.equal(await page.getByText('Test author', { exact: true }).count(), 0);
    assert.ok(requests.includes('PUT /api/database'));
    await spectator.getByRole('button', { name: '新增作者', exact: true }).first().waitFor();
    assert.equal(await spectator.getByText('Edited UI article', { exact: true }).count(), 0);
    await spectator.close();
    const preferences = await page.evaluate(() => [...Object.keys(localStorage), ...Object.keys(sessionStorage)]);
    assert.ok(preferences.includes('postpock.ui.theme'));
    assert.deepEqual(preferences.filter((key) => !key.startsWith('postpock.ui.')), []);
    assert.deepEqual(errors, []);
  } catch (error) {
    console.error(page.url(), await page.locator('body').innerText({ timeout: 1000 }), requests.slice(-24), errors.slice(-3));
    throw error;
  } finally {
    await browser.close();
  }
}));
