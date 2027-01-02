// The keys of AI assistants: what the service lets them do, and the page on which that is decided.
import assert from 'node:assert/strict';
import { cp } from 'node:fs/promises';
import { createRequire } from 'node:module';
import { join } from 'node:path';
import { test } from 'node:test';
import { watchPage, withBackend } from '../test-support/backend.js';
import { request } from '../src/data/api/http.js';
import { access, initializeAccess } from '../src/data/api/access.js';
import { keyActions } from '../src/data/api/keys.js';

const post = (path, body) => request(path, { method: 'POST', body });
const author = async (platformId, name) => (await post('/authors', { platformId, name })).id;
/** What an assistant gets when it calls a tool with the configuration it was given, or undefined when it is refused. */
async function call(secret, name, args) {
  const { postpock: client } = JSON.parse(keyActions.clientConfig(access.getSnapshot().mcp.endpoint, secret)).mcpServers;
  const response = await fetch(new URL(client.url).pathname, {
    method: 'POST', headers: { ...client.headers, Accept: 'application/json, text/event-stream', 'Content-Type': 'application/json', 'MCP-Protocol-Version': '2025-11-25' },
    body: JSON.stringify({ jsonrpc: '2.0', id: 1, method: name ? 'tools/call' : 'tools/list', params: name ? { name, arguments: args ?? {} } : {} }),
  });
  if (response.status !== 200) return response.status;
  const { result } = await response.json();
  return name ? (result.isError ? undefined : JSON.parse(result.content[0].text)) : result.tools.map((tool) => tool.name).sort();
}
const names = async (secret) => (await call(secret, 'list_authors')).authors.map((a) => a.name).sort();

test('a key works while it and the service are active, for what is in its scope and what it creates itself', {
  skip: !process.env.POSTPOCK_TEST_EXE, timeout: 30_000,
}, (t) => withBackend(t, async ({ base }) => {
  await initializeAccess();
  await access.completeSetup({ mcp: true, server: false });
  assert.equal(access.getSnapshot().mcp.endpoint, base + '/mcp');
  const inside = await author('x', 'Inside'), outside = await author('x', 'Outside'), elsewhere = await author('fanbox', 'Elsewhere');
  const permissions = { platform: {}, author: { query: true, create: true }, post: {} };
  const issued = await keyActions.create({ name: 'Access', permissions, scope: { platforms: ['x'], authors: [inside] } });
  assert.deepEqual(await call(issued.secret), ['create_author', 'get_author', 'list_authors', 'search']);
  assert.deepEqual(await names(issued.secret), ['Inside']);
  for (const id of [outside, elsewhere]) assert.equal(await call(issued.secret, 'get_author', { id }), undefined);
  assert.equal(await call(issued.secret, 'create_author', { platformId: 'fanbox', name: 'Refused' }), undefined);

  // what it creates is in its scope at once, what comes from anywhere else is not
  const { id: own } = await call(issued.secret, 'create_author', { platformId: 'x', name: 'Own' });
  await author('x', 'Later');
  assert.deepEqual(await names(issued.secret), ['Inside', 'Own']);
  const [key] = await keyActions.keys();
  assert.ok(key.lastUsedAt && !('secret' in key));
  assert.deepEqual([[...key.scope.platforms], [...key.scope.authors].sort()], [['x'], [inside, own].sort()]);

  // without its platform an author is out of reach
  assert.ok((await keyActions.update(key.id, { scope: { platforms: ['fanbox'], authors: [elsewhere] } })).ok);
  assert.deepEqual(await names(issued.secret), ['Elsewhere']);
  const edited = await keyActions.update(key.id, { permissions: { platform: { query: true }, author: {}, post: { view: true, editMeta: true } } });
  assert.ok(edited.ok && !edited.secret);
  assert.deepEqual([...edited.key.scope.authors], [elsewhere]);
  assert.deepEqual(await call(issued.secret), ['get_post', 'list_platforms', 'list_posts', 'search', 'update_post_info']);

  const rotated = await keyActions.regenerate(key.id);
  assert.equal(await call(issued.secret), 401);
  assert.equal((await call(rotated.secret, 'list_platforms')).total, 1);
  await access.setMcp(false);
  assert.equal(await call(rotated.secret), 404);
  await access.setMcp(true);
  await keyActions.remove(key.id);
  assert.equal(await call(rotated.secret), 401);
}));

