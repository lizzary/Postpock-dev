import assert from 'node:assert/strict';
import { test } from 'node:test';
import { cp } from 'node:fs/promises';
import { createRequire } from 'node:module';
import { join } from 'node:path';
import { watchPage, withBackend } from '../test-support/backend.js';
import { request } from '../src/data/api/http.js';
import { readTasks, waitTask } from '../src/data/api/tasks.js';
import { favoriteSearch, search } from '../src/data/api/search.js';
import { access, initializeAccess } from '../src/data/api/access.js';
import { keyActions } from '../src/data/api/keys.js';

const post = (path, body) => request(path, { method: 'POST', body });
async function populate() {
  await post('/setup', {});
  const { id } = await post('/authors', { name: 'Winter', platformId: 'fanbox' });
  const upload = await fetch('/api/uploads?name=letter.txt', { method: 'POST', body: 'riverbank' });
  const { taskId, postId } = await post('/authors/' + id + '/posts', {
    title: 'Ｍoon 冬日', body: [
      { type: 'paragraph', runs: [{ text: 'snow 花园' }] },
      { type: 'file', fileId: (await upload.json()).id },
    ],
  });
  const done = waitTask(taskId);
  await readTasks();
  await done;
  const { files } = await request('/posts/' + postId);
  await request('/favorites', { method: 'PATCH', body: { add: [postId, files[0].id] } });
  return { authorId: id, postId, fileId: files[0].id };
}

const run = (api, query) => new Promise((resolve) => api.run(query, (r) => { if (r.done) resolve(r); }));

test('Go search streams author, article, document and favorite hits in the selected scopes', {
  skip: !process.env.POSTPOCK_TEST_EXE, timeout: 30_000,
}, (t) => withBackend(t, async () => {
  const { authorId, postId, fileId } = await populate();
  const fields = { title: true, body: true, files: true, image: true };
  const result = await run(search, { text: 'moon 花园 river', domains: fields, fuzzy: true });
  assert.deepEqual(result.ways, [{ id: 'words', state: 'done', found: 1 }]);
  assert.equal(result.skipped.meaning, 'modelMissing');
  assert.equal(result.skipped.scenes, 'modelMissing');
  const [hit] = result.posts;
  assert.equal(hit.post.id, postId);
  assert.equal(hit.post.title, 'Ｍoon 冬日');
  assert.deepEqual(hit.titleRanges, [[0, 4]]);
  assert.deepEqual(hit.snippet.ranges, [[5, 7]]);
  assert.equal(hit.files[0].id, fileId);
  assert.deepEqual(hit.files[0].snippet.ranges, [[0, 5]]);
  assert.equal((await run(search, { text: 'win', domains: { authors: [authorId] } })).authors[0].id, authorId);
  // no field is every field; platforms and authors narrow the search, whatever the fields are
  assert.deepEqual((await run(search, { text: 'river', domains: {} })).posts[0].files.map((f) => f.id), [fileId]);
  assert.equal((await run(search, { text: 'river', domains: { title: true, authors: [authorId] } })).total, 0);
  for (const chosen of [{}, fields]) {
    assert.equal((await run(search, { text: 'moon', domains: { ...chosen, authors: [authorId] } })).total, 1);
    assert.equal((await run(search, { text: 'moon', domains: { ...chosen, platforms: ['x'] } })).total, 0);
  }
  const favs = await run(favoriteSearch, { text: 'moon', fields });
  assert.deepEqual(favs.hits.map((h) => h.id).sort(), [fileId, postId].sort());
  assert.deepEqual(favs.hits[0].titleRanges, [[0, 4]]);
  assert.equal((await run(favoriteSearch, { text: 'moon', fields: { ...fields, platforms: ['x'] } })).hits.length, 0);
  assert.deepEqual((await run(favoriteSearch, { text: 'snow', fields })).hits.map((h) => h.id), [postId]);
}));

test('issued MCP client configuration authenticates only while the key and service are active', {
  skip: !process.env.POSTPOCK_TEST_EXE, timeout: 30_000,
}, (t) => withBackend(t, async ({ base }) => {
  await initializeAccess();
  await access.completeSetup({ mcp: true, server: false });
  const { endpoint } = access.getSnapshot().mcp;
  assert.equal(endpoint, base + '/mcp');
  const draft = {
    name: 'Access', scope: { authorIds: [], future: true },
    permissions: { platform: { query: true }, author: {}, post: {} },
  };
  const issued = await keyActions.create(draft);
  const rpc = async (secret, status) => {
    const { postpock: config } = JSON.parse(keyActions.clientConfig(endpoint, secret)).mcpServers;
    const res = await fetch(new URL(config.url).pathname, {
      method: 'POST', headers: { ...config.headers, Accept: 'application/json, text/event-stream', 'Content-Type': 'application/json', 'MCP-Protocol-Version': '2025-11-25' },
      body: JSON.stringify({ jsonrpc: '2.0', id: 1, method: 'tools/list', params: {} }),
    });
    assert.equal(res.status, status);
    return status === 200 ? (await res.json()).result.tools.map((tool) => tool.name) : [];
  };
  assert.deepEqual((await rpc(issued.secret, 200)).sort(), ['list_platforms', 'search']);
  const author = await post('/authors', { name: 'New', platformId: 'x' });
  const [key] = await keyActions.keys();
  assert.ok(key.lastUsedAt);
  assert.deepEqual(key.scope.authorIds, [author.id]);
  assert.ok(!('secret' in key));
  const edited = await keyActions.update(key.id, {
    ...draft, scope: { authorIds: [author.id], future: false },
    permissions: { platform: {}, author: { query: true }, post: { view: true, editMeta: true } },
  });
  assert.ok(edited.ok && !edited.secret);
  const tools = await rpc(issued.secret, 200);
  assert.ok(tools.includes('list_authors') && tools.includes('list_posts') && !tools.includes('list_platforms'));
  const rotated = await keyActions.regenerate(key.id);
  await rpc(issued.secret, 401);
  await rpc(rotated.secret, 200);
  await access.setMcp(false);
  await rpc(rotated.secret, 404);
  await access.setMcp(true);
  await keyActions.remove(key.id);
  await rpc(rotated.secret, 401);
}));

