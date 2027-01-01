import assert from 'node:assert/strict';
import { test } from 'node:test';
import { divide, fold } from '../src/ui/features/updates/stretches.js';

const line = (text = 'A line') => ({ type: 'text', text });
const row = (kind, text) => ({ kind, ...(kind !== 'added' && kind !== 'here' && { before: line(text) }), ...(kind !== 'removed' && kind !== 'away' && { after: line(text) }) });
const rows = (...kinds) => kinds.map((kind) => row(kind));

test('neighbours of one colour are one block, and each of another colour has its own', () => {
  const parts = divide(rows('same', 'removed', 'removed', 'added', 'away', 'here', 'changed', 'format', 'same', 'same', 'added'));
  assert.deepEqual(parts.map((p) => [p.tone, p.rows.length]), [[null, 1], ['removed', 2], ['added', 1], ['moved', 2], ['changed', 1], ['format', 1], [null, 2], ['added', 1]]);
  assert.deepEqual(divide([]), []);
});

test('long lines and files take more of the bar, but nothing takes it all', () => {
  const size = (r) => divide([r])[0].size;
  assert.ok(size(row('removed', 'x')) < size(row('removed', 'x'.repeat(200))));
  assert.equal(size(row('removed', 'x'.repeat(5000))), size(row('removed', 'x'.repeat(900))));
  assert.ok(size({ kind: 'added', after: { type: 'media' } }) > size(row('added', 'x')));
});

test('two lines stay beside a change, and a few more are not worth folding', () => {
  const lengths = (n, first, last) => fold(rows(...Array(n).fill('same')), first, last).map((part) => part.length);
  assert.deepEqual(lengths(8, false, false), [2, 4, 2]);
  assert.deepEqual(lengths(7, false, false), [7, 0, 0]);
  assert.deepEqual(lengths(6, true, false), [0, 4, 2]);
  assert.deepEqual(lengths(6, false, true), [2, 4, 0]);
  assert.deepEqual(lengths(4, true, true), [0, 4, 0]);
});

test('whatever a comparison looks like, its parts are all of it, in order, and only what is the same is folded', () => {
  let seed = 11;
  const random = (n) => { seed = (seed * 1103515245 + 12345) % 2147483648; return Math.floor((seed / 2147483648) * n); };
  const kinds = ['same', 'same', 'same', 'changed', 'removed', 'added', 'away', 'here', 'format'];
  for (let round = 0; round < 400; round++) {
    const all = Array.from({ length: random(60) }, () => row(kinds[random(kinds.length)])), parts = divide(all);
    assert.deepEqual(parts.flatMap((p) => p.rows), all);
    for (const [i, part] of parts.entries()) {
      assert.notEqual(part.tone, parts[i + 1]?.tone);
      assert.ok(part.size > 0 && part.rows.every((r) => (r.kind === 'same') === (part.tone === null)));
      if (!part.tone) assert.deepEqual(fold(part.rows, !i, i === parts.length - 1).flat(), part.rows);
    }
  }
});
