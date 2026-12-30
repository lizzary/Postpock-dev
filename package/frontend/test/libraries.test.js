import assert from 'node:assert/strict';
import { test } from 'node:test';
import { connections } from '../src/data/api/connections.js';
import { emit, events } from '../src/data/api/events.js';
import { request } from '../src/data/api/http.js';
import { compareLibraries, eachLibrary, libraries, readLibraries, within } from '../src/data/api/libraries.js';
import { keyActions } from '../src/data/api/keys.js';
import { library } from '../src/data/api/library.js';
import { sync } from '../src/data/api/sync.js';
import { importFile, moveUploads, releaseImage } from '../src/data/api/uploads.js';
import { drivesOf, libraryNames, librarySlots } from '../src/data/domain/libraries.js';

const row = (id, path, values) => ({ id, path, primary: false, available: true, ...values });
const a = row('db_a', 'C:\\PostPock\\data', { primary: true, freeBytes: 9 }), b = row('db_b', 'D:\\Archive'), c = row('db_c', 'E:\\Photos\\2026');
const gone = { available: false, problem: 'unavailable' };
const list = (generation, ...databases) => ({ generation, databases });

/** Answers with the next one each time, and tells what was asked for and which topics were announced. */
function service(t, ...answers) {
  emit('reset');
  const calls = [], topics = [];
  t.after(() => emit('reset'));
  t.after(events.subscribe((topic) => { if (['refresh', 'reset', 'error', 'libraryGone'].includes(topic)) topics.push(topic); }));
  t.mock.method(globalThis, 'fetch', async (url, { method, body }) => {
    if (url === '/api/platforms' && method === 'GET') return Response.json([]);       // the connections read them again on their own
    calls.push([method, url.slice(4), body && JSON.parse(body)]);
    const answer = await answers.shift();
    return answer instanceof Response ? answer : Response.json(answer);
  });
  return { calls, topics };
}
const failure = (status, code, data) => Response.json({ code, data }, { status });

test('libraries are called by their folder, with as much above it as it takes to tell them apart', () => {
  assert.deepEqual(libraryNames(['C:\\PostPock\\data', 'D:\\Archive', 'E:\\']), ['PostPock\\data', 'Archive', 'E:']);
  assert.deepEqual(libraryNames(['E:\\Photos\\2026', 'E:\\Photos 2026']), ['Photos\\2026', 'Photos 2026']);
  assert.deepEqual(libraryNames(['D:\\one\\Photos', 'E:\\two\\photos\\', 'E:\\Photos']), ['one\\Photos', 'two\\photos', 'E:\\Photos']);
  assert.deepEqual(libraryNames(['C:\\data', 'D:\\data', 'D:\\Data\\data']), ['C:\\data', 'D:\\data', 'Data\\data']);
  assert.deepEqual(libraryNames(['D:\\Same', 'D:\\same']), ['D:\\Same', 'D:\\same']);
  assert.deepEqual(drivesOf(['d:\\x', 'C:\\y', 'D:\\z', '/srv']), ['C', 'D']);
});

test('a library keeps its number whatever order they are in, and no two share one while there are enough', () => {
  const ids = Array.from({ length: 10 }, (_, i) => 'db_' + i), slots = librarySlots(ids);
  assert.deepEqual(librarySlots([...ids].reverse()), slots);
  assert.equal(new Set(ids.slice(0, 8).map((id) => librarySlots(ids.slice(0, 8)).get(id))).size, 8);
  assert.ok([...slots.values()].every((n) => n >= 0 && n < 8));
});

test('mounting and unmounting only reads again, another primary library starts anew, and nothing is told twice', async (t) => {
  const { calls, topics } = service(t, list(1, a), list(2, a, b), list(3, { ...b, primary: true }, { ...a, primary: false }), list(4, { ...c, primary: true }));
  await readLibraries();
  assert.equal(libraries.getSnapshot().several, false);
  assert.equal(within('/authors', 'db_a'), '/authors');
  assert.deepEqual(eachLibrary(), [undefined]);
  assert.deepEqual(topics, []);

  assert.deepEqual(await libraries.mount('D:\\Archive'), { ok: true });
  assert.deepEqual(calls.at(-1), ['POST', '/database/mount', { path: 'D:\\Archive', create: false }]);
  emit('databases', list(2, a, b));
  assert.deepEqual(topics, ['refresh']);
  assert.equal(within('/authors', 'db_b'), '/authors?databaseId=db_b');
  assert.equal(within('/authors?limit=5', 'db_b'), '/authors?limit=5&databaseId=db_b');
  assert.deepEqual(eachLibrary(), ['db_a', 'db_b']);
  const { slot } = libraries.getSnapshot().list[1];

  await libraries.promote('db_b');
  assert.equal(libraries.getSnapshot().primary.name, 'Archive');
  assert.equal(libraries.getSnapshot().primary.slot, slot);
  emit('databases', list(2, a, b));                           // an event from before that took longer
  assert.equal(libraries.getSnapshot().primary.id, 'db_b');
  assert.deepEqual(topics, ['refresh', 'refresh']);

  emit('databases', list(4, { ...c, primary: true }));
  assert.deepEqual(topics, ['refresh', 'refresh', 'reset']);
});

