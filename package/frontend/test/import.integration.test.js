import assert from 'node:assert/strict';
import { cp, mkdir, rename, writeFile } from 'node:fs/promises';
import { createRequire } from 'node:module';
import { join } from 'node:path';
import { test } from 'node:test';
import { watchPage, withBackend } from '../test-support/backend.js';
import { emit, events } from '../src/data/api/events.js';
import { request } from '../src/data/api/http.js';
import { importing } from '../src/data/api/importing.js';
import { readTasks, tasks } from '../src/data/api/tasks.js';

const post = (path, body) => request(path, { method: 'POST', body });
const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=', 'base64');

// All that is looked for in a Word file to see that it has a password.
const locked = Buffer.concat([Buffer.from('d0cf11e0a1b11ae1', 'hex'), Buffer.from('EncryptedPackage', 'utf16le')]);

/** What an unpacked export looks like: posts in folders of their own, and what they refer to beside them. */
async function unpacked(dir) {
  for (const folder of ['access', 'One/2026-01', 'Two']) await mkdir(join(dir, folder), { recursive: true });
  await writeFile(join(dir, 'access/pic.png'), png);
  await writeFile(join(dir, 'access/attached.md'), '# Not a post');
  await writeFile(join(dir, 'access/locked.docx'), locked);
  await writeFile(join(dir, 'access/torn.docx'), 'damaged');
  await writeFile(join(dir, 'One/2026-01/first.md'), '# First\n\n![pic](../../access/pic.png)');
  await writeFile(join(dir, 'Two/second.md'), '# Second\n\n[text](../access/attached.md)\n\n[locked](../access/locked.docx)');
  await writeFile(join(dir, 'Two/lost.md'), '# Lost\n\n![pic](../access/moved.png)');
  await writeFile(join(dir, 'Two/torn.md'), '# Torn\n\n[torn](../access/torn.docx)');
}
async function author() {
  await post('/setup', {});
  return post('/authors', { platformId: 'fanbox', name: 'Studio' });
}

test('a folder of an export is found without its attachments, and what failed can be tried again on its own', {
  skip: !process.env.POSTPOCK_TEST_EXE, timeout: 30_000,
}, (t) => withBackend(t, async ({ dir }) => {
  const studio = await author(), folder = join(dir, 'unpacked');
  await unpacked(folder);
  t.after(() => emit('reset'));
  const { files, truncated } = await importing.find(folder);
  assert.deepEqual([files.map((f) => f.name), truncated], [['first.md', 'lost.md', 'second.md', 'torn.md'], false]);
  const run = async (start) => {
    const told = Promise.withResolvers();
    const stop = events.subscribe((topic, data) => { if (topic === 'importDone') told.resolve(data); });
    await start();
    await readTasks();
    const news = await told.promise;
    stop();
    return { news, task: tasks.getSnapshot().find((x) => x.id === news.taskId) };
  };
  const { news, task } = await run(() => importing.start(studio, files));
  assert.deepEqual([news.posts.length, news.failed, task.result.files], [2, 2, 3]);
  const { rows, again } = importing.failures(task);
  assert.deepEqual(rows.map(({ name, reason, file }) => [name, reason, file.path]), [
    ['lost.md', 'notFound', files[1].path], ['torn.md', 'unreadableDocument', files[3].path],
  ]);
  const second = await request('/posts/' + news.posts[1]);
  // A document with a password is attached like any other file, a damaged one is not.
  assert.deepEqual([second.title, second.files.map((f) => f.name + '.' + f.extension)], ['Second', ['attached.md', 'locked.docx']]);

  await rename(join(folder, 'access/pic.png'), join(folder, 'access/moved.png'));
  await writeFile(join(folder, 'access/torn.docx'), locked);
  const retried = await run(again);
  assert.deepEqual([retried.news.posts.length, retried.news.failed], [2, 0]);
  assert.equal((await request('/authors/' + studio.id + '/posts')).total, 4);
}));

test('files are chosen in the file browser of the app and become posts of the author whose page it is', {
  skip: !(process.env.POSTPOCK_TEST_EXE && process.env.POSTPOCK_BROWSER_TEST), timeout: 60_000,
}, (t) => withBackend(t, async ({ base, dir }) => {
  await cp('dist', join(dir, 'frontend'), { recursive: true });
  const studio = await author(), folder = join(dir, 'unpacked');
  await unpacked(folder);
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
      await page.goto(base + '/#/author/' + studio.id);
      const window = page.getByRole('dialog', { name: '导入文章' }), box = (name) => window.getByRole('checkbox', { name, exact: true });
      if (mobile) {
        await page.getByRole('button', { name: '添加文章', exact: true }).first().tap();
        await page.getByRole('menuitem', { name: '导入文章' }).tap();
      } else await page.getByRole('main').getByRole('button', { name: '导入', exact: true }).first().click();
      // Straight to the folder by its path.
      await window.getByRole('listitem').first().waitFor();
      const way = window.getByRole('button', { name: '上一级' }).locator('xpath=following-sibling::div[1]');
      const area = await way.boundingBox();
      await way.click({ position: { x: area.width - 4, y: area.height / 2 } });
      await window.getByRole('textbox').fill(folder);
      await window.getByRole('textbox').press('Enter');
      const run = window.getByRole('button', { name: '导入', exact: true });
      await box('选中「One」里的全部文件').waitFor();
      assert.ok(await run.isDisabled());
      if (mobile) {
        await window.getByRole('button', { name: 'Two' }).tap();
        await box('second.md').tap();
      } else {
        for (const name of ['One', 'Two']) await box(`选中「${name}」里的全部文件`).click();
        await window.getByText('已选 4 篇', { exact: true }).waitFor();
        // One of them is left out again, which shows on its folder.
        await window.getByRole('button', { name: 'Two' }).click();
        await box('second.md').click();
        await window.getByRole('button', { name: '上一级' }).click();
        assert.equal(await box('选中「Two」里的全部文件').getAttribute('aria-checked'), 'mixed');
        assert.equal(await box('选中「One」里的全部文件').getAttribute('aria-checked'), 'true');
      }
      const submitting = page.waitForRequest('**/api/posts/import');
      await run.click();
      const body = (await submitting).postDataJSON();
      assert.deepEqual([body.platformId, body.authorId, body.paths.map((p) => p.split(/[\\/]/).pop())],
        ['fanbox', studio.id, mobile ? ['second.md'] : ['first.md', 'lost.md', 'torn.md']]);
      if (mobile) await page.getByText('已导入 1 篇文章', { exact: true }).first().waitFor();
      else {
        await page.getByText('已导入 1 篇文章，2 篇未能导入', { exact: true }).first().waitFor();
        await page.getByRole('button', { name: '查看', exact: true }).click();
        const result = page.getByRole('dialog', { name: '导入结果' });
        await result.getByText('lost.md', { exact: true }).waitFor();
        await result.getByText('无法读取其中的文档附件，它可能已损坏或过大', { exact: true }).waitFor();
        await result.getByRole('button', { name: '关闭', exact: true }).last().click();
      }
      await page.getByText(mobile ? 'Second' : 'First', { exact: true }).first().waitFor();
      await page.close();
    }
    assert.deepEqual(errors, []);
  } finally { await browser.close(); }
}));
