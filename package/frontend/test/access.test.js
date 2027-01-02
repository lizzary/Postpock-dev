import assert from 'node:assert/strict';
import { test } from 'node:test';
import { setImmediate } from 'node:timers/promises';
import { access, folders, initializeAccess, settings } from '../src/data/api/access.js';
import { emit, events } from '../src/data/api/events.js';
import { keyActions } from '../src/data/api/keys.js';
import { databases } from '../src/data/api/databases.js';

const state = {
  loginRequired: false, local: true, passwordEnabled: false, firstRun: true,
  serverActive: false, serverEnabled: true, mcpEnabled: false,
  addresses: [{ name: 'LAN', ip: '192.168.1.3', wireless: true, url: 'http://192.168.1.3:3131' }],
};
const info = { programDir: 'E:\\PostPock', version: '0.0.1', port: 3131 };
const opened = { generation: 4, databases: [{ id: 'db_1', path: 'F:\\Library', primary: true, available: true }] };
const prefs = { language: 'zh-CN', theme: 'dark', syncThreads: 4 };
const failure = (status, code, data) => Response.json({ code, data }, { status });

function responses(t, ...answers) {
  emit('reset');
  const calls = [];
  t.mock.method(globalThis, 'fetch', async (url, { method, body, credentials }) => {
    calls.push([method, url, body && JSON.parse(body)]);
    assert.equal(credentials, 'same-origin');
    const answer = await answers.shift();
    return answer instanceof Response ? answer : Response.json(answer);
  });
  return calls;
}

test('a locked page reads only public access, then uses the session cookie for preferences', async (t) => {
  const locked = { ...state, loginRequired: true, passwordEnabled: true };
  const calls = responses(t, locked, failure(401, 'unauthorized'), failure(429, 'rateLimited', { retryAfter: 24 }),
    { ...locked, loginRequired: false }, info, opened, prefs, locked);
  await initializeAccess();
  assert.equal(access.getSnapshot().locked, true);
  assert.equal(calls.length, 1);
  assert.equal((await access.login('incorrect')).error, 'wrong');
  assert.equal((await access.login('incorrect')).retryIn, 24);
  assert.equal((await access.login('demo')).ok, true);
  assert.deepEqual(calls.slice(3), [
    ['POST', '/api/session', { password: 'demo' }], ['GET', '/api/info', undefined],
    ['GET', '/api/database', undefined], ['GET', '/api/settings', undefined],
  ]);
  assert.equal(access.getSnapshot().locked, false);
  assert.equal(access.getSnapshot().server.running, false);
  assert.equal(access.getSnapshot().server.enabled, true);
  assert.equal(access.getSnapshot().server.addresses[0].kind, 'wifi');
  assert.equal(access.getSnapshot().mcp.endpoint, 'http://127.0.0.1:3131/mcp');
  assert.equal(settings.getSnapshot().defaultDbPath, 'E:\\PostPock\\data');
  assert.equal(settings.getSnapshot().defaultModelFolder, 'E:\\PostPock\\model');
  assert.equal(settings.getSnapshot().version, info.version);
  assert.equal(databases.getSnapshot().primary.name, 'Library');
  assert.equal((await access.lock()).ok, true);
  assert.equal(access.getSnapshot().locked, true);
  assert.equal(settings.getSnapshot().version, undefined);
  assert.deepEqual(calls.at(-1), ['DELETE', '/api/session', undefined]);
});

test('setup and password updates distinguish old stream revocation from session expiry', async (t) => {
  const active = { ...state, firstRun: false, passwordEnabled: true };
  const locked = { ...active, loginRequired: true };
  const calls = responses(t, state, info, opened, prefs, active, active, failure(401, 'unauthorized'), active, locked);
  await initializeAccess();
  const finishing = access.completeSetup({ password: 'demo', server: true, mcp: false });
  emit('access', locked);
  await finishing;
  await setImmediate();
  assert.deepEqual(calls[4], ['POST', '/api/setup', { password: 'demo', serverEnabled: true, mcpEnabled: false }]);
  assert.equal(access.getSnapshot().locked, false);
  assert.equal(access.getSnapshot().firstRun, false);
  assert.equal((await access.disablePassword('bad')).error, 'wrong');
  assert.deepEqual(calls[6], ['PUT', '/api/access/password', { password: '', currentPassword: 'bad' }]);
  assert.equal(access.getSnapshot().locked, false);
  emit('access', locked);
  await setImmediate();
  assert.equal(access.getSnapshot().locked, true);
});

