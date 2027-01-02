import assert from 'node:assert/strict';
import { cp } from 'node:fs/promises';
import { createRequire } from 'node:module';
import { join } from 'node:path';
import { test } from 'node:test';
import { watchPage, withBackend } from '../test-support/backend.js';
import { blank } from '../test-support/pictures.js';
import { homeView, library, views } from '../src/data/api/library.js';
import { request } from '../src/data/api/http.js';
import { readTasks, waitTask } from '../src/data/api/tasks.js';
import { stars } from '../src/data/api/favorites.js';

async function addPost(author, title, publishedAt) {
  const { taskId, postId } = await library.createPost(author.id, { title, publishedAt, blocks: [] });
  const done = waitTask(taskId);
  await readTasks();
  await done;
  return postId;
}

test('Go service: catalog, preferences, browsing, deletion, undo and snapshot before removal', {
  skip: !process.env.POSTPOCK_TEST_EXE, timeout: 30_000,
}, (t) => withBackend(t, async () => {
  const start = await library.home();
  assert.equal(start.stats.posts, 0);
  assert.equal(start.lastViewed, null);
  const platform = await library.createPlatform({
    name: 'Archive', icon: 'letter-A', color: '#36709b', site: 'https://example.org/',
    authorUrl: 'https://example.org/{handle}',
  });
  assert.equal(platform.icon, 'letter-A');
  assert.equal(platform.kind, 'custom');
  assert.equal(platform.authorUrl, 'https://example.org/{handle}');
  await library.setPlatformOrder([platform.id, ...start.platforms.map((p) => p.id)]);
  assert.equal((await library.platforms())[0].id, platform.id);
  const changed = await library.updatePlatform(platform, { ...platform, icon: null, site: '' });
  assert.equal(changed.icon, null);
  assert.equal(changed.site, null);

  const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=', 'base64');
  const avatar = await (await fetch('/api/uploads?name=avatar.png', { method: 'POST', body: png })).json();
  const form = {
    platformId: platform.id, name: 'Author', handle: 'one', bio: '', url: '', avatar, banner: 'default:tide',
    cover: null, coverFocus: { x: 0.37, y: 0.5 },
  };
  const a = await library.createAuthor(form);
  assert.match(a.avatar, /^\/media\/file_/);
  assert.equal((await fetch(a.avatar + '/small')).status, 200);
  const edited = await library.updateAuthor(a.id, { ...form, avatar: a.avatar, handle: 'two', bio: 'Updated' }, a);
  assert.equal(edited.url, 'https://example.org/two');
  assert.equal(edited.banner, 'default:tide');
  assert.equal(edited.avatar, a.avatar);
  assert.equal(edited.coverFocus.x, 0.37);
  assert.equal((await library.author(a.id)).platform.id, platform.id);
  const b = await library.createAuthor({ ...form, name: 'Other', avatar: null, handle: '' });
  await homeView.save({ sort: 'custom', authorOrder: [b.id, a.id] });
  const view = await views.get(a.id);
  await Promise.all(['title', 'published-asc', 'archived-desc'].map((sort) => views.save(a.id, { ...view, perRow: 3, sort })));
  assert.deepEqual(await views.get(a.id), { ...view, perRow: 3, sort: 'archived-desc' });
  const { sort, order } = await request('/views/author:' + a.id);
  assert.deepEqual([sort, order], ['archivedAt', 'desc']);
  assert.deepEqual(await views.get(b.id), view);
  const older = await addPost(a, 'Chapter 10', '2026-01-01T00:00:00Z');
  const newer = await addPost(a, 'Chapter 2', '2026-02-01T00:00:00Z');
  assert.deepEqual(await library.postIds(a.id), [newer, older]);
  const page = await library.posts(a.id, { sort: 'title', page: 2, pageSize: 1 });
  assert.equal(page.pageCount, 2);
  assert.equal(page.items[0].id, older);
  assert.equal((await library.posts(a.id, { sort: 'published-asc', page: 1, pageSize: 1 })).items[0].id, older);
  await library.recordView(newer);
  const home = await library.home();
  assert.equal(home.stats.posts, 2);
  assert.equal(home.lastViewed.post.id, newer);
  assert.ok(home.lastViewed.viewedAt);
  assert.deepEqual(home.view.authorOrder, [b.id, a.id]);
  assert.deepEqual(home.authorOrders.recent, [a.id, b.id]);
  assert.deepEqual(home.authorOrders.posts, [a.id, b.id]);
  assert.deepEqual(home.authorOrders.name, [a.id, b.id]);
  await request('/favorites', { method: 'PATCH', body: { add: [older, newer] } });
  await stars.saveView({ sort: 'custom' }, [older, newer]);
  assert.deepEqual((await stars.all()).items.map((x) => x.id), [older, newer]);
  await stars.saveView({ sort: 'name' });
  assert.deepEqual((await stars.all()).items.map((x) => x.id), [newer, older]);
  assert.deepEqual(await stars.order('custom'), [older, newer]);
  assert.deepEqual(await library.sampleCovers(8), []);
  assert.ok([older, newer].includes((await library.randomPost()).id));
  const deletion = await library.deletePosts([newer, older]);
  assert.equal(deletion.deleted, 2);
  assert.equal((await library.home()).lastViewed, null);
  assert.deepEqual((await library.restorePosts(deletion.tokens)).sort(), [newer, older].sort());
  assert.deepEqual(await library.restorePosts(deletion.tokens), []);
  assert.equal((await library.wouldDelete({ authorId: a.id })).posts, 2);
  const progress = [];
  await library.deleteAuthor(a.id, { snapshot: true, onProgress: (task) => progress.push(task.state) });
  assert.equal(progress.at(-1), 'done');
  assert.equal(await library.author(a.id), null);
  const impact = await library.wouldDelete({ platformId: platform.id });
  assert.equal(impact.authors, 1);
  assert.ok(impact.snapshot?.id);
  assert.deepEqual((await library.home()).view.authorOrder, [b.id]);
  await library.deletePlatform(platform.id, { snapshot: false });
  assert.equal((await library.authors()).length, 0);
  assert.equal((await library.platforms()).length, start.platforms.length);
}));

