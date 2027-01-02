import assert from 'node:assert/strict';
import { test } from 'node:test';
import { settings } from '../src/data/api/access.js';
import { connections } from '../src/data/api/connections.js';
import { emit, events } from '../src/data/api/events.js';
import { request } from '../src/data/api/http.js';
import { compareDatabases, databases, eachDatabase, readDatabases, within } from '../src/data/api/databases.js';
import { keyActions } from '../src/data/api/keys.js';
import { library } from '../src/data/api/library.js';
import { sync } from '../src/data/api/sync.js';
import { importFile, moveUploads, releaseImage } from '../src/data/api/uploads.js';
import { databaseNames, databaseSlots, drivesOf } from '../src/data/domain/databases.js';
import { arrange, volumesFor } from '../src/ui/art/land/books.js';

const row = (id, path, values) => ({ id, path, primary: false, available: true, ...values });
const a = row('db_a', 'C:\\PostPock\\data', { primary: true, freeBytes: 9 }), b = row('db_b', 'D:\\Archive'), c = row('db_c', 'E:\\Photos\\2026');
const gone = { available: false, problem: 'unavailable' };
const list = (generation, ...databases) => ({ generation, databases });

/** Answers with the next one each time, and tells what was asked for and which topics were announced. */
function service(t, ...answers) {
  emit('reset');
  const calls = [], topics = [];
  t.after(() => emit('reset'));
  t.after(events.subscribe((topic) => { if (['refresh', 'reset', 'error', 'databaseGone'].includes(topic)) topics.push(topic); }));
  t.mock.method(globalThis, 'fetch', async (url, { method, body }) => {
    if (url === '/api/platforms' && method === 'GET') return Response.json([]);       // the connections read them again on their own
    calls.push([method, url.slice(4), body && JSON.parse(body)]);
    const answer = await answers.shift();
    return answer instanceof Response ? answer : Response.json(answer);
  });
  return { calls, topics };
}
const failure = (status, code, data) => Response.json({ code, data }, { status });

test('databases are called by their folder, with as much above it as it takes to tell them apart', () => {
  assert.deepEqual(databaseNames(['C:\\PostPock\\data', 'D:\\Archive', 'E:\\']), ['PostPock\\data', 'Archive', 'E:']);
  assert.deepEqual(databaseNames(['E:\\Photos\\2026', 'E:\\Photos 2026']), ['Photos\\2026', 'Photos 2026']);
  assert.deepEqual(databaseNames(['D:\\one\\Photos', 'E:\\two\\photos\\', 'E:\\Photos']), ['one\\Photos', 'two\\photos', 'E:\\Photos']);
  assert.deepEqual(databaseNames(['C:\\data', 'D:\\data', 'D:\\Data\\data']), ['C:\\data', 'D:\\data', 'Data\\data']);
  assert.deepEqual(databaseNames(['D:\\Same', 'D:\\same']), ['D:\\Same', 'D:\\same']);
  assert.deepEqual(drivesOf(['d:\\x', 'C:\\y', 'D:\\z', '/srv']), ['C', 'D']);
});

test('a database keeps its number whatever order they are in, and no two share one while there are enough', () => {
  const ids = Array.from({ length: 10 }, (_, i) => 'db_' + i), slots = databaseSlots(ids);
  assert.deepEqual(databaseSlots([...ids].reverse()), slots);
  assert.equal(new Set(ids.slice(0, 8).map((id) => databaseSlots(ids.slice(0, 8)).get(id))).size, 8);
  assert.ok([...slots.values()].every((n) => n >= 0 && n < 8));
});

test('a database has more books the more authors are in it, and an empty one has a book too', () => {
  assert.deepEqual([0, 1, 2, 3].map(volumesFor), [1, 1, 2, 3]);
  const counts = Array.from({ length: 1000 }, (_, authors) => volumesFor(authors));
  assert.ok(counts.every((n, i) => Number.isInteger(n) && (i === 0 || (n >= counts[i - 1] && n <= counts[i - 1] + 1))));
  assert.equal(counts.at(-1), 7);
});

test('a set takes no more room than there is for it, on its shelf and on the desk, whichever one it is', () => {
  for (let seed = 0; seed < 997; seed += 7) for (let count = 1; count <= 7; count++) {
    const shelf = arrange('standing', seed, count, 78), desk = arrange('lying', seed, count, 152);
    assert.equal(shelf.volumes.length, count);
    assert.ok(shelf.wide > 0 && shelf.volumes.every((v) => v.x + v.w < 124), `shelf ${seed}/${count}`);          // 118 px for the books, 16 px to the words
    assert.ok(desk.volumes.every((v) => v.x > -110 && v.x + v.w < 110 && v.y > -215 && v.y + v.h < 40), `desk ${seed}/${count}`);
    // the same volumes in the same order: they are recognized on their way from one to the other
    assert.deepEqual(shelf.volumes.map((v) => [v.nr, v.tone]), desk.volumes.map((v) => [v.nr, v.tone]));
  }
});

