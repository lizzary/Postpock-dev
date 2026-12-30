import assert from 'node:assert/strict';
import { test } from 'node:test';
import { withBackend } from '../test-support/backend.js';
import { folders, initializeAccess, settings } from '../src/data/api/access.js';
import { backup } from '../src/data/api/backup.js';
import { connections, readConnections } from '../src/data/api/connections.js';
import { libraries } from '../src/data/api/libraries.js';
import { library } from '../src/data/api/library.js';
import { search } from '../src/data/api/search.js';
import { stats } from '../src/data/api/stats.js';
import { sync } from '../src/data/api/sync.js';
import { readTasks } from '../src/data/api/tasks.js';

const open = () => libraries.getSnapshot().list;
const ids = (rows) => rows.map((x) => x.id).sort();
test('Go service: libraries are browsed together, and everything stays in the one it belongs to', {
  skip: !process.env.POSTPOCK_TEST_EXE, timeout: 60_000,
}, (t) => withBackend(t, async ({ dir }) => {
  await initializeAccess();
  await settings.update({ language: 'en', syncThreads: 7 });
  const empty = await folders.create(dir, '存档 #2');
  assert.equal((await libraries.mount(empty.path)).error.details.reason, 'unavailable');
  assert.equal(open().length, 1);
  assert.deepEqual(await libraries.mount(empty.path, { create: true }), { ok: true });
  const [a, b] = open();
  assert.equal(b.path, empty.path);
  assert.equal(b.name, '存档 #2');
  assert.ok(a.primary && a.available && b.available && b.free > 0);
  assert.equal((await libraries.mount(b.path)).error.details.reason, 'mounted');

  // new things go to the primary library unless another one is named
  const form = { platformId: 'x', name: 'Same name', handle: 'same' };
  const one = await library.createAuthor(form), two = await library.createAuthor({ ...form, databaseId: b.id });
  assert.deepEqual([one.databaseId, two.databaseId], [a.id, b.id]);
  const zines = await library.createPlatform({ name: 'Zines', color: '#112233', icon: null, site: '', authorUrl: '' });
  const press = await library.createAuthor({ platformId: zines.id, name: 'Press', databaseId: b.id });
  assert.equal(press.databaseId, b.id);
  const shown = async (name) => (await library.platforms()).filter((p) => p.name === name);
  const [merged] = await shown('Zines');
  assert.deepEqual(merged.sources.map((s) => s.databaseId).sort(), [a.id, b.id].sort());
  await library.updatePlatform(merged, { ...merged, name: 'Books' });
  assert.equal((await shown('Zines')).length, 0);
  assert.equal((await shown('Books')).length, 1);
  assert.deepEqual(ids((await library.home()).authors), ids([one, two, press]));
  assert.deepEqual([...(await library.contents())].map(([id, x]) => [id, x.authors]), [[a.id, 1], [b.id, 2]]);

  const found = await new Promise((resolve) => { search.run({ text: 'books', domains: { title: true } }, (x) => { if (x.done) resolve(x); }); });
  assert.deepEqual(found.platforms.map((p) => p.name), ['Books']);
  assert.equal((await stats.overview()).disk.libraries, 2);

  // an account and a history for each of them
  await readConnections();
  assert.equal(new Set(connections.getSnapshot().map((c) => c.key)).size, connections.getSnapshot().length);
  assert.deepEqual([...new Set(connections.getSnapshot().map((c) => c.databaseId))].sort(), [a.id, b.id].sort());
  const { accounts, authors } = await sync.scope();
  assert.equal(accounts.length, connections.getSnapshot().length);
  assert.equal(authors.find((x) => x.id === two.id).account, `${b.id}/x`);
  const created = await backup.create('Only b', [two.id, press.id], b.id);
  assert.ok(created.ok);
  await readTasks();
  assert.ok((await created.done).ok);
  assert.equal((await backup.overview(b.id)).snapshots.length, 1);
  assert.equal((await backup.overview(a.id)).snapshots.length, 0);
  assert.equal((await settings.backup()).snapshots.length, 1);

  // a platform goes from one library and stays in the other
  const [books] = await shown('Books'), from = (id) => books.sources.find((s) => s.databaseId === id);
  assert.equal((await library.wouldDelete({ platformId: from(b.id).id, databaseId: b.id })).authors, 1);
  const deleting = library.deletePlatform(from(b.id).id, { databaseId: b.id });
  await readTasks();
  await deleting;
  assert.deepEqual((await shown('Books'))[0].sources.map((s) => s.databaseId), [a.id]);

  // the settings are those of the primary library, and only copied when asked for
  assert.equal((await libraries.promote(b.id)).ok, true);
  assert.equal(open()[0].id, b.id);
  assert.equal((await settings.update({ syncThreads: 2 })).ok, true);
  assert.equal((await libraries.promote(a.id)).ok, true);
  assert.equal((await libraries.copySettings([b.id])).ok, true);
  assert.equal((await libraries.unmount(b.id)).ok, true);
  assert.equal(libraries.getSnapshot().several, false);
  assert.deepEqual(ids((await library.home()).authors), [one.id]);
  assert.equal((await libraries.open(b.path)).ok, true);
  await initializeAccess();
  // it remembers what was attached to it while it was the primary one
  assert.deepEqual(open().map((l) => l.id), [b.id, a.id]);
  assert.equal(settings.getSnapshot().syncThreads, 7);
  assert.deepEqual(ids((await library.home()).authors), ids([one, two]));
}));