/** Saves, and waits until the service has done so. */
async function save(page, press) {
  const saved = page.waitForResponse((r) => r.request().method() === 'PATCH');
  await press();
  assert.equal((await saved).status(), 200);
}

/** The MCP keys in a browser, with three platforms: X (Ana, Ben), Fanbox (Cleo) and an own one without authors. */
async function onPage(t, options, run) {
  await withBackend(t, async ({ dir, base }) => {
    await cp('dist', join(dir, 'frontend'), { recursive: true });
    await initializeAccess();
    await access.completeSetup({ mcp: false, server: false });
    const ids = { ana: await author('x', 'Ana'), ben: await author('x', 'Ben'), cleo: await author('fanbox', 'Cleo') };
    await post('/platforms', { name: 'Zine' });
    const { chromium } = createRequire(import.meta.url)('playwright');
    const browser = await chromium.launch({ channel: 'chrome', headless: true });
    const context = await browser.newContext({ locale: 'zh-CN', reducedMotion: 'reduce', ...options }), page = await context.newPage(), errors = [], sent = [];
    page.setDefaultTimeout(8000);
    watchPage(page, base, errors);
    page.on('request', (r) => { if (r.url().includes('/api/mcp/keys') && r.method() !== 'GET') sent.push([r.method(), r.postDataJSON()]); });
    const sheet = page.getByRole('dialog', { name: 'MCP 密钥' });
    try {
      await page.goto(base);
      await run({ page, sheet, ids, sent });
      assert.deepEqual(errors, []);
    } finally { await browser.close(); }
  });
}
const inBrowser = { skip: !(process.env.POSTPOCK_TEST_EXE && process.env.POSTPOCK_BROWSER_TEST), timeout: 60_000 };