test('mounting and unmounting only reads again, another primary database starts anew, and nothing is told twice', async (t) => {
  const { calls, topics } = service(t, list(1, a), list(2, a, b), list(3, { ...b, primary: true }, { ...a, primary: false }), list(4, { ...c, primary: true }));
  await readDatabases();
  assert.equal(databases.getSnapshot().several, false);
  assert.equal(within('/authors', 'db_a'), '/authors');
  assert.deepEqual(eachDatabase(), [undefined]);
  assert.deepEqual(topics, []);

  assert.deepEqual(await databases.mount('D:\\Archive'), { ok: true });
  assert.deepEqual(calls.at(-1), ['POST', '/database/mount', { path: 'D:\\Archive', create: false }]);
  emit('databases', list(2, a, b));
  assert.deepEqual(topics, ['refresh']);
  assert.equal(within('/authors', 'db_b'), '/authors?databaseId=db_b');
  assert.equal(within('/authors?limit=5', 'db_b'), '/authors?limit=5&databaseId=db_b');
  assert.deepEqual(eachDatabase(), ['db_a', 'db_b']);
  const { slot } = databases.getSnapshot().list[1];

  await databases.promote('db_b');
  assert.equal(databases.getSnapshot().primary.name, 'Archive');
  assert.equal(databases.getSnapshot().primary.slot, slot);
  emit('databases', list(2, a, b));                           // an event from before that took longer
  assert.equal(databases.getSnapshot().primary.id, 'db_b');
  assert.deepEqual(topics, ['refresh', 'refresh']);

  emit('databases', list(4, { ...c, primary: true }));
  assert.deepEqual(topics, ['refresh', 'refresh', 'reset']);
});

test('a drive that is pulled out leaves the others, but without the primary database everything stops until it is back', async (t) => {
  const { topics } = service(t, list(1, a, b));
  await readDatabases();
  emit('databases', list(1, a, { ...b, ...gone }));
  assert.deepEqual(eachDatabase(), ['db_a']);
  assert.equal(databases.getSnapshot().list[1].problem, 'unavailable');
  assert.deepEqual(topics, ['refresh']);
  emit('databases', list(1, { ...a, ...gone }, b));
  assert.equal(topics.at(-1), 'reset');
  emit('databases', list(1, { ...a, ...gone }, b));             // what the page reads first when it starts again
  assert.equal(databases.getSnapshot().problem, 'unavailable');
  emit('databases', list(1, a, b));
  assert.deepEqual(topics, ['refresh', 'reset', 'reset']);
});

test('after a pause the page goes on if only a database came or went, and not if a snapshot was loaded or another one opened', async (t) => {
  const { topics } = service(t, list(1, a), list(1, a), list(2, a, b), list(3, a, b), list(4, { ...c, primary: true }), list(4, { ...a, ...gone }, b));
  await readDatabases();
  assert.equal(await compareDatabases(), true);
  assert.equal(await compareDatabases(), true);
  assert.equal(databases.getSnapshot().several, true);
  assert.equal(await compareDatabases(), false);
  assert.equal(await compareDatabases(), false);
  assert.equal(await compareDatabases(), false);
  assert.deepEqual(topics, []);
});

test('why a folder cannot be used is passed on instead of announced, and changes nothing', async (t) => {
  const { topics } = service(t, list(1, a), failure(409, 'conflict', { reason: 'sameAuthors', same: { databaseId: 'db_a', names: ['Aoi'], count: 1 } }));
  await readDatabases();
  const { ok, error } = await databases.mount('D:\\Copy');
  assert.equal(ok, false);
  assert.equal(error.details.reason, 'sameAuthors');
  assert.equal(databases.getSnapshot().list.length, 1);
  assert.deepEqual(topics, []);
});

test('opening another database reads what is open then, since the answer does not say', async (t) => {
  const { calls, topics } = service(t, list(1, a), { databaseDir: c.path }, list(2, { ...c, primary: true }, b));
  await readDatabases();
  assert.equal((await databases.open(c.path)).ok, true);
  assert.deepEqual(calls.slice(1), [['PUT', '/database', { path: c.path }], ['GET', '/database', undefined]]);
  assert.deepEqual(topics, ['reset']);
});

