import assert from 'node:assert/strict';
import { cp, mkdir } from 'node:fs/promises';
import { createRequire } from 'node:module';
import { join } from 'node:path';
import { test } from 'node:test';
import { watchPage, withBackend } from '../test-support/backend.js';
import { readConnections } from '../src/data/api/connections.js';
import { request } from '../src/data/api/http.js';
import { library } from '../src/data/api/library.js';
import { sync } from '../src/data/api/sync.js';
import { waitTask } from '../src/data/api/tasks.js';

// The service creates both libraries. Seed the closed, disposable one with a
// previous check and an expired account. No browser profile or platform login.
async function previousCheck(dir, { large = false } = {}) {
  const { DatabaseSync } = await import('node:sqlite');
  await request('/setup', { method: 'POST', body: {} });
  const original = join(dir, 'data'), other = join(dir, 'other');
  await mkdir(other);
  const change = (path) => request('/database', { method: 'PUT', body: { path } });
  await change(other);
  {
    using db = new DatabaseSync(join(original, 'postpock.db'));
    db.exec(`
      INSERT INTO connections(platform_id,account,invalid)
        SELECT pk,'{"id":"12","name":"Reader"}',1 FROM platforms WHERE id IN ('x','fanbox');
      INSERT INTO account_authors(platform_id,remote_id,handle,name,profile)
        SELECT pk,'50','reader_'||id,'Creator '||id,'{"following":true}' FROM platforms WHERE id IN ('x','fanbox');
      INSERT INTO authors(id,platform_id,handle,name)
        SELECT 'author_'||id,pk,'saved_'||id,'Local '||id FROM platforms WHERE id IN ('x','fanbox');
      INSERT INTO checklists(author_id,checked_at) SELECT pk,5000 FROM authors;
      WITH entries(remote,status,reason,stamp) AS (VALUES
        ('42','updated',NULL,4000),('43','synced','gone',3000),
        ('44','unsynced',NULL,2000),('45','unavailable','noAccess',NULL))
      INSERT INTO checklist_items(author_id,remote_id,status,reason,title,published_at,source_url)
        SELECT a.pk,remote,status,reason,a.id||' '||remote,stamp,'https://example.test/posts/'||remote
        FROM entries CROSS JOIN authors a;
      INSERT INTO posts(id,author_id,remote_id,title,title_key,published_at,archived_at,body,language,
                        fingerprint,source_hash,parser_version,local_modified,edited_at)
        SELECT 'post_'||a.id||'_'||i.remote_id,a.pk,i.remote_id,'Edited '||a.id,'edited',1000,2000,
               '[]','en','{}','hash',1,i.remote_id='42',5000
        FROM checklist_items i JOIN authors a ON a.pk=i.author_id WHERE i.status IN ('synced','updated');
    `);
    if (large) db.exec(`
      WITH RECURSIVE seq(n) AS (VALUES (1) UNION ALL SELECT n+1 FROM seq WHERE n<10000)
      INSERT INTO checklist_items(author_id,remote_id,status,title,published_at,plan)
        SELECT a.pk,'long-'||n,'unsynced','Long list '||n,5000+n,printf('%080d',n)
        FROM seq CROSS JOIN authors a WHERE a.id='author_x';
    `);
  }
  await change(original);
}

test('Go service: saved account directories, membership, checklists and one task per platform', {
  skip: !process.env.POSTPOCK_TEST_EXE, timeout: 30_000,
}, (t) => withBackend(t, async ({ dir }) => {
  await previousCheck(dir);
  await readConnections();
  const { accounts, authors } = await sync.scope();
  assert.equal(accounts.length, 2);
  assert.ok(accounts.every((p) => p.connection === 'expired'));
  const fresh = authors.filter((a) => !a.inLibrary);
  assert.equal(fresh.length, 2);
  assert.notEqual(fresh[0].id, fresh[1].id);
  const added = await sync.addAuthors(fresh);
  assert.equal(added.size, 2);
  const after = await sync.scope();
  assert.equal(after.authors.length, 4);
  assert.ok(after.authors.every((a) => a.inLibrary));
  for (const a of fresh) assert.equal(after.authors.find((x) => x.id === added.get(a.id)).platformId, a.platformId);
  assert.equal(await sync.refreshAuthors({ platformId: 'x' }), null);

  const local = ['author_x', 'author_fanbox'];
  const lists = await sync.checklists(local);
  assert.equal(lists.length, 2);
  assert.notEqual(lists[0].items[0].key, lists[1].items[0].key);
  for (const { authorId, items } of lists) {
    assert.deepEqual(items.map((i) => i.status), ['updated', 'synced', 'unsynced', 'unavailable']);
    assert.equal(items[0].modified.title, 'Edited ' + authorId);
    assert.ok(items[0].modified.parts.includes('published'));
    assert.equal(items[0].url, 'https://example.test/posts/42');
    assert.equal(items[1].hidden, true);
    assert.equal((await library.post(items[1].postId)).hidden, true);
    assert.equal((await library.post(items[0].postId)).hidden, false);
    assert.equal((await library.wouldDelete({ authorId })).hiddenCount, 1);
    assert.equal((await library.author(authorId)).stats.unsynced, 1);
    assert.equal(items[1].reason, 'gone');
    assert.equal(items[3].reason, 'noAccess');
    assert.equal(items[3].publishedAt, '');
  }
  const selected = lists.map((l) => ({ ...l.items[0], overwrite: true }));
  for (const submit of [() => sync.checkStatus(local), () => sync.submit('sync', selected), () => sync.submit('update-check', selected)]) {
    const { taskIds } = await submit();
    assert.equal(new Set(taskIds).size, 2);
    for (const id of taskIds) await assert.rejects(waitTask(id), { code: 'connectionExpired' });
  }
  assert.deepEqual(await sync.checklists(local), lists);
}));

