import assert from 'node:assert/strict';
import { cp, readFile } from 'node:fs/promises';
import { createRequire } from 'node:module';
import { join } from 'node:path';
import { test } from 'node:test';
import { watchPage, withBackend } from '../test-support/backend.js';
import { request } from '../src/data/api/http.js';
import { exporter } from '../src/data/api/exporter.js';
import { readTasks, tasks, waitTask } from '../src/data/api/tasks.js';

const post = (path, body) => request(path, { method: 'POST', body });
const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=', 'base64');
async function fixture() {
  await post('/setup', {});
  const { id } = await post('/authors', { platformId: 'fanbox', name: 'Studio' });
  async function article(title, count) {
    const body = [];
    for (let i = 0; i < count; i++) {
      const upload = await fetch('/api/uploads?name=pic.png', { method: 'POST', body: png });
      body.push({ type: 'image', fileId: (await upload.json()).id });
    }
    const job = await post('/authors/' + id + '/posts', { title, body });
    const done = waitTask(job.taskId);
    await readTasks();
    await done;
    return request('/posts/' + job.postId);
  }
  const first = await article('First', 2);
  await article('Second', 1);
  return { author: id, first, day: first.publishedAt.slice(0, 10) };
}

test('Go export options, single day, truncated preview, scoped views, ZIP and range retry', {
  skip: !process.env.POSTPOCK_TEST_EXE, timeout: 30_000,
}, (t) => withBackend(t, async () => {
  const { author, first, day } = await fixture();
  const authorIds = [author];
  const options = await exporter.options({ scope: 'home', authorIds, language: 'zh-CN' });
  assert.deepEqual(options.fileTypes, [{ kind: 'image', ext: 'png', count: 3 }]);
  assert.equal(options.calendar[day], 2);
  const posts = await exporter.dayPosts({ authorIds, day });
  assert.equal(posts.find((p) => p.id === first.id).cover, '/media/' + first.coverId + '/small');
  const cfg = {
    mode: 'files', authorIds, dates: { mode: 'range', from: day, to: day }, dayPosts: [first.id], fileTypes: null, maxPerDir: 1,
    template: [{ type: 'key', kind: 'agg', id: 'authorName' }, { type: 'text', text: '/' }, { type: 'key', kind: 'data', id: 'exportTime' }],
    postTemplate: [{ type: 'key', kind: 'agg', id: 'authorName' }, { type: 'text', text: '/' }, { type: 'key', kind: 'data', id: 'postTitle' }],
  };
  const scope = 'author:' + author;
  await exporter.saveConfig(scope, cfg);
  assert.deepEqual(await exporter.lastConfig(scope), cfg);
  assert.equal(await exporter.lastConfig('home'), null);
  const plan = await exporter.preview(cfg);
  const folder = plan.root.dirs[0];
  assert.equal(folder.hidden, 1);
  assert.equal(folder.count, 2);
  assert.equal(folder.bytes, 2 * png.length);
  assert.equal((await exporter.preview({ ...cfg, fileTypes: [] })).files, 0);

  // The same selection as a post: one document that leads to its originals. The types chosen for files don't matter to it.
  const whole = await exporter.preview({ ...cfg, mode: 'posts', fileTypes: [] });
  assert.deepEqual([whole.posts, whole.files, whole.root.dirs.map((d) => [d.name, d.count, d.attachments])],
    [1, 3, [['Studio', 1, false], ['access', 2, true]]]);
  assert.deepEqual([whole.root.dirs[0].files[0].name, whole.root.dirs[0].files[0].kind], ['First.md', 'post']);
  const accepted = await exporter.start(whole);
  const ready = exporter.archive(accepted.taskId);
  await readTasks();
  const written = Buffer.from(await (await fetch((await ready).url)).arrayBuffer());
  for (const part of ['Studio/First.md', '# First', '![图片](../access/pic.png)', '![图片](../access/pic%281%29.png)', 'access/pic(1).png']) assert.ok(written.includes(Buffer.from(part)), part);
  assert.equal(tasks.getSnapshot().find((x) => x.id === accepted.taskId).result.posts, 1);

  const { taskId } = await exporter.start(plan);
  const waiting = exporter.archive(taskId);
  await readTasks();
  const { url } = await waiting;
  const response = await fetch(url);
  assert.equal(response.headers.get('content-type'), 'application/zip');
  const zip = Buffer.from(await response.arrayBuffer());
  assert.ok(zip.includes(Buffer.from('Studio/' + folder.files[0].name)));
  const tail = await fetch(url, { headers: { Range: 'bytes=40-' } });
  assert.equal(tail.status, 206);
  assert.deepEqual(Buffer.from(await tail.arrayBuffer()), zip.subarray(40));
  await tasks.clearHistory();
  assert.equal((await fetch(url)).status, 404);
}));