test('reading waits while databases are opened, writing does not, and a database that is gone is looked for at once', async (t) => {
  const { calls, topics } = service(t, list(1, a, b), failure(503, 'switching'), ['read'], failure(503, 'switching'), failure(503, 'libraryOffline'), list(1, a, { ...b, ...gone }));
  await readDatabases();
  assert.deepEqual(await request('/authors'), ['read']);
  assert.deepEqual(topics, []);
  await assert.rejects(request('/settings', { method: 'PATCH', body: {} }), { code: 'switching' });
  await assert.rejects(request('/authors?databaseId=db_b', { method: 'POST', body: {} }), { code: 'libraryOffline' });
  await new Promise((resolve) => { setTimeout(resolve); });
  assert.deepEqual(calls.at(-1), ['GET', '/database', undefined]);
  assert.equal(databases.getSnapshot().list[1].available, false);
  assert.deepEqual(topics, ['error', 'databaseGone', 'error', 'refresh']);
});

test('a platform has one account whatever is open: whoever is saved in any database is not new, and the others go where they are sent', async (t) => {
  emit('reset');
  t.after(() => emit('reset'));
  const asked = [];
  t.mock.method(globalThis, 'fetch', async (url, { method }) => {
    const path = url.slice(4);
    if (path === '/database') return Response.json(list(1, a, b));
    if (path === '/platforms') return Response.json([]);
    if (path === '/authors') return Response.json([{ id: 'author_2', name: 'Two', platformId: 'x', databaseId: 'db_b' }]);
    if (path === '/sync/scope') return Response.json([{ id: 'x', name: 'X', authors: [{ id: 'author_2', name: 'Two', databaseId: 'db_b', newPosts: 1 }] }]);
    asked.push(method + ' ' + path);
    // inLibrary is about the primary database: author 5 is only in the other one
    if (path === '/connections/x/authors') return Response.json([{ id: '5', handle: 'two', inLibrary: false, databaseIds: ['db_b'] }, { id: '7', handle: 'new', inLibrary: false }]);
    if (path.startsWith('/connections/x/authors/add')) return Response.json(['author_7']);
    return Response.json({});
  });
  await readDatabases();
  emit('connections', [{ platformId: 'x', state: 'connected', account: { id: '1', name: 'Reader' }, authorCount: 2, progress: null }]);
  const { platforms, authors } = await sync.scope();
  assert.deepEqual(platforms.map((p) => [p.id, p.connection, p.account]), [['x', 'connected', 'Reader']]);
  assert.deepEqual(authors.map((s) => [s.id, s.platformId, s.inLibrary]), [['author_2', 'x', true], ['account:x:7', 'x', false]]);
  assert.equal(authors[0].databaseId, 'db_b');
  asked.length = 0;
  assert.equal((await sync.addAuthors([authors[1]], 'db_b')).get('account:x:7'), 'author_7');
  await connections.startLogin('x');
  await sync.refreshAuthors('x');
  assert.deepEqual(asked, ['POST /connections/x/authors/add?databaseId=db_b', 'POST /connections/x/sign-in', 'POST /connections/x/authors/refresh']);
  // with a single one there is nothing to say
  emit('databases', list(2, a));
  asked.length = 0;
  await sync.addAuthors([authors[1]], 'db_a');
  assert.deepEqual(asked, ['POST /connections/x/authors/add']);
});

test('another name goes to a platform in every database, since only the same name keeps it together', async (t) => {
  const sources = [{ databaseId: 'db_a', id: 'p_1' }, { databaseId: 'db_b', id: 'p_2' }];
  const shown = { id: 'p_1', name: 'Zines', color: '#112233', builtin: false, sources };
  const { calls } = service(t, list(1, a, b), shown, shown, {});
  await readDatabases();
  await library.updatePlatform(shown, { name: 'Zines', color: '#445566', icon: null, url: '', authorUrl: '' });
  assert.equal(calls.length, 2);
  await library.updatePlatform(shown, { name: 'Books', color: '#445566', icon: null, url: '', authorUrl: '' });
  assert.deepEqual(calls.slice(2).map(([method, path, body]) => [method, path, body.name, 'color' in body]), [
    ['PATCH', '/platforms/p_1?databaseId=db_a', 'Books', true], ['PATCH', '/platforms/p_2?databaseId=db_b', 'Books', false],
  ]);
});