test('Chrome: a second client can reorder platforms, authors and favorites after local changes', {
  skip: !(process.env.POSTPOCK_TEST_EXE && process.env.POSTPOCK_BROWSER_TEST), timeout: 60_000,
}, (t) => withBackend(t, async ({ dir, base }) => {
  await cp('dist', join(dir, 'frontend'), { recursive: true });
  await request('/setup', { method: 'POST', body: {} });
  const z = await library.createAuthor({ platformId: 'fanbox', name: 'Zebra' });
  const a = await library.createAuthor({ platformId: 'fanbox', name: 'Ant' });
  await library.createAuthor({ platformId: 'x', name: 'Tiger' });
  const newer = await addPost(z, 'Zebra', '2026-04-01T00:00:00Z');
  const older = await addPost(a, 'Ant', '2026-03-01T00:00:00Z');
  await request('/favorites', { method: 'PATCH', body: { add: [newer, older] } });
  const platforms = (await library.platforms()).map((p) => p.id);
  const { chromium } = createRequire(import.meta.url)('playwright');
  const browser = await chromium.launch({ channel: 'chrome', headless: true });
  try {
    const page = await browser.newPage({ locale: 'zh-CN', reducedMotion: 'reduce', viewport: { width: 1440, height: 960 } });
    page.setDefaultTimeout(8000);
    const errors = [];
    watchPage(page, base, errors);
    const written = (path) => page.waitForResponse((r) => r.url() === base + '/api/' + path && r.request().method() === 'PUT' && r.ok());
    const first = (list, id) => page.locator(list + ' [data-reorder-id="' + id + '"]:first-child').waitFor();
    await page.goto(base);
    const authors = '[data-wing="fanbox"]';
    await first(authors, z.id);
    await page.getByRole('button', { name: '排序', exact: true }).click();
    const sorted = written('views/home');
    await page.getByRole('option', { name: '按名字' }).click();
    await sorted;
    await first(authors, a.id);
    const tabs = '[role=tablist]';
    const tab = (id) => page.locator(tabs + ' [data-reorder-id="' + id + '"]');
    const moved = written('platforms/order');
    await tab('x').dragTo(tab('fanbox'), { targetPosition: { x: 8, y: 15 } });
    await moved;
    await first(tabs, 'x');
    await homeView.save({ sort: 'custom', authorOrder: [z.id, a.id] });
    await library.setPlatformOrder(platforms);
    await first(tabs, 'fanbox');
    await first(authors, z.id);

    await page.goto(base + '/#/favorites');
    const card = (id) => page.locator('[data-favorite="' + id + '"]');
    await card(older).click({ button: 'right' });
    const arranged = written('favorites/order');
    await page.getByRole('menuitem', { name: '移到最前' }).click();
    await arranged;
    await page.locator('[data-favorite="' + older + '"]:first-child').waitFor();
    await request('/favorites/order', { method: 'PUT', body: { ids: [newer, older] } });
    await page.locator('[data-favorite="' + newer + '"]:first-child').waitFor();
    assert.deepEqual(errors, []);
  } finally { await browser.close(); }
}));