test('Go service: ignore survives reopening, keeps availability reasons and only reverses changed rows', {
  skip: !process.env.POSTPOCK_TEST_EXE, timeout: 30_000,
}, (t) => withBackend(t, async ({ dir }) => {
  await previousCheck(dir);
  await readConnections();
  const lists = await sync.checklists(['author_x', 'author_fanbox']);
  const [, hidden, first, blocked] = lists.find((l) => l.authorId === 'author_x').items;
  const other = lists.find((l) => l.authorId === 'author_fanbox').items[2];
  const saved = await sync.ignore([first], true);
  assert.deepEqual(saved.changed, [first]);
  assert.deepEqual((await sync.submit('sync', [first])).taskIds, []);
  const batch = await sync.ignore([first, hidden, blocked, other, { authorId: first.authorId, remoteId: 'missing' }], true);
  assert.deepEqual(batch.changed, [blocked, other]);
  const counts = async () => (await sync.scope()).authors.find((a) => a.id === first.authorId).counts;
  assert.deepEqual(await counts(), { synced: 1, updated: 1, unsynced: 0, unavailable: 0, ignored: 2 });
  assert.equal((await library.author(first.authorId)).stats.unsynced, 0);
  const current = async () => (await sync.checklists([first.authorId]))[0].items;
  const marked = await current();
  assert.equal(marked[1].ignored, false);
  assert.equal(marked[2].ignored, true);
  assert.equal(marked[2].status, 'unsynced');
  assert.equal(marked[3].ignored, true);
  assert.equal(marked[3].reason, 'noAccess');
  await batch.undo();
  assert.equal((await counts()).ignored, 1);
  assert.equal((await counts()).unavailable, 1);
  assert.equal((await library.author(other.authorId)).stats.unsynced, 1);
  for (const path of ['other', 'data']) await request('/database', { method: 'PUT', body: { path: join(dir, path) } });
  assert.equal((await current())[2].ignored, true);
  await sync.ignore([first], false);
  assert.equal((await counts()).ignored, 0);
  assert.equal((await library.author(first.authorId)).stats.unsynced, 1);
}));

test('browser: failed ignore rolls back, other tabs update and undo remains available after closing', {
  skip: !(process.env.POSTPOCK_TEST_EXE && process.env.POSTPOCK_BROWSER_TEST), timeout: 50_000,
}, (t) => withBackend(t, async ({ base, dir }) => {
  await previousCheck(dir);
  await cp('dist', join(dir, 'frontend'), { recursive: true });
  const { chromium } = createRequire(import.meta.url)('playwright');
  const browser = await chromium.launch({ channel: 'chrome', headless: true });
  try {
    const errors = [];
    const open = async () => {
      const page = await browser.newPage({ locale: 'zh-CN', reducedMotion: 'reduce', viewport: { width: 1320, height: 900 } });
      page.setDefaultTimeout(7000);
      watchPage(page, base, errors);
      await page.goto(base);
      await page.getByRole('button', { name: '同步', exact: true }).click();
      const sheet = page.getByRole('dialog', { name: '同步', exact: true });
      const row = sheet.getByRole('checkbox', { name: 'author_x 44', exact: true });
      await row.waitFor();
      const toggle = (on) => sheet.getByRole('button', { name: (on ? '忽略' : '取消忽略') + ': author_x 44', exact: true }).click();
      return { page, sheet, row, toggle };
    };
    const a = await open(), b = await open();
    const release = Promise.withResolvers();
    await a.page.route('**/api/sync/ignored', async (route) => {
      await release.promise;
      await route.fulfill({ status: 409, json: { code: 'busy' } });
    }, { times: 1 });
    try {
      await a.toggle(true);
      await a.row.waitFor({ state: 'hidden' });
      assert.equal(await b.row.isVisible(), true);
    } finally { release.resolve(); }
    await a.row.waitFor();
    await a.toggle(true);
    await b.row.waitFor({ state: 'hidden' });
    await a.sheet.getByRole('button', { name: '关闭', exact: true }).click();
    await a.page.getByRole('button', { name: '撤销', exact: true }).click();
    await b.row.waitFor();
    const [response] = await Promise.all([b.page.waitForResponse('**/api/sync/ignored'), b.toggle(true)]);
    assert.equal(response.status(), 200);
    await a.page.reload();
    await a.page.getByRole('button', { name: '同步', exact: true }).click();
    await a.sheet.getByRole('button', { name: /^已忽略\s*1$/ }).filter({ hasText: '已忽略' }).click();
    await a.toggle(false);
    await b.row.waitFor();
    assert.deepEqual(errors, []);
  } finally {
    await browser.close();
  }
}));

