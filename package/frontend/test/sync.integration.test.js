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
import { updates } from '../src/data/api/updates.js';

const body = (...lines) => lines.map((text) => ({ type: 'paragraph', runs: [{ text }] }));
// What is saved of post 42, and what was fetched of it since: for one author there is more now, for the other less.
const SAVED = ['The first line', 'A second line with a few words', 'The last line'];
const FETCHED = { author_x: ['The first line', 'The last line'], author_fanbox: [...SAVED, 'One more line'] };
const lines = (n, line) => Array.from({ length: n }, (_, i) => line(i + 1));

// The service creates both databases. Seed the closed, disposable one with
// lists and updates that were fetched before, and an expired account. No
// browser profile or platform login.
async function fetchedBefore(dir, { large = false, saved = SAVED, fetched = FETCHED } = {}) {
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
      INSERT INTO post_lists(author_id,fetched_at) SELECT pk,5000 FROM authors;
      WITH entries(remote,reason,stamp) AS (VALUES ('42',NULL,4000),('43','gone',3000),('44',NULL,2000),('45','noAccess',NULL))
      INSERT INTO listed_posts(author_id,remote_id,reason,title,published_at,source_url)
        SELECT a.pk,remote,reason,a.id||' '||remote,stamp,'https://example.test/posts/'||remote
        FROM entries CROSS JOIN authors a;
      INSERT INTO posts(id,author_id,remote_id,title,title_key,published_at,archived_at,body,language,
                        fingerprint,source_hash,local_modified,edited_at)
        SELECT 'post_'||a.id||'_'||i.remote_id,a.pk,i.remote_id,'Edited '||a.id,'edited',1000,2000,
               '${JSON.stringify(body(...saved))}','en','{}','hash',i.remote_id='42',5000
        FROM listed_posts i JOIN authors a ON a.pk=i.author_id WHERE i.remote_id IN ('42','43');
    `);
    const wait = db.prepare(`INSERT INTO post_updates(post_id,id,fetched_at,source_hash,content,files,documents)
      SELECT pk,?,6000,'newer',?,'[]','{}' FROM posts WHERE id=?`);
    for (const [author, text] of Object.entries(fetched)) {
      const publishedAt = '2026-01-02T03:04:05Z', title = 'New ' + author;
      wait.run('update_' + author, JSON.stringify({
        Post: { title, subtitle: '', publishedAt, coverId: '', body: body(...text) },
        Source: { Platform: author.slice(7), Hash: 'newer', Post: { ID: '42', URL: 'https://example.test/posts/42', Title: title, PublishedAt: publishedAt }, Files: {} },
      }), `post_${author}_42`);
    }
    if (large) db.exec(`
      WITH RECURSIVE seq(n) AS (VALUES (1) UNION ALL SELECT n+1 FROM seq WHERE n<10000)
      INSERT INTO listed_posts(author_id,remote_id,title,published_at,plan)
        SELECT a.pk,'long-'||n,'Long list '||n,5000+n,printf('%080d',n)
        FROM seq CROSS JOIN authors a WHERE a.id='author_x';
    `);
  }
  await change(original);
}

test('Go service: saved account directories, membership, post lists and one task per platform', {
  skip: !process.env.POSTPOCK_TEST_EXE, timeout: 30_000,
}, (t) => withBackend(t, async ({ dir }) => {
  await fetchedBefore(dir);
  await readConnections();
  const { platforms, authors } = await sync.scope();
  assert.equal(platforms.length, 2);
  assert.ok(platforms.every((p) => p.connection === 'expired'));
  const fresh = authors.filter((a) => !a.inLibrary);
  assert.equal(fresh.length, 2);
  assert.notEqual(fresh[0].id, fresh[1].id);
  const added = await sync.addAuthors(fresh);
  assert.equal(added.size, 2);
  const after = await sync.scope();
  assert.equal(after.authors.length, 4);
  assert.ok(after.authors.every((a) => a.inLibrary));
  for (const a of fresh) assert.equal(after.authors.find((x) => x.id === added.get(a.id)).platformId, a.platformId);
  assert.equal(await sync.refreshAuthors('x'), null);

  const local = ['author_x', 'author_fanbox'];
  const lists = await sync.lists(local);
  assert.equal(lists.length, 2);
  assert.notEqual(lists[0].items[0].key, lists[1].items[0].key);
  for (const { authorId, items } of lists) {
    assert.deepEqual(items.map((i) => i.status), ['updated', 'synced', 'unsynced', 'unavailable']);
    assert.ok(items[0].modified.parts.includes('publishedAt'));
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
  const all = lists.flatMap((l) => l.items), saved = all.filter((i) => i.postId), missing = all.filter((i) => i.status === 'unsynced');
  for (const submit of [() => sync.fetchLists(local), () => sync.save(missing), () => sync.fetchUpdates(saved)]) {
    const { taskIds } = await submit();
    assert.equal(new Set(taskIds).size, 2);
    for (const id of taskIds) await assert.rejects(waitTask(id), { code: 'connectionExpired' });
  }
  assert.deepEqual(await sync.lists(local), lists);
}));

test('Go service: an update waits until it is applied or discarded, and only what was looked at is', {
  skip: !process.env.POSTPOCK_TEST_EXE, timeout: 30_000,
}, (t) => withBackend(t, async ({ dir }) => {
  await fetchedBefore(dir);
  const of = (list, author) => list.find((u) => u.authorId === author);
  const list = await updates.list(), less = of(list, 'author_x'), more = of(list, 'author_fanbox');
  assert.equal(list.length, 2);
  assert.ok(less.changed && less.difference.less && less.difference.characters < 0 && !more.difference.less && more.modified);
  const { before, after } = await updates.detail(less.postId);
  assert.deepEqual([before.blocks.length, after.blocks.length, after.title], [3, 2, 'New author_x']);

  // somebody else edits the post after it was looked at
  await library.updatePost(more.postId, { revision: more.revision, title: 'Later' });
  assert.deepEqual(await updates.apply([more]), { applied: [], conflicts: [more.postId] });
  assert.equal((await library.post(more.postId)).title, 'Later');
  const now = of(await updates.list(), 'author_fanbox');
  assert.deepEqual(await updates.apply([now]), { applied: [more.postId], conflicts: [] });
  const post = await library.post(more.postId);
  assert.deepEqual([post.title, post.blocks.length], ['New author_fanbox', 4]);

  const { settle } = updates.decline([less]);
  assert.equal((await updates.list()).length, 1);
  await settle();
  assert.deepEqual(await updates.list(), []);
  assert.equal((await library.post(less.postId)).title, 'Edited author_x');
  const statuses = (await sync.lists(['author_x', 'author_fanbox'])).map((l) => l.items[0]).map((i) => [i.status, !!i.modified]);
  assert.deepEqual(statuses.sort(), [['synced', false], ['synced', true]]);
}));

test('Go service: ignore survives reopening, keeps availability reasons and only reverses changed rows', {
  skip: !process.env.POSTPOCK_TEST_EXE, timeout: 30_000,
}, (t) => withBackend(t, async ({ dir }) => {
  await fetchedBefore(dir);
  await readConnections();
  const lists = await sync.lists(['author_x', 'author_fanbox']);
  const [, hidden, first, blocked] = lists.find((l) => l.authorId === 'author_x').items;
  const other = lists.find((l) => l.authorId === 'author_fanbox').items[2];
  const saved = await sync.ignore([first], true);
  assert.deepEqual(saved.changed, [first]);
  assert.deepEqual((await sync.save([first])).taskIds, []);
  const batch = await sync.ignore([first, hidden, blocked, other, { authorId: first.authorId, remoteId: 'missing' }], true);
  assert.deepEqual(batch.changed, [blocked, other]);
  const counts = async () => (await sync.scope()).authors.find((a) => a.id === first.authorId).counts;
  assert.deepEqual(await counts(), { synced: 1, updated: 1, unsynced: 0, unavailable: 0, ignored: 2 });
  assert.equal((await library.author(first.authorId)).stats.unsynced, 0);
  const current = async () => (await sync.lists([first.authorId]))[0].items;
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
  await fetchedBefore(dir);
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

test('browser: loading, retry and range selection across a list of 10,000 posts', {
  skip: !(process.env.POSTPOCK_TEST_EXE && process.env.POSTPOCK_BROWSER_TEST), timeout: 50_000,
}, (t) => withBackend(t, async ({ base, dir }) => {
  await fetchedBefore(dir, { large: true });
  await cp('dist', join(dir, 'frontend'), { recursive: true });
  const { chromium } = createRequire(import.meta.url)('playwright');
  const browser = await chromium.launch({ channel: 'chrome', headless: true });
  try {
    const page = await browser.newPage({ locale: 'zh-CN', reducedMotion: 'reduce', viewport: { width: 1320, height: 900 } });
    page.setDefaultTimeout(8000);
    const errors = [];
    watchPage(page, base, errors);
    const release = Promise.withResolvers();
    await page.route('**/api/sync/lists?*', async (route) => {
      await release.promise;
      await route.fulfill({ status: 409, json: { code: 'busy' } });
    }, { times: 1 });
    await page.goto(base);
    const sheet = page.getByRole('dialog', { name: '同步', exact: true });
    try {
      await Promise.all([
        page.waitForRequest('**/api/sync/lists?*'),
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
      if (el.scrollWidth > el.clientWidth) throw new Error('the list overflows at ' + innerWidth);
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
    await sheet.getByRole('button', { name: /^2\s*文章列表/ }).click();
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

test('browser: an update is compared first, and one that loses content is warned about and never picked by itself', {
  skip: !(process.env.POSTPOCK_TEST_EXE && process.env.POSTPOCK_BROWSER_TEST), timeout: 50_000,
}, (t) => withBackend(t, async ({ base, dir }) => {
  await fetchedBefore(dir);
  await cp('dist', join(dir, 'frontend'), { recursive: true });
  const { chromium } = createRequire(import.meta.url)('playwright');
  const browser = await chromium.launch({ channel: 'chrome', headless: true });
  try {
    const page = await browser.newPage({ locale: 'zh-CN', reducedMotion: 'reduce', viewport: { width: 1320, height: 900 } });
    page.setDefaultTimeout(7000);
    const errors = [];
    watchPage(page, base, errors);
    await page.goto(base);
    await page.getByRole('button', { name: '同步', exact: true }).click();
    const sheet = page.getByRole('dialog', { name: '同步', exact: true });
    await sheet.getByText('有 2 篇文章的更新等待确认', { exact: true }).waitFor();
    await sheet.getByRole('button', { name: '查看差异', exact: true }).first().click();
    const review = page.getByRole('dialog', { name: '确认更新' });
    const title = (author) => review.getByRole('listitem').filter({ hasText: 'Edited ' + author });
    // both were modified here, so neither is picked
    assert.equal(await review.getByRole('button', { name: '更新 0 篇', exact: true }).isDisabled(), true);

    await title('author_x').getByRole('button').click();
    const warning = review.getByRole('alert');
    await warning.getByRole('heading', { name: '更新后，这篇文章的内容会变少' }).waitFor();
    await warning.getByText(/减少 \d+ 个字/).waitFor();
    await warning.getByText(/作者在平台上删除了部分内容.*网络问题/).waitFor();
    await review.locator('[data-kind="removed"]').getByText('A second line with a few words').waitFor();
    await title('author_fanbox').getByRole('button').click();
    await review.locator('[data-kind="added"]').getByText('One more line').waitFor();
    assert.equal(await warning.count(), 0);
    await review.getByRole('radio', { name: '左右对照' }).click();
    await review.getByText('新版本', { exact: true }).waitFor();

    // only what is picked is applied, in the version that is shown
    await title('author_fanbox').getByRole('checkbox').click();
    const [applied] = await Promise.all([page.waitForResponse('**/api/sync/updates/apply'), review.getByRole('button', { name: '更新 1 篇', exact: true }).click()]);
    assert.deepEqual(applied.request().postDataJSON().items, [{ postId: 'post_author_fanbox_42', id: 'update_author_fanbox', revision: 1 }]);
    await page.getByText('已更新「Edited author_fanbox」').waitFor();

    // keeping the other can be undone, and until then nobody has been told
    const discards = [];
    page.on('request', (r) => { if (r.url().endsWith('/updates/discard')) discards.push(r.postDataJSON()); });
    await review.getByRole('button', { name: '保留当前版本', exact: true }).click();
    await review.waitFor({ state: 'hidden' });
    await sheet.getByText(/等待确认/).first().waitFor({ state: 'hidden' });
    await page.getByRole('button', { name: '撤销', exact: true }).click();
    await sheet.getByText('有 1 篇文章的更新等待确认', { exact: true }).waitFor();
    assert.deepEqual(discards, []);
    await sheet.getByRole('button', { name: '查看差异', exact: true }).first().click();
    await review.getByRole('button', { name: '保留当前版本', exact: true }).click();
    await Promise.all([page.waitForResponse('**/api/sync/updates/discard'), page.getByRole('button', { name: '关闭提示' }).click()]);
    assert.equal((await library.post('post_author_x_42')).title, 'Edited author_x');
    assert.equal((await library.post('post_author_fanbox_42')).title, 'New author_fanbox');
    assert.deepEqual(await updates.list(), []);
    assert.deepEqual(errors, []);
  } finally {
    await browser.close();
  }
}));

test('browser: each block on the bar leads to its own piece of the text, in both layouts and with many of them', {
  skip: !(process.env.POSTPOCK_TEST_EXE && process.env.POSTPOCK_BROWSER_TEST), timeout: 60_000,
}, (t) => withBackend(t, async ({ base, dir }) => {
  // Changes that lie directly beside each other, pieces that are longer than the window, and a log with every other line changed.
  const stays = lines(3, (i) => `Line ${i} of the preface stays`), log = (word) => lines(40, (i) => `Entry ${i} was written down in the ${i % 2 ? word : 'night'} of that day`);
  await fetchedBefore(dir, {
    saved: ['An old beginning', ...stays, ...lines(40, (i) => `Old chapter, sentence ${i}`), 'The set has twelve pictures in all', ...log('evening'), 'A  line  with  odd  spaces', 'Gone from the end'],
    fetched: { author_x: ['Quite another opening', ...stays, 'The set has fourteen pictures in all', 'Something new after it', ...log('morning'), 'A line with odd spaces', ...lines(40, (i) => `About entirely different things, ${i}`)] },
  });
  await cp('dist', join(dir, 'frontend'), { recursive: true });
  const { chromium } = createRequire(import.meta.url)('playwright');
  const browser = await chromium.launch({ channel: 'chrome', headless: true });
  try {
    const page = await browser.newPage({ locale: 'zh-CN', reducedMotion: 'reduce', viewport: { width: 1320, height: 900 } });
    page.setDefaultTimeout(7000);
    const errors = [];
    watchPage(page, base, errors);
    await page.goto(base);
    await page.getByRole('button', { name: '同步', exact: true }).click();
    await page.getByRole('dialog', { name: '同步', exact: true }).getByRole('button', { name: '查看差异', exact: true }).first().click();
    const review = page.getByRole('dialog', { name: '确认更新' }), bar = review.getByRole('group', { name: '文章中有改动的位置' });
    await bar.waitFor();
    /** What the ring is around, which blocks are marked, and whether the beginning of the piece can be read. */
    const pointed = () => review.evaluate((el) => {
      const pieces = [...el.querySelectorAll('[data-piece]')], blocks = [...el.querySelectorAll('[role=group] button')];
      const rings = document.getAnimations().filter((a) => a.playState === 'running' && a.effect.getKeyframes().some((k) => 'outline' in k || 'outlineWidth' in k)).map((a) => pieces.indexOf(a.effect.target));
      const covered = Math.max(...[blocks[0].parentElement.parentElement, el.querySelector('[data-split=true] > :first-child')].map((x) => x?.getBoundingClientRect().bottom ?? 0));
      const top = pieces[rings[0]]?.getBoundingClientRect().top, end = blocks[0].parentElement.parentElement.parentElement.getBoundingClientRect().bottom;
      return { rings, marked: blocks.flatMap((b, i) => (b.hasAttribute('aria-current') ? [i] : [])), readable: top >= covered && top < end - 20 };
    });
    const check = async (i) => assert.deepEqual(await pointed(), { rings: [i], marked: [i], readable: true }, `change ${i}`);
    const all = async () => {
      const tones = (of) => review.locator(of).evaluateAll((els) => els.map((e) => e.dataset.tone));
      const blocks = await tones('[role=group] button');
      assert.deepEqual(blocks, await tones('[data-piece]'));
      assert.deepEqual([blocks.slice(0, 5), blocks.length, blocks.slice(-3)], [['removed', 'added', 'removed', 'changed', 'added'], 28, ['format', 'removed', 'added']]);
      for (let i = 0; i < blocks.length; i++) {
        const { x, y, width, height } = await bar.getByRole('button', { includeHidden: true }).nth(i).boundingBox();
        await page.mouse.click(x + width / 2, y + height / 2);
        await check(i);
      }
    };
    await all();
    await review.getByRole('radio', { name: '左右对照' }).click();
    await all();
    // from the last one back, and from the first one on
    await page.keyboard.press('p');
    await check(26);
    await bar.getByRole('button').first().click();
    for (const i of [1, 2, 3]) { await review.getByRole('button', { name: /^下一处改动/ }).click(); await check(i); }
    // Faster than the page can follow, over a piece that is longer than the window: each step still counts from the one before it.
    await page.emulateMedia({ reducedMotion: 'no-preference' });
    await page.keyboard.type('pppn');
    for (let i = 0; i < 40 && !(await pointed()).readable; i++) await page.waitForTimeout(100);
    await check(1);
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await page.setViewportSize({ width: 390, height: 844 });
    assert.ok(await bar.evaluate((el) => [...el.children].every((x) => x.getBoundingClientRect().right <= el.getBoundingClientRect().right + 1)), 'the bar is cut off');
    await all();
    assert.deepEqual(errors, []);
  } finally {
    await browser.close();
  }
}));

test('phone: add from a directory, follow both lists being fetched, then sync and update', {
  skip: !(process.env.POSTPOCK_TEST_EXE && process.env.POSTPOCK_BROWSER_TEST), timeout: 50_000,
}, (t) => withBackend(t, async ({ base, dir }) => {
  await fetchedBefore(dir);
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
    // Substitute only the sign-in and the events of lists that were fetched.
    // Directory membership, the lists and what is submitted use Go and SQLite.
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
    await page.route('**/api/sync/lists', (route) => route.fulfill({ status: 202, json: { taskIds: ['first', 'second'] } }));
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
      sheet.getByRole('button', { name: '加入数据库（1）', exact: true }).tap(),
    ]);
    const [id] = await added.json();
    await picker.fill('');
    const [fetching, snapshot] = await Promise.all([
      page.waitForRequest((r) => r.url().endsWith('/api/sync/lists')),
      page.waitForResponse('**/api/tasks'),
      sheet.getByRole('button', { name: /获取文章列表.*3/ }).tap(),
    ]);
    assert.deepEqual(fetching.postDataJSON().authorIds.sort(), [id, 'author_x', 'author_fanbox'].sort());
    assert.equal(fetching.postDataJSON().sinceLastSync, true);
    await snapshot.finished();
    const first = { type: 'post-list', id: 'first', platform: 'x', state: 'done', done: 2, total: 2 };
    const second = { type: 'post-list', id: 'second', platform: 'fanbox', state: 'active', stage: 'listing', listed: 7, done: 0, total: 1 };
    await publish('tasks', [first, second]);
    await sheet.getByText(/已读取 7 篇/).waitFor();
    await publish('tasks', [first, { ...second, state: 'done', done: 1 }]);

    const row = (name) => sheet.getByRole('checkbox', { name, exact: true });
    await row('author_x 44').tap();
    await sheet.getByRole('button', { name: '忽略 1 篇', exact: true }).tap();
    await sheet.getByRole('button', { name: /^全部\s*8/ }).tap();
    await sheet.getByText('已删除或不存在', { exact: true }).first().waitFor();
    await sheet.getByText('当前账号无权查看', { exact: true }).first().waitFor();
    await row('author_fanbox 44').tap();
    const [accepted] = await Promise.all([
      page.waitForResponse('**/api/sync/runs'),
      sheet.getByRole('button', { name: '同步 1 篇', exact: true }).tap(),
    ]);
    assert.deepEqual(accepted.request().postDataJSON().items, [{ authorId: 'author_fanbox', remoteId: '44' }]);
    assert.equal(accepted.status(), 202);
    await row('author_x 42').tap();
    const [response] = await Promise.all([
      page.waitForResponse('**/api/sync/updates'),
      sheet.getByRole('button', { name: '更新 1 篇', exact: true }).tap(),
    ]);
    assert.deepEqual(response.request().postDataJSON().items, [{ authorId: 'author_x', remoteId: '42' }]);
    assert.equal(response.status(), 202);
    // The service has no live credentials, so that fails. What was fetched
    // before still waits, and can be looked at like a page of its own.
    const review = page.getByRole('dialog', { name: '确认更新' });
    await review.getByText(/平台登录已失效，请重新连接/).first().waitFor();
    await review.getByRole('button', { name: /^Edited author_x/ }).tap();
    await review.getByRole('alert').waitFor();
    await review.getByRole('button', { name: '返回', exact: true }).tap();
    await review.getByRole('button', { name: /^Edited author_fanbox/ }).waitFor();
    await review.getByRole('button', { name: '关闭', exact: true }).tap();
    await publish('connections', sites);
    await sheet.getByRole('button', { name: /选择作者/ }).tap();
    await sheet.getByRole('button', { name: '去连接', exact: true }).first().waitFor();
    assert.equal(await sheet.getByRole('button', { name: '获取文章列表', exact: true }).isDisabled(), true);
    assert.deepEqual(errors, []);
  } finally {
    await browser.close();
  }
}));