test('Chrome: a deleted article can be undone for ten seconds, and the notifications are dismissed one by one or all at once', {
  skip: !(process.env.POSTPOCK_TEST_EXE && process.env.POSTPOCK_BROWSER_TEST), timeout: 60_000,
}, (t) => withBackend(t, async ({ dir, base }) => {
  await cp('dist', join(dir, 'frontend'), { recursive: true });
  await request('/setup', { method: 'POST', body: {} });
  const author = await library.createAuthor({ platformId: 'fanbox', name: 'Writer' });
  for (const [i, title] of ['One', 'Two', 'Three', 'Four', 'Five', 'Six'].entries()) await addPost(author, title, `2026-0${6 - i}-01T00:00:00Z`);
  const left = async () => (await library.posts(author.id, { page: 1, pageSize: 12, sort: 'published-desc' })).items.map((p) => p.title);
  const { chromium } = createRequire(import.meta.url)('playwright');
  const browser = await chromium.launch({ channel: 'chrome', headless: true });
  try {
    const page = await browser.newPage({ locale: 'zh-CN', viewport: { width: 1440, height: 960 } });
    page.setDefaultTimeout(8000);
    const errors = [];
    watchPage(page, base, errors);
    await page.goto(base + '/#/author/' + author.id);
    const remove = async (title) => {
      await page.locator('main').getByText(title, { exact: true }).first().click({ button: 'right' });
      await page.getByRole('menuitem', { name: '删除' }).click();
      await page.getByText('已删除「' + title + '」', { exact: true }).waitFor();
    };
    const lines = page.locator('[data-id][data-state="in"]'), line = (title) => lines.filter({ hasText: title });
    const button = (name, at = page) => at.getByRole('button', { name, exact: true });
    const middle = async (el) => { const { x, y, width, height } = await el.boundingBox(); return [x + width / 2, y + height / 2]; };
    const time = (state) => page.waitForFunction((is) => getComputedStyle(document.querySelector('[data-id][data-state="in"] i')).animationPlayState === is, state);

    // "Delete" for chosen articles is where the notification appears: under a mouse that nobody moves, and it goes nevertheless.
    await button('选择文章').click();
    await page.locator('[data-pick]').first().click();
    const chosen = button('删除', page.getByRole('region', { name: '选择文章' }));
    await chosen.click({ trial: true });         // it has come to rest
    const at = await middle(chosen);
    await page.mouse.click(...at);
    await page.waitForFunction(([x, y]) => document.elementFromPoint(x, y)?.closest('[data-id]'), at);
    // The service keeps the article for ten minutes, but nobody wants to look at that for as long.
    assert.equal(await line('One').locator('i').evaluate((el) => getComputedStyle(el).animationDuration), '10s');
    assert.equal(await button('全部关闭').isVisible(), false);
    await lines.first().waitFor({ state: 'detached', timeout: 12_000 });
    assert.deepEqual(await left(), ['Two', 'Three', 'Four', 'Five', 'Six']);

    for (const title of ['Two', 'Three', 'Four']) await remove(title);
    assert.deepEqual(await left(), ['Five', 'Six']);
    assert.equal(await line('Two').count(), 0);
    await button('3 项操作可以撤销').click();
    await line('Two').waitFor();
    await button('关闭提示', line('Three')).click();
    await line('Three').waitFor({ state: 'detached' });
    await button('撤销', line('Two')).click();
    await page.locator('main').getByText('Two', { exact: true }).first().waitFor();
    assert.deepEqual(await left(), ['Two', 'Five', 'Six']);
    // It waits while it is pointed at.
    await line('Four').hover();
    await time('paused');
    await page.mouse.move(300, 300);
    await time('running');

    await remove('Five');
    await button('全部关闭').click();
    await lines.first().waitFor({ state: 'detached' });
    assert.deepEqual(await left(), ['Two', 'Six']);

    // The cross stays in its place, so the next one is dismissed without looking for it.
    await remove('Two');
    await remove('Six');
    const cross = await middle(button('关闭提示'));
    await page.mouse.click(...cross);
    await page.mouse.click(...cross);
    await lines.first().waitFor({ state: 'detached' });
    assert.deepEqual(await left(), []);
    assert.deepEqual(errors, []);
  } finally { await browser.close(); }
}));