test('browser: loading, retry and range selection across a 10,000-post checklist', {
  skip: !(process.env.POSTPOCK_TEST_EXE && process.env.POSTPOCK_BROWSER_TEST), timeout: 50_000,
}, (t) => withBackend(t, async ({ base, dir }) => {
  await previousCheck(dir, { large: true });
  await cp('dist', join(dir, 'frontend'), { recursive: true });
  const { chromium } = createRequire(import.meta.url)('playwright');
  const browser = await chromium.launch({ channel: 'chrome', headless: true });
  try {
    const page = await browser.newPage({ locale: 'zh-CN', reducedMotion: 'reduce', viewport: { width: 1320, height: 900 } });
    page.setDefaultTimeout(8000);
    const errors = [];
    watchPage(page, base, errors);
    const release = Promise.withResolvers();
    await page.route('**/api/sync/checklists?*', async (route) => {
      await release.promise;
      await route.fulfill({ status: 409, json: { code: 'busy' } });
    }, { times: 1 });
    await page.goto(base);
    const sheet = page.getByRole('dialog', { name: '同步', exact: true });
    try {
      await Promise.all([
        page.waitForRequest('**/api/sync/checklists?*'),
        page.getByRole('button', { name: '同步', exact: true }).click(),
      ]);
      await sheet.getByRole('status', { name: '正在载入' }).waitFor();
    } finally { release.resolve(); }
    await sheet.getByRole('button', { name: '重试', exact: true }).click();
    const row = (name) => sheet.getByRole('checkbox', { name, exact: true });
    const top = row('Long list 10000'), end = row('author_x 44');
    await top.click();
    assert.ok(await sheet.locator('[data-pick]').count() < 200);
    assert.ok(await sheet.locator('[role=presentation] [data-status]').count() < 600);
    const scroll = (locator, bottom) => locator.evaluate((el, down) => {
      while (el && getComputedStyle(el).overflowY !== 'auto') el = el.parentElement;
      if (el.scrollWidth > el.clientWidth) throw new Error('checklist overflows at ' + innerWidth);
      el.scrollTop = down ? el.scrollHeight : 0;
    }, bottom);
    await scroll(top, true);
    await end.click({ modifiers: ['Shift'] });
    await sheet.locator('footer').getByText('已选 10001 篇', { exact: true }).waitFor();
    await top.waitFor({ state: 'detached' });
    await page.setViewportSize({ width: 768, height: 1024 });
    await top.waitFor();
    assert.equal(await top.isChecked(), true);
    await scroll(top, true);
    await end.waitFor();
    assert.equal(await end.isChecked(), true);
    await page.setViewportSize({ width: 390, height: 844 });
    await sheet.getByRole('button', { name: /同步清单/ }).click();
    await top.waitFor();
    await scroll(top, true);
    await end.waitFor();
    assert.equal(await end.isChecked(), true);
    assert.ok(await sheet.locator('[data-pick]').count() < 200);
    assert.deepEqual(errors, []);
  } finally {
    await browser.close();
  }
}));

