import assert from 'node:assert/strict';
import { cp } from 'node:fs/promises';
import { createRequire } from 'node:module';
import { join } from 'node:path';
import { test } from 'node:test';
import { withBackend } from '../test-support/backend.js';
import { request } from '../src/data/api/http.js';
import { readTasks, waitTask } from '../src/data/api/tasks.js';

test('Chrome snapshots: timeline, undo, confirmed clear, export, inspect, import and load with reset', {
  skip: !(process.env.POSTPOCK_TEST_EXE && process.env.POSTPOCK_BROWSER_TEST), timeout: 60_000,
}, (t) => withBackend(t, async ({ base, dir }) => {
  await cp('dist', join(dir, 'frontend'), { recursive: true });
  await request('/setup', { method: 'POST', body: {} });
  const author = await request('/authors', { method: 'POST', body: { name: 'Before', platformId: 'fanbox' } });
  const { chromium } = createRequire(import.meta.url)('playwright');
  const browser = await chromium.launch({ channel: 'chrome', headless: true });
  try {
    const page = await browser.newPage({ locale: 'zh-CN', reducedMotion: 'reduce', viewport: { width: 1380, height: 900 } });
    page.setDefaultTimeout(8500);
    const errors = [];
    page.on('pageerror', (error) => errors.push(error.message));
    page.on('request', (r) => { if (/\/mock\/|remaining-/.test(r.url())) errors.push(r.url()); });
    const dialog = (name) => page.getByRole('dialog', { name, exact: true });
    const click = (container, name) => container.getByRole('button', { name, exact: true }).click();
    const sheet = dialog('数据备份');
    const card = (name) => sheet.getByRole('option', { name: new RegExp('^' + name + ' ·') });
    const create = async (name) => {
      await click(sheet, '创建快照');
      const form = dialog('创建快照');
      await form.getByPlaceholder(/整理之前/).fill(name);
      await click(form, '创建快照');
      await card(name).waitFor();
    };
    await page.goto(base);
    await click(page, '设置');
    await click(dialog('设置'), '数据与备份');
    await dialog('设置').getByRole('button', { name: /数据备份/ }).click();
    await create('Initial');
    await request('/authors/' + author.id, { method: 'PATCH', body: { name: 'After' } });
    await sheet.getByText('After').waitFor();
    await create('Updated');

    await card('Initial').click();
    await click(sheet, '导出');
    const exporting = dialog('导出快照');
    await exporting.getByRole('textbox').fill(dir);
    const exportTask = page.waitForResponse('**/api/snapshots/export');
    await click(exporting, '导出 1 个快照');
    const { taskId } = await (await exportTask).json();
    const archive = waitTask(taskId);
    await readTasks();
    assert.equal((await archive).path, join(dir, 'PostPock.ppsnap'));

    await card('Updated').click();
    await click(sheet, '删除');
    await card('Updated').waitFor({ state: 'hidden' });
    await click(page, '撤销');
    await card('Updated').click();
    await click(sheet, '删除');
    await card('Updated').waitFor({ state: 'hidden' });
    await card('Initial').click();
    const last = page.waitForResponse((r) => r.request().method() === 'DELETE' && r.status() === 409);
    await click(sheet, '删除');
    assert.equal((await (await last).json()).code, 'last');
    await click(dialog('删除最后一个快照'), '清除快照记录');
    await sheet.getByText('还没有快照').waitFor();

    await click(sheet, '导入快照');
    const picker = dialog('选择快照文件');
    await picker.getByRole('option', { name: 'PostPock.ppsnap' }).click();
    await click(picker, '选择此文件');
    await dialog('导入快照').getByText('Initial').waitFor();
    await dialog('导入快照').getByText(/日 · [\d.]+ [KMG]?B · 包含 1 个快照/).waitFor();
    await click(dialog('导入快照'), '导入 1 个快照');
    await card('Initial').click();
    await click(sheet, '载入此快照');
    const loading = dialog('载入快照');
    await loading.getByText('载入前先为当前状态创建快照').click();
    const load = page.waitForRequest('**/api/snapshots/*/load');
    await click(loading, '载入');
    assert.deepEqual((await load).postDataJSON(), { saveBefore: true });
    await sheet.waitFor({ state: 'hidden' });
    await page.locator('main').getByText('Before', { exact: true }).first().waitFor();
    assert.equal((await request('/snapshots')).snapshots.length, 2);
    assert.deepEqual(errors, []);
  } finally {
    await browser.close();
  }
}));