/** An author with posts that are called after the day they were published on, newest first, with covers of these sizes in turn. */
async function authorWith(count, sizes) {
  const author = await library.createAuthor({ platformId: 'fanbox', name: 'Author' }), saved = [];
  for (let day = count; day > 0; day--) {
    const { id } = await (await fetch('/api/uploads?name=cover.png', { method: 'POST', body: blank(...sizes[(count - day) % sizes.length]) })).json();
    const { taskId } = await request(`/authors/${author.id}/posts`, { method: 'POST', body: { title: 'Day ' + day, publishedAt: new Date(Date.UTC(2026, 0, day)).toISOString(), body: [{ type: 'image', fileId: id }] } });
    saved.push(waitTask(taskId));              // all at once: to wait for each of them takes two seconds
  }
  await Promise.all(saved);
  return author;
}

/** In the page: how many of these elements stand in the first row. */
const firstRow = (all) => all.filter((el) => el.offsetTop === all[0].offsetTop).length;

test('Chrome: the posts of an author are turned over from both ends, and shown in any size, with their covers cropped or whole', {
  skip: !(process.env.POSTPOCK_TEST_EXE && process.env.POSTPOCK_BROWSER_TEST), timeout: 60_000,
}, (t) => withBackend(t, async ({ dir, base }) => {
  await cp('dist', join(dir, 'frontend'), { recursive: true });
  await request('/setup', { method: 'POST', body: {} });
  const author = await authorWith(26, [[300, 400], [640, 360], [400, 400]]);
  const { chromium } = createRequire(import.meta.url)('playwright');
  const browser = await chromium.launch({ channel: 'chrome', headless: true }), errors = [];
  try {
    const page = await browser.newPage({ locale: 'zh-CN', viewport: { width: 1440, height: 900 } });
    page.setDefaultTimeout(6000);
    watchPage(page, base, errors);
    await page.goto(base + '/#/author/' + author.id);
    const button = (name, at = page) => at.getByRole('button', { name, exact: true }), cards = page.locator('[data-post]');
    const shows = (first, count) => page.waitForFunction(([title, n]) => { const all = [...document.querySelectorAll('[data-post]')]; return all.length === n && all[0].querySelector('h3').textContent === title; }, [first, count]);
    const perRow = () => cards.evaluateAll(firstRow);
    await shows('Day 26', 26);
    assert.equal(await perRow(), 5);

    // How many there are to a page is chosen under the posts here. The page that follows has the post that was looked at.
    const top = page.locator('main header'), foot = page.locator('main footer');
    await button('每页篇数', foot).click();
    await page.getByRole('option', { name: '每页 12 篇' }).click();
    await top.getByRole('button', { name: /^第 \d 页，共 3 页$/ }).click();
    await button('第 1 页', page.getByRole('dialog', { name: '分页' })).click();
    await shows('Day 26', 12);
    await button('下一页', top).click();
    await shows('Day 14', 12);
    await button('3', foot).click();
    await shows('Day 2', 2);
    await button('上一页', top).click();
    await shows('Day 14', 12);

    // The handle is dragged from one end to the other.
    await top.getByRole('button', { name: /^排列方式/ }).click();
    const handle = page.getByRole('slider', { name: '每行篇数' });
    await handle.click({ trial: true });       // it has come to rest
    const line = await handle.boundingBox(), y = line.y + line.height / 2;
    await page.mouse.move(line.x + line.width / 2, y);
    await page.mouse.down();
    await page.mouse.move(line.x + 2, y, { steps: 6 });
    assert.equal(await perRow(), 2);
    await page.mouse.move(line.x + line.width - 2, y, { steps: 6 });
    await page.mouse.up();
    assert.equal(await perRow(), 8);
    await handle.press('ArrowLeft');
    assert.equal(await perRow(), 7);

    // Whole covers have their own proportions, and the row still has one height.
    const shapes = () => page.locator('[data-post] img').evaluateAll((all) => all.slice(0, 7).map((img) => { const { width, height } = img.getBoundingClientRect(); return [width / height, height, img.naturalWidth / img.naturalHeight]; }));
    assert.ok((await shapes()).every(([ratio]) => Math.abs(ratio - 1.5) < 0.02));
    await page.getByRole('radio', { name: '原比例' }).click();
    await page.locator('[data-whole="true"]').waitFor();
    await page.waitForFunction(() => [...document.querySelectorAll('[data-post] img')].slice(0, 7).every((img) => img.naturalWidth)
      && [...document.querySelectorAll('[data-post]')].every((card) => card.getAnimations().every((a) => a.playState === 'finished')));
    const whole = await shapes();
    assert.ok(whole.every(([ratio, height, own]) => Math.abs(ratio / own - 1) < 0.02 && Math.abs(height - whole[0][1]) < 1), JSON.stringify(whole));
    assert.equal(await perRow(), 7);
    await page.keyboard.press('Escape');

    // All of it is still there on the next visit, which begins with the first page.
    await page.reload();
    await shows('Day 26', 12);
    assert.equal(await perRow(), 7);
    await page.locator('[data-whole="true"]').waitFor();
    assert.deepEqual(errors, []);
  } finally { await browser.close(); }
}));