test('Chrome production build: global and favorite search, MCP key creation, editing, rotation and deletion', {
  skip: !(process.env.POSTPOCK_TEST_EXE && process.env.POSTPOCK_BROWSER_TEST), timeout: 70_000,
}, (t) => withBackend(t, async ({ dir, base }) => {
  await cp('dist', join(dir, 'frontend'), { recursive: true });
  const { authorId, postId, fileId } = await populate();
  const { chromium } = createRequire(import.meta.url)('playwright');
  const browser = await chromium.launch({ channel: 'chrome', headless: true });
  const page = await browser.newPage({ locale: 'zh-CN', reducedMotion: 'reduce', viewport: { width: 1440, height: 960 } });
  const errors = [];
  page.setDefaultTimeout(8000);
  watchPage(page, base, errors);
  const click = (name, scope = page) => scope.getByRole('button', { name, exact: true }).first().click();
  try {
    await page.goto(base);
    await click('搜索');
    const box = page.getByRole('dialog', { name: '搜索' });
    const input = box.getByPlaceholder('搜索标题、正文、作者…');
    await input.fill('moon 花园');
    const tile = box.locator('[data-key="post:' + postId + '"]');
    await tile.waitFor();
    assert.deepEqual(await tile.locator('mark').allTextContents(), ['Ｍoon', '花园']);
    await input.fill('Winter');
    await box.getByText('Winter', { exact: true }).waitFor();
    // everything is searched from the start, what is written in a document as well
    const chosen = () => box.getByRole('group').getByRole('button', { pressed: true }).allTextContents();
    assert.deepEqual(await chosen(), ['标题', '正文', '图像', '文件', '备注']);
    await input.fill('riverbank');
    await tile.waitFor();
    await input.press('Escape');
    // on the page of an author, everything of that author
    await page.goto(base + '/#/author/' + authorId);
    await page.getByRole('heading', { name: 'Winter', level: 1 }).waitFor();
    const asked = page.waitForRequest('**/api/search');
    await click('搜索');
    assert.deepEqual(await chosen(), ['标题', '正文', '图像', '文件', '备注']);
    await input.fill('snow');
    await tile.waitFor();
    const { fields, authorIds } = (await asked).postDataJSON();
    assert.deepEqual([fields, authorIds], [['title', 'body', 'image', 'file', 'notes'], [authorId]]);
    await input.press('Escape');
    await click('设置');
    await click('MCP');
    await page.getByRole('button', { name: /管理密钥/ }).click();
    const sheet = page.getByRole('dialog', { name: 'MCP 密钥' });
    await click('开启 MCP 服务', sheet);
    await click('新建密钥', sheet);
    const name = sheet.getByRole('textbox', { name: '名称' });
    await name.fill('Local reader');
    await click('全部作者', sheet);
    await sheet.getByRole('radio', { name: '只读' }).click();
    await click('创建密钥', sheet);
    await sheet.getByText('密钥已创建', { exact: true }).waitFor();
    const secret = sheet.locator('code').filter({ hasText: /^ppk_/ });
    const first = await secret.textContent();
    assert.ok(first.length > 32);
    await click('我已保存', sheet);
    await secret.waitFor({ state: 'hidden' });
    await name.fill('Updated');
    const update = page.waitForRequest((r) => r.method() === 'PATCH' && r.url().includes('/api/mcp/keys/'));
    await click('保存', sheet);
    assert.deepEqual((await update).postDataJSON(), { name: 'Updated' });
    await sheet.getByText('Updated', { exact: true }).first().waitFor();
    await click('重新生成', sheet);
    await click('重新生成', page.getByRole('dialog', { name: '重新生成密钥' }));
    await sheet.getByText('已生成新密钥').waitFor();
    assert.ok(first !== await secret.textContent());
    await click('删除密钥', sheet);
    await click('删除', page.getByRole('dialog', { name: '删除密钥' }));
    await sheet.getByText('还没有密钥').waitFor();
    assert.deepEqual(await keyActions.keys(), []);
    await page.goto(base + '/#/favorites');
    await page.reload();
    const searchBox = page.getByPlaceholder('在收藏夹中搜索');
    await searchBox.fill('snow');
    await page.locator('[data-favorite="' + postId + '"] mark').waitFor();
    assert.equal(await page.locator('[data-favorite="' + fileId + '"]').count(), 0);
    assert.deepEqual(errors, []);
  } finally {
    await browser.close();
  }
}));