test('phone: add from a directory, monitor both checks and only overwrite confirmed posts', {
  skip: !(process.env.POSTPOCK_TEST_EXE && process.env.POSTPOCK_BROWSER_TEST), timeout: 50_000,
}, (t) => withBackend(t, async ({ base, dir }) => {
  await previousCheck(dir);
  await cp('dist', join(dir, 'frontend'), { recursive: true });
  const sites = await request('/connections');
  const { chromium } = createRequire(import.meta.url)('playwright');
  const browser = await chromium.launch({ channel: 'chrome', headless: true });
  try {
    const page = await browser.newPage({
      locale: 'zh-CN', reducedMotion: 'reduce', viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true,
    });
    page.setDefaultTimeout(6500);
    const errors = [];
    watchPage(page, base, errors);
    // Substitute only the sign-in and successful check events. Directory
    // membership, checklist data and sync/update submissions use Go and SQLite.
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
    const publish = (topic, data) => page.evaluate(([name, rows]) => window.publish(name, rows), [topic, data]);
    await page.route('**/api/sync/checks', (route) => route.fulfill({ status: 202, json: { taskIds: ['first', 'second'] } }));
    await page.goto(base);
    await page.waitForFunction(() => typeof window.publish === 'function');
    await publish('connections', sites.map((c) => ({ ...c, state: 'connected' })));
    await page.getByRole('button', { name: '同步', exact: true }).click();
    const sheet = page.getByRole('dialog', { name: '同步', exact: true });
    const picker = sheet.locator('aside input');
    await picker.fill('Creator x');
    await sheet.getByRole('checkbox', { name: /Creator x/ }).tap();
    const [added] = await Promise.all([
      page.waitForResponse('**/api/connections/x/authors/add'),
      sheet.getByRole('button', { name: '加入文章库（1）', exact: true }).tap(),
    ]);
    const [id] = await added.json();
    await picker.fill('');
    const [checking, snapshot] = await Promise.all([
      page.waitForRequest('**/api/sync/checks'),
      page.waitForResponse('**/api/tasks'),
      sheet.getByRole('button', { name: /检查文章同步状态.*3/ }).tap(),
    ]);
    assert.deepEqual(checking.postDataJSON().authorIds.sort(), [id, 'author_x', 'author_fanbox'].sort());
    assert.equal(checking.postDataJSON().sinceLastSync, true);
    await snapshot.finished();
    const first = { type: 'status-check', id: 'first', platform: 'x', state: 'done', done: 2, total: 2 };
    const second = { type: 'status-check', id: 'second', platform: 'fanbox', state: 'active', stage: 'listing', listed: 7, done: 0, total: 1 };
    await publish('tasks', [first, second]);
    await sheet.getByText(/已读取 7 篇/).waitFor();
    await publish('tasks', [first, { ...second, state: 'done', done: 1 }]);

    const row = (name) => sheet.getByRole('checkbox', { name, exact: true });
    await row('author_x 44').tap();
    await sheet.getByRole('button', { name: '忽略 1 篇', exact: true }).tap();
    await sheet.getByRole('button', { name: /^全部\s*8/ }).tap();
    await sheet.getByText('已删除或不存在', { exact: true }).first().waitFor();
    await sheet.getByText('当前账号无权查看', { exact: true }).first().waitFor();
    await row('author_x 42').tap();
    await row('author_fanbox 42').tap();
    await sheet.getByRole('button', { name: '同步 2 篇', exact: true }).tap();
    const confirm = page.getByRole('dialog', { name: '覆盖本地修改' });
    await confirm.getByRole('checkbox', { name: /Edited author_x/ }).tap();
    const [accepted] = await Promise.all([
      page.waitForResponse('**/api/sync/runs'),
      confirm.getByRole('button', { name: '覆盖 1 篇' }).tap(),
    ]);
    assert.deepEqual(accepted.request().postDataJSON().items, [{ authorId: 'author_fanbox', remoteId: '42', overwrite: true }]);
    assert.equal(accepted.status(), 202);
    await confirm.waitFor({ state: 'hidden' });
    await row('author_x 43').tap();
    const [response] = await Promise.all([
      page.waitForResponse('**/api/sync/updates'),
      sheet.getByRole('button', { name: '检查更新 1 篇' }).tap(),
    ]);
    assert.deepEqual(response.request().postDataJSON().items, [{ authorId: 'author_x', remoteId: '43' }]);
    assert.equal(response.status(), 202);
    // The service has no live credentials, so an accepted job must still
    // report its terminal error. A reconnect is required for another check.
    await page.getByText(/平台登录已失效，请重新连接/).first().waitFor();
    await publish('connections', sites);
    await sheet.getByRole('button', { name: /选择作者/ }).tap();
    await sheet.getByRole('button', { name: '去连接', exact: true }).first().waitFor();
    assert.equal(await sheet.getByRole('button', { name: '检查文章同步状态', exact: true }).isDisabled(), true);
    assert.deepEqual(errors, []);
  } finally {
    await browser.close();
  }
}));
