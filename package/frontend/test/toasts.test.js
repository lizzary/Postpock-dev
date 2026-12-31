import assert from 'node:assert/strict';
import { afterEach, beforeEach, mock, test } from 'node:test';
import { UNDO, clearToasts, dismiss, dismissUndos, goOn, holdUndos, spentOf, stop, toast, toastList, undoToast } from '../src/ui/lib/toasts.js';

beforeEach(() => mock.timers.enable({ apis: ['setTimeout', 'Date'], now: 1_000_000 }));
afterEach(() => { holdUndos(false); clearToasts(); mock.timers.reset(); });
const pass = (ms) => mock.timers.tick(ms);
const seen = () => toastList.getSnapshot().filter((t) => t.state === 'in').map((t) => t.message);
/** Deletes something: its name is put into `gone` once it can't be brought back. */
const gone = [], deleted = (name) => undoToast(name, { label: 'Undo', onUndo() {}, onDismiss: () => gone.push(name) });
beforeEach(() => { gone.length = 0; });

test('every undo has a countdown of its own and gives up what was put away when it is over', () => {
  assert.equal(UNDO, 10_000);
  deleted('a');
  pass(4000);
  const b = deleted('b');
  pass(5999);
  assert.deepEqual(seen(), ['a', 'b']);
  assert.equal(spentOf(b), 5999);
  pass(1);
  assert.deepEqual(seen(), ['b']);
  assert.deepEqual(gone, ['a']);
  pass(4000);
  assert.deepEqual(seen(), []);
  assert.deepEqual(gone, ['a', 'b']);
  pass(260);
  assert.equal(toastList.getSnapshot().length, 0);
});

test('one is dismissed without the others, and the one that comes to light has its whole time again', () => {
  const [a, b, c] = ['a', 'b', 'c'].map(deleted);
  pass(9000);
  dismiss(b);
  assert.deepEqual(seen(), ['a', 'c']);
  assert.equal(spentOf(a), 9000);
  dismiss(c);
  assert.deepEqual(seen(), ['a']);
  assert.deepEqual(gone, ['b', 'c']);
  assert.equal(spentOf(a), 0);
  assert.equal(toastList.getSnapshot().find((t) => t.id === a).round, 1);
  pass(9999);
  assert.deepEqual(seen(), ['a']);
  pass(1);
  assert.deepEqual(seen(), []);
});

test('undoing keeps what was put away, and the others stay', () => {
  deleted('a');
  const b = deleted('b');
  dismiss(b, true);
  dismiss(b);
  assert.deepEqual(seen(), ['a']);
  assert.deepEqual(gone, []);
});

test('all are dismissed at once, other messages stay', () => {
  toast('saved', { duration: 20_000 });
  for (const name of ['a', 'b', 'c']) deleted(name);
  dismissUndos();
  assert.deepEqual(seen(), ['saved']);
  assert.deepEqual(gone, ['a', 'b', 'c']);
  pass(60_000);
  assert.deepEqual(gone, ['a', 'b', 'c']);
});

test('they wait together while one of them is pointed at, those that come meanwhile as well', () => {
  const a = deleted('a');
  pass(9500);
  holdUndos(true);
  const b = deleted('b');
  pass(60_000);
  assert.deepEqual(seen(), ['a', 'b']);
  assert.deepEqual([spentOf(a), spentOf(b)], [9500, 0]);
  holdUndos(false);
  pass(1599);                    // nobody loses one in the moment the pointer leaves
  assert.deepEqual(seen(), ['a', 'b']);
  pass(1);
  assert.deepEqual(seen(), ['b']);
  pass(8400);
  assert.deepEqual(seen(), []);
});

test('other messages wait on their own', () => {
  const a = toast('a'), b = toast('b');
  stop(a);
  pass(3800);
  assert.deepEqual(seen(), ['a']);
  goOn(b);                       // it is gone already
  goOn(a);
  goOn(a);
  pass(3800);
  assert.deepEqual(seen(), []);
});