test('Chrome production build: levels that are chosen together, and edits that leave alone what an assistant adds', inBrowser, (t) => onPage(t, { viewport: { width: 1440, height: 900 } }, async ({ page, sheet, ids, sent }) => {
  const click = (name, scope = sheet) => scope.getByRole('button', { name, exact: true }).first().click();
  const platform = (name) => sheet.getByRole('checkbox', { name, exact: true }), person = (name) => sheet.getByRole('checkbox', { name: new RegExp(name) });
  const section = (id) => sheet.locator(`[data-section="${id}"]`);
  const reached = async () => (await sheet.locator('[data-level] b').allTextContents()).join();
  await click('设置', page);
  await click('MCP', page);
  await page.getByRole('button', { name: /管理密钥/ }).click();
  await click('开启 MCP 服务');
  await sheet.getByText('MCP 服务已关闭').waitFor({ state: 'hidden' });
  await click('新建密钥');
  const name = sheet.getByRole('textbox', { name: '名称' });
  await name.fill('Reader');
  await click('创建密钥');
  await sheet.getByText('请选择平台或作者，或允许它新建平台').waitFor();

  // an author brings the platform along, and takes it away again
  await section('fanbox').click();
  await person('Cleo').click();
  assert.equal(await platform('Fanbox').getAttribute('aria-checked'), 'true');
  await person('Cleo').click();
  assert.equal(await platform('Fanbox').getAttribute('aria-checked'), 'false');
  // a platform comes with everybody on it, and after a mistake with those who had been chosen
  await platform('X').click();
  assert.equal(await reached(), '1,2,2');
  await person('Ben').click();
  await platform('X').click();
  assert.equal(await person('Ana').getAttribute('aria-checked'), 'false');
  await platform('X').click();
  assert.deepEqual([await person('Ana').getAttribute('aria-checked'), await person('Ben').getAttribute('aria-checked')], ['true', 'false']);

  // what is changed has to be found first
  const actions = sheet.locator('[data-level="author"]').getByRole('group', { name: '权限' });
  await click('查询', actions);
  await click('新建', actions);
  assert.equal(await actions.getByRole('button', { name: '查询', exact: true }).getAttribute('aria-pressed'), 'false');
  await click('编辑', actions);
  assert.equal(await actions.getByRole('button', { name: '查询', exact: true }).getAttribute('aria-pressed'), 'true');
  await click('编辑', actions);
  await sheet.getByRole('radio', { name: '自定义' }).waitFor();
  await click('创建密钥');
  const shown = page.getByRole('dialog', { name: '密钥已创建' }), code = shown.locator('code');
  const secret = await code.textContent();
  assert.ok(secret.length > 32);
  assert.deepEqual(sent, [['POST', { name: 'Reader', platformIds: ['x'], authorIds: [ids.ana], permissions: ['platform.read', 'author.read', 'author.create', 'post.read'] }]]);
  // it cannot be shown again, so nothing but its button closes the window
  await page.keyboard.press('Escape');
  await page.mouse.click(5, 5);
  assert.equal(await code.textContent(), secret);
  await click('我已保存', shown);
  await code.waitFor({ state: 'hidden' });

  // only what was changed is sent
  await name.fill('Scout');
  await save(page, () => click('保存'));
  await sheet.getByRole('button', { name: /^Scout/ }).waitFor();
  assert.deepEqual(sent.at(-1), ['PATCH', { name: 'Scout' }]);

  // an assistant adds an author while somebody is still choosing
  await person('Ben').click();
  const { id: dora } = await call(secret, 'create_author', { platformId: 'x', name: 'Dora' });
  await person('Dora').waitFor();
  assert.equal(await person('Dora').getAttribute('aria-checked'), 'true');
  await save(page, () => click('保存'));
  const [method, { authorIds, ...rest }] = sent.at(-1);
  assert.deepEqual([method, rest, authorIds.sort()], ['PATCH', { platformIds: ['x'] }, [ids.ana, ids.ben, dora].sort()]);
  assert.deepEqual(await names(secret), ['Ana', 'Ben', 'Dora']);

  // leaving asks, as long as there is something to lose
  await platform('Zine').click();
  await page.keyboard.press('Escape');
  const ask = page.getByRole('dialog', { name: '放弃没有保存的修改？' });
  await click('继续编辑', ask);
  await ask.waitFor({ state: 'hidden' });
  await platform('Zine').click();
  await click('重新生成');
  await click('重新生成', page.getByRole('dialog', { name: '重新生成密钥' }));
  const again = page.getByRole('dialog', { name: '已生成新密钥' });
  assert.notEqual(await again.locator('code').textContent(), secret);
  await click('我已保存', again);
  await click('删除密钥');
  await click('删除', page.getByRole('dialog', { name: '删除密钥' }));
  await sheet.getByText('还没有密钥').waitFor();
  assert.deepEqual(await keyActions.keys(), []);
  await page.keyboard.press('Escape');
  await sheet.waitFor({ state: 'hidden' });
}));

test('Chrome production build: on a phone a key opens over the list, and its authors in a drawer', inBrowser, (t) => onPage(t, { viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true }, async ({ page, sheet, ids, sent }) => {
  await keyActions.create({ name: 'Reader', permissions: { platform: {}, author: { query: true }, post: { view: true } }, scope: { platforms: ['x'], authors: [ids.ana] } });
  const tap = (name, scope = sheet) => scope.getByRole('button', { name }).first().tap();
  await tap('更多', page);
  await tap('设置', page);
  await tap('MCP', page);
  await tap(/管理密钥/, page);
  await tap(/^Reader/);
  const field = sheet.getByRole('button', { name: /Ana/ });
  await field.tap();
  const drawer = page.getByRole('dialog', { name: '选择作者' });
  await drawer.locator('[data-section="fanbox"]').tap();
  await drawer.getByRole('checkbox', { name: /Cleo/ }).tap();
  await page.goBack();
  await drawer.waitFor({ state: 'hidden' });
  await sheet.getByRole('button', { name: /Cleo、Ana/ }).waitFor();
  assert.equal(await sheet.getByRole('checkbox', { name: 'Fanbox', exact: true }).getAttribute('aria-checked'), 'true');
  await save(page, () => tap('保存'));
  assert.deepEqual(sent, [['PATCH', { platformIds: ['x', 'fanbox'], authorIds: [ids.cleo, ids.ana] }]]);
  // back to the list first, then out of the window
  await page.goBack();
  await tap(/^Reader/);
  await field.waitFor();
  await page.goBack();
  await page.goBack();
  await sheet.waitFor({ state: 'hidden' });
}));
