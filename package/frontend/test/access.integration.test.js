// Point POSTPOCK_TEST_EXE at a Windows build to exercise the real HTTP endpoints.
// Only the executable is copied. The config, databases and passwords are disposable.
import assert from 'node:assert/strict';
import { join } from 'node:path';
import { withBackend } from '../test-support/backend.js';
import { test } from 'node:test';
import { access, folders, getDatabaseGeneration, initializeAccess, settings } from '../src/data/api/access.js';
import { emit, events } from '../src/data/api/events.js';
import { keyActions } from '../src/data/api/keys.js';
import { stats } from '../src/data/api/stats.js';

test('Go service: first launch, locking, key issuance, preferences and switching libraries', {
  skip: !process.env.POSTPOCK_TEST_EXE, timeout: 30_000,
}, (t) => withBackend(t, async ({ dir }) => {
  await initializeAccess();
  const original = settings.getSnapshot().dbPath;
  assert.equal(original, join(dir, 'data'));
  assert.equal(access.getSnapshot().firstRun, true);
  const password = crypto.randomUUID();
  assert.equal((await access.completeSetup({ password, server: false, mcp: true })).ok, true);
  assert.equal(access.getSnapshot().firstRun, false);
  assert.equal(access.getSnapshot().mcp.enabled, true);
  assert.equal((await access.lock()).ok, true);
  assert.equal(access.getSnapshot().locked, true);
  assert.equal((await access.login('wrong')).error, 'wrong');
  assert.equal((await access.login(password)).ok, true);
  assert.equal(access.getSnapshot().locked, false);
  assert.equal((await access.disablePassword('wrong')).error, 'wrong');
  assert.equal(access.getSnapshot().locked, false);
  assert.equal((await access.disablePassword(password)).ok, true);
  assert.equal((await access.setServer(true)).ok, true);
  assert.equal(access.getSnapshot().server.running, false);
  assert.equal((await access.setServer(false)).ok, true);

  const draft = { name: 'Read', scope: { authorIds: [], future: true }, permissions: { platform: {}, author: {}, post: { view: true } } };
  const issued = await keyActions.create(draft);
  assert.ok(issued.secret);
  assert.deepEqual((await keyActions.keys())[0], issued.key);
  assert.equal((await keyActions.update(issued.key.id, { ...draft, name: 'Reader' })).ok, true);
  const rotated = await keyActions.regenerate(issued.key.id);
  assert.ok(rotated.secret && rotated.secret !== issued.secret);
  assert.equal((await keyActions.remove(issued.key.id)).ok, true);
  assert.equal((await keyActions.keys()).length, 0);

  assert.ok((await folders.roots()).drives.length);
  const other = await folders.create(dir, '存档 & images+1');
  assert.equal(other.ok, true);
  const directory = await folders.list(dir, { accept: ['toml', 'ppsnap'] });
  assert.equal(directory.entries.find((e) => e.path === original).library, true);
  assert.equal(directory.files[0].name, 'config.toml');
  assert.equal((await settings.update({ language: 'en', theme: 'dark', syncThreads: 8 })).ok, true);
  const generation = getDatabaseGeneration();
  const stop = events.subscribe((topic) => { if (topic === 'databaseChanged') emit('reset'); });
  t.after(stop);
  assert.equal((await settings.update({ dbPath: join(original, 'nested') })).ok, false);
  assert.equal(getDatabaseGeneration(), generation);
  assert.equal((await settings.update({ dbPath: other.path })).ok, true);
  await initializeAccess();
  assert.equal(settings.getSnapshot().dbPath, other.path);
  assert.ok(getDatabaseGeneration() > generation);
  assert.equal(settings.getSnapshot().syncThreads, 8);
  assert.equal((await settings.update({ syncThreads: 1 })).ok, true);
  assert.equal((await settings.update({ dbPath: original })).ok, true);
  await initializeAccess();
  assert.equal(settings.getSnapshot().syncThreads, 8);
  assert.equal(settings.getSnapshot().language, 'en');
  assert.equal(settings.getSnapshot().theme, 'dark');
  assert.ok((await stats.overview()).disk.free > 0);
  assert.equal((await settings.backup()).snapshots.length, 0);
}));
