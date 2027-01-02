import assert from 'node:assert/strict';
import { test } from 'node:test';
import {
  PERMISSIONS, PRESETS, applyEdit, chooseAuthors, choosePlatforms, grant, holds, isBlind, noScope, placeOf, placesOf, presetOf, reached, sameScope, scopeEdit, settled,
} from '../src/data/domain/mcpKey.js';

const author = (id, platformId, more) => ({ id, platformId, name: id, ...more });
const library = {
  platforms: [{ id: 'fanbox' }, { id: 'x' }, { id: 'fantia' }],
  authors: [author('f1', 'fanbox'), author('f2', 'fanbox'), author('f3', 'fanbox'), author('x1', 'x'), author('x2', 'x')],
};
const [fanbox, x, fantia] = library.platforms, [f1, f2, f3, x1, x2] = library.authors;
const ids = (scope, directory = library) => reached(scope, directory.authors).map((a) => a.id).join();
const states = (scope, directory = library) => directory.platforms.map((p) => holds(scope, p)).join();

test('a platform comes in with all of its authors, and goes with them', () => {
  const all = choosePlatforms(noScope(), [fanbox, fantia], true, library);
  assert.equal(states(all), 'on,off,on');
  assert.equal(ids(all), 'f1,f2,f3');
  const less = choosePlatforms(all, [fanbox], false, library);
  assert.equal(states(less), 'off,off,on');
  assert.equal(ids(less), '');
  assert.equal(ids(all), 'f1,f2,f3', 'the scope it was made from stays as it is');
});

test('a platform that was taken out by mistake comes back as it was', () => {
  let scope = choosePlatforms(noScope(), [fanbox], true, library);
  scope = chooseAuthors(scope, [f1, f3], false, library);
  scope = choosePlatforms(scope, [fanbox], false, library);
  assert.equal(ids(scope), '');
  scope = choosePlatforms(scope, [fanbox], true, library);
  assert.equal(ids(scope), 'f2');
  // and with everybody when nobody was left on it
  scope = chooseAuthors(scope, [f2], false, library);
  assert.equal(states(scope), 'on,off,off');
  scope = choosePlatforms(choosePlatforms(scope, [fanbox], false, library), [fanbox], true, library);
  assert.equal(ids(scope), 'f1,f2,f3');
});

test('an author brings the platform along, with nobody else, and takes it away again', () => {
  let scope = chooseAuthors(noScope(), [f2, x1], true, library);
  assert.equal(states(scope), 'on,on,off');
  assert.equal(ids(scope), 'f2,x1');
  scope = chooseAuthors(scope, [x1], false, library);
  assert.equal(states(scope), 'on,off,off');
  // one that was chosen itself stays without its authors, for example to create new ones there
  scope = choosePlatforms(scope, [x], true, library);
  scope = chooseAuthors(scope, [x1, x2, f2], false, library);
  assert.equal(states(scope), 'off,on,off');
});

test('those a platform had before it was taken out do not come back with somebody else', () => {
  let scope = choosePlatforms(noScope(), [fanbox], true, library);
  scope = choosePlatforms(scope, [fanbox], false, library);
  scope = chooseAuthors(scope, [f2], true, library);
  assert.equal(ids(scope), 'f2');
});