test('phone: a finger sets how many posts are in a row without leaving the page, and Back puts the drawer away', {
  skip: !(process.env.POSTPOCK_TEST_EXE && process.env.POSTPOCK_BROWSER_TEST), timeout: 40_000,
}, (t) => withBackend(t, async ({ dir, base }) => {
  await cp('dist', join(dir, 'frontend'), { recursive: true });
  await request('/setup', { method: 'POST', body: {} });
  const author = await authorWith(6, [[640, 360]]);
  const { chromium } = createRequire(import.meta.url)('playwright');
  const browser = await chromium.launch({ channel: 'chrome', headless: true }), errors = [];
  try {
    const page = await browser.newPage({ locale: 'zh-CN', viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });
    page.setDefaultTimeout(6000);
    watchPage(page, base, errors);
    await page.goto(base + '/#/author/' + author.id);
    const cdp = await page.context().newCDPSession(page), cards = page.locator('[data-post]');
    const touch = (type, ...touchPoints) => cdp.send('Input.dispatchTouchEvent', { type, touchPoints });
    await cards.first().waitFor();
    assert.equal(await cards.evaluateAll(firstRow), 2);
    await page.getByRole('button', { name: '排列方式' }).tap();
    const handle = page.getByRole('slider', { name: '每行篇数' });
    await handle.tap({ trial: true });         // the drawer has come to rest
    const line = await handle.boundingBox(), at = (part) => ({ x: line.x + 12 + part * (line.width - 24), y: line.y + line.height / 2 });
    // Drawn to the right it would be the browser's gesture for going back. Playwright's Chrome knows no such gesture, so what keeps it off is looked at.
    assert.equal(await handle.evaluate((el) => getComputedStyle(el).touchAction), 'pan-y');
    await touch('touchStart', at(0));
    for (let i = 1; i <= 8; i++) { await touch('touchMove', at(i / 8)); await page.waitForTimeout(16); }
    await touch('touchEnd');
    await page.waitForFunction(() => document.querySelector('input[type="range"]').value === '3');
    assert.equal(await cards.evaluateAll(firstRow), 3);
    await page.evaluate(() => history.back());
    await page.getByRole('dialog').waitFor({ state: 'detached' });
    assert.equal(new URL(page.url()).hash, '#/author/' + author.id);
    assert.deepEqual(errors, []);
  } finally { await browser.close(); }
}));