test('preference writes are ordered, roll back on error, and stop on reset', async (t) => {
  const slow = Promise.withResolvers();
  const calls = responses(t, state, info, opened, prefs, { ...prefs, theme: 'light' }, failure(400, 'invalid'), slow.promise);
  await initializeAccess();
  const a = settings.update({ theme: 'light' });
  const b = settings.update({ syncThreads: 8 });
  assert.equal(settings.getSnapshot().theme, 'light');
  assert.equal(settings.getSnapshot().syncThreads, 8);
  assert.equal((await a).ok, true);
  assert.equal((await b).ok, false);
  assert.equal(settings.getSnapshot().syncThreads, 4);
  assert.deepEqual(calls.slice(4), [['PATCH', '/api/settings', { theme: 'light' }], ['PATCH', '/api/settings', { syncThreads: 8 }]]);
  emit('settings', { ...prefs, syncThreads: 2 });
  assert.equal(settings.getSnapshot().syncThreads, 2);
  const pending = [settings.update({ syncThreads: 5 }), settings.update({ syncThreads: 7 })];
  await setImmediate();
  emit('reset');
  slow.resolve({ ...prefs, syncThreads: 5 });
  await Promise.all(pending);
  assert.equal(calls.length, 7);
  assert.equal(settings.getSnapshot().syncThreads, undefined);
  assert.deepEqual(databases.getSnapshot().list, []);
});

test('without its primary database the page asks for no settings, and says why it is missing', async (t) => {
  const gone = { ...opened, databases: [{ ...opened.databases[0], available: false, problem: 'locked' }] };
  const calls = responses(t, state, info, gone);
  await initializeAccess();
  assert.equal(access.getSnapshot().databaseProblem, 'locked');
  assert.equal(calls.length, 3);
});

test('folder requests preserve special characters, extension lists and database flags', async (t) => {
  const path = 'E:\\收藏 & photos+1', entry = { name: '库', path: path + '\\库', database: true };
  const calls = responses(t, { drives: [], folders: [{ path, name: 'pictures' }] },
    { path, parent: 'E:\\', folders: [entry], files: [] }, entry);
  assert.deepEqual((await folders.roots()).places, [{ id: 'pictures', path }]);
  assert.equal((await folders.list(path, { accept: ['ppsnap', 'zip'] })).entries[0].database, true);
  const query = new URL(calls[1][1], 'http://localhost').searchParams;
  assert.equal(query.get('path'), path);
  assert.deepEqual(query.getAll('ext'), ['ppsnap', 'zip']);
  assert.equal((await folders.create(path, '库')).path, entry.path);
  assert.deepEqual(calls[2], ['POST', '/api/host/folders', { parent: path, name: '库' }]);
});

test('the setup key carries the chosen permissions and scope, without retaining the secret in key metadata', async (t) => {
  const issued = { id: 'key_1', name: 'Demo', platformIds: ['x'], authorIds: ['a'], permissions: ['platform.read', 'post.editInfo'], secret: 'demo' };
  const calls = responses(t, issued);
  const result = await keyActions.create({
    name: 'Demo', scope: { platforms: new Set(['x']), authors: new Set(['a']) },
    permissions: { platform: { query: true }, author: {}, post: { editMeta: true } },
  });
  const { id, secret, ...body } = issued;
  assert.deepEqual(calls[0], ['POST', '/api/mcp/keys', body]);
  assert.equal(result.key.id, id);
  assert.equal(result.key.permissions.post.editMeta, true);
  assert.deepEqual([...result.key.scope.platforms, ...result.key.scope.authors], ['x', 'a']);
  assert.equal(result.secret, secret);
  assert.equal('secret' in result.key, false);
});

test('after an update the page starts anew with that of the new version, and otherwise goes on', async (t) => {
  let loads = 0;
  globalThis.location = { reload: () => { loads++; } };
  t.after(() => { delete globalThis.location; });
  const calls = responses(t, state, info, opened, prefs, state, info, opened, prefs, state, { ...info, version: '1.4.0' }, opened);
  await initializeAccess();
  emit('reset');
  await initializeAccess();
  assert.equal(loads, 0);
  emit('reset');
  initializeAccess();                                         // it never ends: the page goes away
  for (let i = 0; i < 20 && !loads; i++) await setImmediate();
  assert.equal(loads, 1);
  assert.equal(calls.length, 11);
});
