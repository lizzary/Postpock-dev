import assert from 'node:assert/strict';
import { cp } from 'node:fs/promises';
import { createRequire } from 'node:module';
import { join } from 'node:path';
import { test } from 'node:test';
import { withBackend } from '../test-support/backend.js';

test('phone sign-in controls follow the host window, blocked handoff and verification', {
  skip: !(process.env.POSTPOCK_TEST_EXE && process.env.POSTPOCK_BROWSER_TEST), timeout: 45_000,
}, (t) => withBackend(t, async ({ base, dir }) => {
  await cp('dist', join(dir, 'frontend'), { recursive: true });
  const access = await (await fetch('/api/setup', {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}',
  })).json();
  const sites = await (await fetch('/api/connections')).json();
  const { chromium } = createRequire(import.meta.url)('playwright');
  const browser = await chromium.launch({ channel: 'chrome', headless: true });
  try {
    const page = await browser.newPage({
      locale: 'zh-CN', reducedMotion: 'reduce', viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true,
    });
    page.setDefaultTimeout(7000);
    const errors = [], actions = [];
    page.on('pageerror', (error) => errors.push(error.message));
    page.on('request', (request) => { if (/\/mock\/|remaining-/.test(request.url())) errors.push(request.url()); });
    // Let the service initialize the real connection store, then supply the
    // platform events that would require interactive sign-in on the host.
    await page.addInitScript(() => {
      window.EventSource = class extends EventSource {
        constructor(url) {
          super(url);
          this.addEventListener('connections', () => {
            window.publish = (topic, data) => this.dispatchEvent(new MessageEvent(topic, { data: JSON.stringify(data) }));
          }, { once: true });
        }
      };
    });
    await page.route('**/api/connections/**', (route) => {
      const request = route.request();
      actions.push(request.method() + ' ' + new URL(request.url()).pathname);
      return route.fulfill({ status: 202, json: { platformId: 'x', windowOnServer: true } });
    });
    await page.goto(base);
    await page.waitForFunction(() => typeof window.publish === 'function');
    await page.evaluate((data) => window.publish('access', { ...data, local: false }), access);
    const panel = page.getByRole('dialog', { name: '连接管理' });
    const show = (text) => panel.getByText(text).waitFor();
    const click = async (name) => {
      const response = page.waitForResponse('**/api/connections/**');
      await panel.getByRole('button', { name, exact: true }).click();
      await response;
    };
    const send = (patch) => page.evaluate((rows) => window.publish('connections', rows),
      sites.map((site) => site.platformId === 'x' ? { ...site, ...patch } : site));
    const step = (stage, details) => send({ progress: { kind: 'signIn', stage, ...details } });

    await page.getByRole('button', { name: '连接管理', exact: true }).click();
    await click('登录 X');
    await step('preparing', { downloaded: 1024, totalBytes: 4096 });
    await show(/1.0 KB \/ 4.0 KB/);
    await step('waiting', { windowClosed: true });
    await show(/登录窗口已关闭/);
    await click('重新打开');
    await step('waiting', { windowClosed: false });
    await show(/运行 PostPock 的电脑上打开 X/);
    await click('我已登录');
    await step('closing');
    await show('正在关闭登录窗口');
    await step('blocked');
    await show(/无法自动关闭/);
    await click('我已关闭');
    await step('blocked');
    await show(/仍未关闭/);
    await step('account');
    await show('正在确认账号');
    await step('authors', { authors: 17 });
    await panel.locator('svg text').filter({ hasText: '17' }).waitFor();
    await send({ state: 'connected', account: { id: '7', name: 'Reader' }, authorCount: 17 });
    await show('Reader');
    await show('17 位作者');
    await click('断开');
    await send({ state: 'disconnected' });
    await click('登录 X');
    await step('preparing');
    await click('取消');
    await send({ state: 'disconnected' });
    await panel.getByRole('button', { name: '登录 X' }).waitFor();
    await send({ state: 'expired', error: 'driverDownload' });
    await show(/浏览器驱动下载失败/);
    await panel.getByRole('button', { name: '重新登录' }).waitFor();
    const start = 'POST /api/connections/x/sign-in';
    assert.deepEqual(actions, [start, start, start + '/continue', start + '/continue',
      'DELETE /api/connections/x', start, 'DELETE /api/connections/x/sign-in']);
    assert.deepEqual(errors, []);
  } finally {
    await browser.close();
  }
}));