test('a drive that is pulled out leaves the others, but without the primary library everything stops until it is back', async (t) => {
  const { topics } = service(t, list(1, a, b));
  await readLibraries();
  emit('databases', list(1, a, { ...b, ...gone }));
  assert.deepEqual(eachLibrary(), ['db_a']);
  assert.equal(libraries.getSnapshot().list[1].problem, 'unavailable');
  assert.deepEqual(topics, ['refresh']);
  emit('databases', list(1, { ...a, ...gone }, b));
  assert.equal(topics.at(-1), 'reset');
  emit('databases', list(1, { ...a, ...gone }, b));             // what the page reads first when it starts again
  assert.equal(libraries.getSnapshot().problem, 'unavailable');
  emit('databases', list(1, a, b));
  assert.deepEqual(topics, ['refresh', 'reset', 'reset']);
});

test('after a pause the page goes on if only a library came or went, and not if a snapshot was loaded or another one opened', async (t) => {
  const { topics } = service(t, list(1, a), list(1, a), list(2, a, b), list(3, a, b), list(4, { ...c, primary: true }), list(4, { ...a, ...gone }, b));
  await readLibraries();
  assert.equal(await compareLibraries(), true);
  assert.equal(await compareLibraries(), true);
  assert.equal(libraries.getSnapshot().several, true);
  assert.equal(await compareLibraries(), false);
  assert.equal(await compareLibraries(), false);
  assert.equal(await compareLibraries(), false);
  assert.deepEqual(topics, []);
});

test('why a folder cannot be used is passed on instead of announced, and changes nothing', async (t) => {
  const { topics } = service(t, list(1, a), failure(409, 'conflict', { reason: 'sameAuthors', same: { databaseId: 'db_a', names: ['Aoi'], count: 1 } }));
  await readLibraries();
  const { ok, error } = await libraries.mount('D:\\Copy');
  assert.equal(ok, false);
  assert.equal(error.details.reason, 'sameAuthors');
  assert.equal(libraries.getSnapshot().list.length, 1);
  assert.deepEqual(topics, []);
});

test('opening another library reads what is open then, since the answer does not say', async (t) => {
  const { calls, topics } = service(t, list(1, a), { databaseDir: c.path }, list(2, { ...c, primary: true }, b));
  await readLibraries();
  assert.equal((await libraries.open(c.path)).ok, true);
  assert.deepEqual(calls.slice(1), [['PUT', '/database', { path: c.path }], ['GET', '/database', undefined]]);
  assert.deepEqual(topics, ['reset']);
});

test('reading waits while libraries are opened, writing does not, and a library that is gone is looked for at once', async (t) => {
  const { calls, topics } = service(t, list(1, a, b), failure(503, 'switching'), ['read'], failure(503, 'switching'), failure(503, 'libraryOffline'), list(1, a, { ...b, ...gone }));
  await readLibraries();
  assert.deepEqual(await request('/authors'), ['read']);
  assert.deepEqual(topics, []);
  await assert.rejects(request('/settings', { method: 'PATCH', body: {} }), { code: 'switching' });
  await assert.rejects(request('/authors?databaseId=db_b', { method: 'POST', body: {} }), { code: 'libraryOffline' });
  await new Promise((resolve) => { setTimeout(resolve); });
  assert.deepEqual(calls.at(-1), ['GET', '/database', undefined]);
  assert.equal(libraries.getSnapshot().list[1].available, false);
  assert.deepEqual(topics, ['error', 'libraryGone', 'error', 'refresh']);
});