// The page that comes in is a live picture, which Chrome scaled wrongly whenever something in it began or ceased to move.
test('Chrome: a page comes in undistorted while things in it start and stop moving', {
  skip: !(process.env.POSTPOCK_TEST_EXE && process.env.POSTPOCK_BROWSER_TEST), timeout: 40_000,
}, (t) => withBackend(t, async ({ dir, base }) => {
  await cp('dist', join(dir, 'frontend'), { recursive: true });
  await request('/setup', { method: 'POST', body: {} });
  const author = await authorWith(1, [[300, 400]]);
  const { chromium } = createRequire(import.meta.url)('playwright');
  const browser = await chromium.launch({ channel: 'chrome', headless: true });
  try {
    const page = await browser.newPage({ locale: 'zh-CN', viewport: { width: 1200, height: 800 } });
    page.setDefaultTimeout(6000);
    // The transition is held just before its end, where the page is seen as it is supposed to be.
    await page.addInitScript(() => {
      const start = document.startViewTransition.bind(document);
      document.startViewTransition = (update) => {
        const transition = start(update);
        transition.ready.then(() => {
          for (const a of document.documentElement.getAnimations({ subtree: true })) {
            if (!a.effect.pseudoElement?.startsWith('::view-transition')) continue;
            a.pause();
            a.currentTime = a.effect.getComputedTiming().endTime - 1;
          }
          document.documentElement.dataset.held = '';
        });
        return transition;
      };
    });
    await page.goto(base + '/#/author/' + author.id);
    await page.locator('main').getByRole('link', { name: /多媒体/ }).click();
    await page.locator('html[data-held]').waitFor({ state: 'attached' });
    // As high as a page with a few hundred pictures, with a mark that is 60 px high and 600 px from the top of the window.
    await page.evaluate(() => {
      const tall = Object.assign(document.createElement('div'), { style: 'position: relative; height: 6500px' });
      document.querySelector('main').append(tall);
      const top = tall.getBoundingClientRect().top;
      const put = (y, style) => { const el = Object.assign(document.createElement('div'), { style: `position: absolute; top: ${y}px; ${style}` }); tall.append(el); return el; };
      put(600 - top, 'z-index: 99; left: 30px; width: 60px; height: 60px; background: #f0f');
      const moving = Array.from({ length: 20 }, (_, i) => put(300 * (i + 1), 'left: 300px; width: 80px; height: 80px; background: #0af'));
      let n = 0;
      setInterval(() => moving[(n += 7) % 20].animate([{ transform: 'rotate(0deg)' }, { transform: 'rotate(4deg)' }], 60), 20);
    });
    const marks = [];
    for (let i = 0; i < 10; i++) {
      const picture = (await page.screenshot()).toString('base64');
      marks.push(await page.evaluate(async (data) => {
        const img = Object.assign(new Image(), { src: 'data:image/png;base64,' + data });
        await img.decode();
        const ctx = Object.assign(document.createElement('canvas'), { width: img.width, height: img.height }).getContext('2d');
        ctx.drawImage(img, 0, 0);
        const { data: px } = ctx.getImageData(60, 0, 1, img.height), rows = [];
        for (let y = 0; y < img.height; y++) if (px[y * 4] > 240 && px[y * 4 + 1] < 20 && px[y * 4 + 2] > 240) rows.push(y);
        return `${rows.length} px high at ${rows[0]}`;
      }, picture));
    }
    assert.deepEqual([...new Set(marks)], ['60 px high at 600']);
  } finally { await browser.close(); }
}));