test('desktop and mobile export use the selected article and real server plan and download', {
  skip: !(process.env.POSTPOCK_TEST_EXE && process.env.POSTPOCK_BROWSER_TEST), timeout: 65_000,
}, (t) => withBackend(t, async ({ base, dir }) => {
  await cp('dist', join(dir, 'frontend'), { recursive: true });
  const { author, first } = await fixture();
  const { chromium } = createRequire(import.meta.url)('playwright');
  const browser = await chromium.launch({ channel: 'chrome', headless: true });
  const errors = [];
  try {
    for (const mobile of [false, true]) {
      const page = await browser.newPage({
        locale: 'zh-CN', reducedMotion: 'reduce', isMobile: mobile, hasTouch: mobile,
        viewport: mobile ? { width: 390, height: 844 } : { width: 1440, height: 960 },
      });
      page.setDefaultTimeout(7000);
      watchPage(page, base, errors);
      const btn = (name) => page.getByRole('button', { name, exact: true }).first();
      await page.goto(base + '/#/post/' + first.id);
      await page.getByText('First', { exact: true }).first().waitFor();
      if (mobile) {
        await btn('更多').click();
        await page.getByRole('dialog', { name: '更多' }).getByRole('button', { name: '导出' }).tap();
      } else await btn('导出').click();
      await page.getByText('已选 1 / 2', { exact: true }).waitFor();
      const start = btn('下载压缩包'), mode = (name) => page.getByRole('radio', { name });
      if (!mobile) {
        // As a post to begin with. There is nothing to choose from its files, nor keys that only tell files apart.
        assert.ok(await mode('文章').isChecked());
        await page.getByText('1 篇文章 · 2 个附件', { exact: false }).waitFor();
        await page.getByText(/_First\.md$/).waitFor();
        assert.equal(await page.getByText('文件类型', { exact: true }).count(), 0);
        const downloading = page.waitForEvent('download');
        const submitting = page.waitForRequest('**/api/exports');
        await start.click();
        const body = (await submitting).postDataJSON();
        assert.deepEqual([body.mode, body.postIds, 'extensions' in body], ['posts', [first.id], false]);
        const zip = await readFile(await (await downloading).path());
        for (const part of ['_First.md', '# First', 'access/pic(1).png']) assert.ok(zip.includes(Buffer.from(part)), part);
        assert.ok(!zip.includes(Buffer.from('# Second')));
        await btn('导出').click();
        await page.getByText('已选 1 / 2', { exact: true }).waitFor();
        await mode('仅文件').click();
      } else assert.ok(await mode('仅文件').isChecked());         // the last configuration is that of the author, on every device
      await page.getByText('First_001.png', { exact: true }).waitFor();
      await btn('图片').click();
      assert.ok(await start.isDisabled());
      await page.getByText('没有符合条件的文件', { exact: true }).waitFor();
      const preview = page.waitForResponse('**/api/exports/preview');
      await btn('图片').click();
      const { time } = await (await preview).json();
      const submitting = page.waitForRequest('**/api/exports');
      const downloading = page.waitForEvent('download');
      await start.click();
      const body = (await submitting).postDataJSON();
      assert.deepEqual(body.authorIds, [author]);
      assert.deepEqual(body.postIds, [first.id]);
      assert.equal(body.time, time);
      const download = await downloading;
      assert.match(download.url(), /\/api\/exports\/task_[^/]+\/archive$/);
      const zip = await readFile(await download.path());
      assert.ok(zip.includes(Buffer.from('First_002.png')));
      assert.ok(!zip.includes(Buffer.from('Second_')));
      if (!mobile) {
        await btn('任务').click();
        const again = page.waitForEvent('download');
        await btn('下载').click();
        assert.deepEqual(await readFile(await (await again).path()), zip);
        await page.keyboard.press('Escape');
        // A new scope must start from its own view, even in the same tab.
        await page.goto(base + '/#/');
        await page.getByText('Studio', { exact: true }).first().waitFor();
        await btn('导出').click();
        await btn('添加作者').click();
        await page.getByRole('checkbox', { name: 'Studio' }).click();
        await page.keyboard.press('Escape');
        await page.getByText('2 篇文章 · 3 个附件', { exact: false }).waitFor();
        const template = page.getByRole('textbox', { name: '文件名', exact: true });
        await template.focus();
        await btn('发布日期').waitFor();
        assert.equal(await btn('图片宽度').count(), 0);
        await page.keyboard.press('Escape');
        await mode('仅文件').click();
        await page.getByText('Second_001.png', { exact: true }).waitFor();
        await template.focus();
        await template.press('Control+a');
        await template.press('Backspace');
        await page.getByText('文件名不能为空', { exact: true }).waitFor();
        assert.ok(await start.isDisabled());
        await btn('原文件名').click();
        await page.keyboard.press('Escape');
        await page.getByText('pic(2).png', { exact: true }).waitFor();
        const local = await exporter.lastConfig('home');
        assert.deepEqual(local.template, [{ type: 'key', kind: 'data', id: 'name' }]);
        assert.equal(local.dayPosts, null);
        assert.deepEqual((await exporter.lastConfig('author:' + author)).dayPosts, [first.id]);
        const refresh = page.waitForResponse('**/api/exports/preview');
        await request('/settings', { method: 'PATCH', body: { language: 'en' } });
        assert.ok((await refresh).ok());
        await btn('Download ZIP').waitFor();
        await page.getByText('Original name', { exact: true }).first().waitFor();
        await request('/settings', { method: 'PATCH', body: { language: 'zh-CN' } });
      }
      await page.close();
    }
    assert.deepEqual(errors, []);
  } finally { await browser.close(); }
}));