test('every library has an account of its own, and its authors are listed with it', async (t) => {
  emit('reset');
  t.after(() => emit('reset'));
  const account = (databaseId, state, name) => ({ platformId: 'x', databaseId, state, account: name && { id: name, name }, authorCount: 1, progress: null });
  const asked = [];
  t.mock.method(globalThis, 'fetch', async (url, { method }) => {
    const path = url.slice(4);
    if (path === '/database') return Response.json(list(1, a, b));
    if (path === '/authors') return Response.json([{ id: 'author_2', name: 'Two', platformId: 'x', databaseId: 'db_b' }]);
    if (path === '/sync/scope') return Response.json([{ id: 'x', name: 'X', authors: [{ id: 'author_2', name: 'Two', databaseId: 'db_b', newPosts: 1 }] }]);
    asked.push(method + ' ' + path);
    if (path.startsWith('/connections/x/authors?')) return Response.json([{ id: '7', handle: 'same', inLibrary: false }]);
    if (path.startsWith('/connections/x/authors/add')) return Response.json([{ id: 'new_' + path.slice(-1) }]);
    return Response.json({});
  });
  await readLibraries();
  emit('connections', [account('db_a', 'expired', 'Main'), account('db_b', 'connected', 'Other')]);
  assert.deepEqual(connections.getSnapshot().map((s) => s.key), ['db_a/x', 'db_b/x']);
  const { accounts, authors } = await sync.scope();
  assert.deepEqual(accounts.map((s) => [s.id, s.platformId, s.connection]), [['db_a/x', 'x', 'expired'], ['db_b/x', 'x', 'connected']]);
  assert.deepEqual(authors.map((s) => [s.id, s.account]), [['account:db_a/x:7', 'db_a/x'], ['author_2', 'db_b/x'], ['account:db_b/x:7', 'db_b/x']]);
  const added = await sync.addAuthors(authors.filter((s) => !s.inLibrary));
  assert.equal(added.get('account:db_a/x:7').id, 'new_a');
  assert.equal(added.get('account:db_b/x:7').id, 'new_b');
  asked.length = 0;
  await connections.startLogin(accounts[1]);
  await sync.refreshAuthors(accounts[1]);
  assert.deepEqual(asked, ['POST /connections/x/sign-in?databaseId=db_b', 'POST /connections/x/authors/refresh?databaseId=db_b']);
});

test('another name goes to a platform in every library, since only the same name keeps it together', async (t) => {
  const sources = [{ databaseId: 'db_a', id: 'p_1' }, { databaseId: 'db_b', id: 'p_2' }];
  const shown = { id: 'p_1', name: 'Zines', color: '#112233', builtin: false, sources };
  const { calls } = service(t, list(1, a, b), shown, shown, {});
  await readLibraries();
  await library.updatePlatform(shown, { name: 'Zines', color: '#445566', icon: null, url: '', authorUrl: '' });
  assert.equal(calls.length, 2);
  await library.updatePlatform(shown, { name: 'Books', color: '#445566', icon: null, url: '', authorUrl: '' });
  assert.deepEqual(calls.slice(2).map(([method, path, body]) => [method, path, body.name, 'color' in body]), [
    ['PATCH', '/platforms/p_1?databaseId=db_a', 'Books', true], ['PATCH', '/platforms/p_2?databaseId=db_b', 'Books', false],
  ]);
});

test('a picture chosen before the library is sent to the one it is saved in, and only then', async (t) => {
  const { calls } = service(t, list(1, a, b), null);
  await readLibraries();
  const sent = [];
  t.after(() => { delete globalThis.XMLHttpRequest; });
  globalThis.XMLHttpRequest = class {
    upload = {};
    open(method, url) { this.url = url; }
    send(file) {
      sent.push([this.url, file.name]);
      Object.assign(this, { status: 200, response: { id: 'upload_' + sent.length, name: file.name, kind: 'image', size: 1 } });
      this.onload();
      this.onloadend();
    }
  };
  const image = await importFile(new File(['x'], 'face.png', { type: 'image/png' }), undefined, undefined, 'db_a');
  assert.deepEqual(await moveUploads([image, null, 'default:tide'], 'db_a'), [image, null, 'default:tide']);
  assert.equal(sent.length, 1);
  const [moved] = await moveUploads([image], 'db_b');
  assert.deepEqual([moved.id, moved.url], ['upload_2', image.url]);
  assert.deepEqual(sent.map(([url]) => url), ['/api/uploads?name=face.png&databaseId=db_a', '/api/uploads?name=face.png&databaseId=db_b']);
  assert.deepEqual(calls.at(-1), ['DELETE', '/uploads/upload_1', undefined]);
  releaseImage(image.url, true);
});

test('a key keeps authors that are not listed right now, unless its authors are changed', async (t) => {
  const key = { id: 'k', name: 'Demo', suffix: 'abcd', authorIds: ['one', 'two'], includeFutureAuthors: false, permissions: [] };
  const { calls } = service(t, [key], key, key);
  const [before] = await keyActions.keys();
  await keyActions.update('k', { scope: { authorIds: ['two', 'one'], future: true } }, before);
  assert.deepEqual(calls.at(-1), ['PATCH', '/mcp/keys/k', { includeFutureAuthors: true }]);
  await keyActions.update('k', { scope: { authorIds: ['one'], future: true } }, before);
  assert.deepEqual(calls.at(-1), ['PATCH', '/mcp/keys/k', { authorIds: ['one'], includeFutureAuthors: true }]);
});