test('a picture chosen before the database is sent to the one it is saved in, and only then', async (t) => {
  const { calls } = service(t, list(1, a, b), null);
  await readDatabases();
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

test('a key says in which databases its platforms are chosen, and its scope is sent as a whole or not at all', async (t) => {
  const key = { id: 'k', name: 'Demo', suffix: 'abcd', platformIds: ['p1', 'x'], sources: [{ databaseId: 'db_a', id: 'x' }, { databaseId: 'db_b', id: 'p1' }], authorIds: ['one'], permissions: [] };
  const { calls } = service(t, [key], key, key);
  const [{ scope }] = await keyActions.keys();
  assert.deepEqual([[...scope.platforms], [...scope.authors]], [['db_a/x', 'db_b/p1'], ['one']]);
  await keyActions.update('k', { name: 'Other' });
  assert.deepEqual(calls.at(-1), ['PATCH', '/mcp/keys/k', { name: 'Other' }]);
  // a platform of the service has the same ID in both databases
  await keyActions.update('k', { scope: { platforms: new Set(['db_a/x', 'db_b/x', 'db_b/p1']), authors: new Set(['one', 'two']) } });
  assert.deepEqual(calls.at(-1), ['PATCH', '/mcp/keys/k', { platformIds: ['x', 'p1'], authorIds: ['one', 'two'] }]);
});

test('a database from another version says which one it takes, and only a newer one can be opened by an update', async (t) => {
  const old = (reason, found) => ({ available: false, problem: 'databaseVersion', version: { reason, found } });
  service(t, list(1, a, { ...b, ...old('newer', '1.4.0') }, { ...c, ...old('migration', '0.0.0') }));
  await readDatabases();
  const [first, second, third] = databases.getSnapshot().list;
  assert.deepEqual([first.version, first.needs], [null, null]);
  assert.deepEqual([second.problem, second.needs], ['databaseVersion', '1.4.0']);
  assert.deepEqual([third.version.reason, third.needs], ['migration', null]);
});

test('a database that turns out to be open already is shown, and one that is refused for another reason is not looked for', async (t) => {
  const { calls } = service(t, list(1, a), failure(409, 'conflict', { reason: 'mounted' }), list(1, a, b), failure(422, 'databaseVersion', { reason: 'databaseVersion', version: { reason: 'newer', found: '1.4.0' } }));
  await readDatabases();
  assert.equal((await databases.mount(b.path)).ok, false);
  assert.equal(databases.getSnapshot().list.length, 2);
  assert.equal((await databases.mount(c.path)).error.details.version.found, '1.4.0');
  assert.equal(calls.length, 4);
});

test('snapshots that cannot be read are left out of the sum and named, and any other error is one', async (t) => {
  const { topics } = service(t, list(1, a, b), { snapshots: [{ id: 's', createdAt: '2026-12-30', changes: { added: 2, modified: 0, deleted: 0 } }], working: { added: 1, modified: 0, deleted: 0 } }, failure(422, 'checksum'),
    failure(500, 'internal'), { snapshots: [], working: { added: 0, modified: 0, deleted: 0 } });
  await readDatabases();
  const { snapshots, pending, troubles } = await settings.backup();
  assert.deepEqual([snapshots.length, pending.total], [1, 1]);
  assert.deepEqual(troubles.map((x) => [x.databaseId, x.kind]), [['db_b', 'damaged']]);
  assert.deepEqual(topics, []);
  await assert.rejects(settings.backup(), { code: 'internal' });
});

test('what goes with an author is known without the snapshots, too', async (t) => {
  const { topics } = service(t, list(1, a));
  await readDatabases();
  t.mock.method(globalThis, 'fetch', async (url) => (url.includes('/snapshots') ? failure(422, 'snapshotVersion', { version: { reason: 'newer', found: '1.4.0' } }) : Response.json(/impact|delet/.test(url) ? { postCount: 3, fileCount: 4, authorCount: 1 } : [])));
  const { posts, snapshot, trouble } = await library.wouldDelete({ authorId: 'x', databaseId: 'db_a' });
  assert.deepEqual([posts, snapshot, trouble.found], [3, undefined, '1.4.0']);
  assert.deepEqual(topics, []);
});

test('the ribbon goes round every volume and the seal is within its picture, on the shelf and on the desk', () => {
  for (const [pose, size] of [['standing', 78], ['lying', 152]]) for (let seed = 0; seed < 200; seed += 7) for (let count = 1; count <= 7; count++) {
    const { tie, volumes } = arrange(pose, seed, count, size, true), { at: [x, y], r } = tie.seal;
    assert.ok(x - r >= tie.x && x + r <= tie.x + tie.w && y - r >= tie.y && y + r <= tie.y + tie.h, `${pose} ${seed} ${count}`);
    const xs = tie.ribbons.flat().map((p) => p[0]), middles = volumes.map((v) => v.middle[0]);
    assert.ok(Math.min(...xs) <= Math.min(...middles) && Math.max(...xs) >= Math.max(...middles));
  }
  assert.equal(arrange('lying', 1, 3, 78).tie, null);
});
