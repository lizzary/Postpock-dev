import assert from 'node:assert/strict';
import { test } from 'node:test';
import { emit, events } from '../src/data/api/events.js';
import { updates } from '../src/data/api/updates.js';

const waiting = (n) => ({ id: 'update_' + n, postId: 'post_' + n, revision: n });
const served = {
  databaseId: 'db', id: 'update_1', fetchedAt: '2027-01-01T10:00:00+08:00', remoteId: '42', changed: true, modifiedFields: ['title'],
  post: { id: 'post_1', authorId: 'author_1', title: 'Mine', coverId: 'file_1', revision: 3, localModified: true, editedAt: '2026-12-31T10:00:00+08:00' },
  difference: { fields: ['title'], characters: 0, links: 0, added: {}, removed: {}, replaced: {}, notes: 0, favorites: 0, less: false },
};

/** What the service was asked, and a reply to each of it. */
function listen(t, reply) {
  const calls = [];
  t.mock.method(globalThis, 'fetch', async (path, { method, body, keepalive }) => {
    const call = { path: path.replace('/api/sync/updates', ''), method, body: body && JSON.parse(body), keepalive };
    calls.push(call);
    return reply(call);
  });
  t.after(() => emit('reset'));
  return calls;
}

test('an update says which post it is for, and who has changed it', async (t) => {
  listen(t, () => Response.json([served, { ...served, post: { ...served.post, localModified: false, coverId: null } }]));
  const [first, second] = await updates.list();
  assert.deepEqual(first, {
    id: 'update_1', postId: 'post_1', databaseId: 'db', authorId: 'author_1', remoteId: '42', fetchedAt: served.fetchedAt, revision: 3, title: 'Mine',
    cover: '/media/file_1', changed: true, difference: served.difference, modified: { at: '2026-12-31T10:00:00+08:00', parts: ['title'] },
  });
  assert.ok(second.modified === null && second.cover === null);
});

test('both versions are made ready like posts on their page', async (t) => {
  const file = (id) => ({ id, name: id, extension: 'png', kind: 'image', role: 'image', size: 5 });
  const version = (title, id) => ({ title, body: [{ type: 'paragraph', runs: [{ text: title }] }, { type: 'image', fileId: id }], files: [file(id)], links: [], coverId: id });
  const calls = listen(t, () => Response.json({ ...served, current: version('Old', 'a'), proposed: version('New', 'b'), keys: [] }));
  const { before, after } = await updates.detail('post_1');
  assert.equal(calls[0].path, '/post_1');
  assert.deepEqual([before.title, before.blocks[1].file.url, after.title, after.cover.url], ['Old', '/media/a', 'New', '/media/b']);
});

test('what is applied names the version that was looked at, and no more at once than the service takes', async (t) => {
  const calls = listen(t, ({ body }) => Response.json({ applied: body.items.slice(1).map((i) => i.postId), conflicts: [body.items[0].postId] }));
  const told = [];
  t.after(events.subscribe((topic, change) => { if (topic === 'postLists') told.push(change.postIds.length); }));
  const done = await updates.apply(Array.from({ length: 450 }, (_, i) => ({ ...waiting(i), title: 'x' })));
  assert.deepEqual(calls.map((c) => [c.path, c.method, c.body.items.length]), [['/apply', 'POST', 200], ['/apply', 'POST', 200], ['/apply', 'POST', 50]]);
  assert.deepEqual(calls[0].body.items[1], waiting(1));
  assert.deepEqual([done.applied.length, done.conflicts], [447, ['post_0', 'post_200', 'post_400']]);
  // what was refused has not changed, so nobody else says that it has to be read again
  assert.deepEqual(told, [450]);
});

test('keeping the current version is undone without the service ever hearing of it', async (t) => {
  const calls = listen(t, () => Response.json(null));
  const first = updates.decline([waiting(1), waiting(2)]), second = updates.decline([waiting(3)]);
  assert.deepEqual([...updates.declined.getSnapshot()], ['update_1', 'update_2', 'update_3']);
  first.undo();
  await first.settle();
  assert.deepEqual([...updates.declined.getSnapshot()], ['update_3']);
  assert.equal(calls.length, 0);
  await second.settle();
  await second.settle();
  assert.deepEqual(calls.map((c) => [c.path, c.body]), [['/discard', { items: [waiting(3)] }]]);
  assert.deepEqual([...updates.declined.getSnapshot()], ['update_3']);
});

test('if that could not be told to the service, the update waits on', async (t) => {
  listen(t, () => Response.json({ code: 'busy' }, { status: 409 }));
  const { settle } = updates.decline([waiting(1)]);
  await settle();
  assert.equal(updates.declined.getSnapshot().size, 0);
});

test('a database switch forgets what was decided in the other one', async (t) => {
  const calls = listen(t, () => Response.json(null));
  const { settle } = updates.decline([waiting(1)]);
  emit('reset');
  await settle();
  assert.equal(calls.length, 0);
  assert.equal(updates.declined.getSnapshot().size, 0);
});