test('with several databases a platform is in each of them, under the ID it has there', () => {
  const directory = {
    platforms: [{ id: 'x', sources: [{ databaseId: 'a', id: 'x' }, { databaseId: 'b', id: 'x' }] }, { id: 'p1', sources: [{ databaseId: 'a', id: 'p1' }, { databaseId: 'b', id: 'p2' }] }],
    authors: [author('a1', 'x', { databaseId: 'a' }), author('b1', 'x', { databaseId: 'b' }), author('a2', 'p1', { databaseId: 'a' }), author('b2', 'p1', { databaseId: 'b', localPlatformId: 'p2' })],
  };
  const [shared, own] = directory.platforms, [, b1, , b2] = directory.authors;
  assert.deepEqual([placesOf(own), placeOf(b2), placeOf(b1)], [['a/p1', 'b/p2'], 'b/p2', 'b/x']);
  // the key is from a time when only the first one was open
  const earlier = { platforms: new Set(['a/x']), authors: new Set(['a1']), along: new Set() };
  assert.equal(states(earlier, directory), 'mixed,off');
  assert.equal(ids({ ...earlier, authors: new Set(['a1', 'b1']) }, directory), 'a1');
  const completed = choosePlatforms(earlier, [shared], true, directory);
  assert.equal(states(completed, directory), 'on,off');
  assert.equal(ids(completed, directory), 'a1,b1');
  const along = chooseAuthors(earlier, [b2], true, directory);
  assert.deepEqual([...along.platforms], ['a/x', 'a/p1', 'b/p2']);
  assert.equal(states(chooseAuthors(along, [b2], false, directory), directory), 'mixed,off');
});

test('an edit is put on top of what has been added meanwhile', () => {
  const base = settled(choosePlatforms(noScope(), [fanbox], true, library), library);
  let scope = chooseAuthors(base, [f1], false, library);
  scope = chooseAuthors(scope, [x1], true, library);
  const edit = scopeEdit(base, scope);
  // an assistant has created a platform and an author with this key
  const later = { platforms: [...library.platforms, { id: 'new' }], authors: [...library.authors, author('n1', 'new')] };
  const grown = { ...base, platforms: new Set([...base.platforms, 'new']), authors: new Set([...base.authors, 'n1']) };
  const result = settled(applyEdit(grown, edit), later);
  assert.deepEqual([[...result.platforms].sort(), [...result.authors].sort()], [['fanbox', 'new', 'x'], ['f2', 'f3', 'n1', 'x1']]);
  assert.equal(applyEdit(base, undefined), base);
  // what is gone by now is not sent any more
  assert.deepEqual([...settled(scope, { platforms: [fanbox], authors: [f2] }).authors], ['f2']);
  assert.deepEqual([...settled(scope, { platforms: [fanbox], authors: [f2] }).platforms], ['fanbox']);
});

test('only what can be reached makes a difference', () => {
  const there = choosePlatforms(noScope(), [x], true, library), back = choosePlatforms(there, [x], false, library);
  assert.equal(sameScope(noScope(), back, library), true);
  assert.equal(sameScope(there, back, library), false);
  assert.equal(sameScope(there, chooseAuthors(there, [x2], false, library), library), false);
});

test('changing something takes looking it up along, and exporting posts takes reading them', () => {
  const none = { platform: {}, author: {}, post: {}, export: false };
  assert.deepEqual(grant(none, 'author', 'edit', true).author, { edit: true, query: true });
  assert.deepEqual(grant(none, 'post', 'editContent', true).post, { editContent: true, view: true });
  assert.deepEqual(grant(none, 'platform', 'create', true).platform, { create: true }, 'what is new does not have to be found');
  assert.deepEqual(grant(none, null, null, true), { ...none, export: true, post: { view: true } });
  const blind = grant(grant(none, 'post', 'delete', true), 'post', 'view', false);
  assert.deepEqual(blind.post, { delete: true, view: false }, 'it can be taken away on its own');
  assert.deepEqual([isBlind(blind, 'post'), isBlind(blind, 'author'), isBlind(grant(none, 'post', 'create', true), 'post')], [true, false, false]);
  assert.deepEqual(none, { platform: {}, author: {}, post: {}, export: false });
});

test('presets are recognized, whatever else a set of permissions says', () => {
  for (const name of Object.keys(PRESETS)) assert.equal(presetOf(PRESETS[name]()), name);
  const { post, ...rest } = PRESETS.read();
  assert.equal(presetOf({ ...rest, post: { view: true } }), 'read', 'a missing one is one that is not given');
  assert.equal(presetOf(grant(PRESETS.read(), 'post', 'create', true)), 'custom');
  assert.deepEqual(Object.keys(post), PERMISSIONS.post);
});
