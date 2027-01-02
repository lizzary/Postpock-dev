// The painting on the page of the MCP keys says how much a key reaches. Whatever the library and the scope, it has to be right.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { rng } from '../src/ui/art/starry/engine.js';
import { at, lay, middle, placed, strandsOf, swell } from '../src/ui/features/mcp/streams.js';

const AREA = { y0: 94, y1: 195 }, HEIGHT = 208, GATES = [264, 570, 921], LEAST = 12, near = 1e-6;

/** Some platforms with up to `most` authors each, and a scope that takes in a share of them. */
function library(R, platforms, most) {
  const list = Array.from({ length: platforms }, (_, i) => ({ id: 'p' + i }));
  const authors = list.flatMap((p) => Array.from({ length: Math.floor(R() * (most + 1)) }, (_, i) => ({ id: `${p.id}a${i}`, platformId: p.id, postCount: Math.floor(R() ** 3 * 900) })));
  const share = [0, 0.3, 1][Math.floor(R() * 3)], on = list.map(() => R() < share), works = R() < 0.8 ? 1 : 0;
  return strandsOf({ platforms: list, authors }).map((s) => ({ ...s, open: [+on[s.platform], s.empty ? 0 : +(R() < share), works] }));
}
const gets = ({ open }, part) => open.slice(0, part).every(Boolean);

test('strands stay in the picture, in order and beside each other, and get no further than their scope', () => {
  for (let seed = 0; seed < 400; seed++) {
    const R = rng(seed), strands = library(R, 1 + Math.floor(R() * 24), [1, 6, 40][seed % 3]), places = lay(strands, AREA);
    let before = Infinity;
    for (let part = 0; part < 4; part++) {
      const total = places.reduce((sum, p) => sum + p[part].h, 0);
      assert.ok(total <= Math.max(before, LEAST) + near, `seed ${seed}: part ${part} is wider than the one before`);
      before = total;
      places.forEach((p, i) => {
        const { y, h } = p[part], next = places[i + 1]?.[part];
        assert.ok(y >= AREA.y0 - near && y + h <= AREA.y1 + near, `seed ${seed}: out of the picture`);
        assert.ok(!next || next.y >= y + h - near, `seed ${seed}: one lies on the other`);
        assert.equal(h > 0, gets(strands[i], part), `seed ${seed}: strand ${i} in part ${part}`);
      });
      // what gets here lies together in the middle, without a gap for what does not
      const there = places.map((p) => p[part]).filter(({ h }) => h > 0);
      if (there.length) assert.ok(Math.abs(there[0].y + there.at(-1).y + there.at(-1).h - AREA.y0 - AREA.y1) < near, `seed ${seed}: part ${part} is not in the middle`);
      // also where the waves are highest
      if (total) for (let x = 0; x < 1240; x += 31) for (const p of places) { const y = middle(p, GATES, x); assert.ok(y > 0 && y < HEIGHT); }
    }
  }
});

test('however little gets through can be seen, and more posts make a wider strand', () => {
  const authors = Array.from({ length: 500 }, (_, i) => ({ id: 'a' + i, platformId: 'p' + (i % 9), postCount: i })), platforms = Array.from({ length: 9 }, (_, i) => ({ id: 'p' + i }));
  const strands = strandsOf({ platforms, authors }), only = strands.map((s) => ({ ...s, open: [+(s.platform === 4), +(s.id === 'a4'), 1] })), places = lay(only, AREA);
  const one = places[strands.findIndex((s) => s.id === 'a4')];
  assert.ok(one[0].h < 1 && one[2].h >= LEAST - near, `${one[0].h} → ${one[2].h}`);
  const all = lay(strands.map((s) => ({ ...s, open: [1, 1, 1] })), AREA), width = (id) => all[strands.findIndex((s) => s.id === id)][0].h;
  assert.ok(width('a400') > width('a100') && width('a100') > width('a1'));
  // a platform without authors is there as well, and gets as far as the second gate
  const [empty] = strandsOf({ platforms: [{ id: 'x' }], authors: [] });
  assert.deepEqual([empty.id, empty.empty], ['x', true]);
});

test('between the gates a strand is where it was laid, and it moves over without a jump', () => {
  const strands = library(rng(7), 6, 8), places = lay(strands, AREA);
  for (const p of places) {
    assert.deepEqual(at(p, GATES, 0), p[0]);
    const end = at(p, GATES, 1200);
    assert.ok(Math.abs(end.y - p[3].y) < near && Math.abs(end.h - p[3].h) < near);
    for (let x = 0; x < 1200; x++) assert.ok(Math.abs(at(p, GATES, x + 1).y - at(p, GATES, x).y) < 3);
  }
  assert.ok(Math.abs(swell(600)) < 10);
});

test('what rides on the streams has a place of its own, and neighbours are not beside each other', () => {
  for (let n = 1; n < 12; n++) {
    const places = Array.from({ length: n }, (_, i) => placed(i, n, 100, 400)), sorted = [...places].sort((a, b) => a - b);
    assert.ok(sorted[0] > 100 && sorted.at(-1) < 400);
    for (let i = 1; i < n; i++) assert.ok(sorted[i] - sorted[i - 1] > 300 / n - near);
    if (n > 3) for (let i = 1; i < n; i++) assert.ok(Math.abs(places[i] - places[i - 1]) > (300 / n) * 1.5, `${n}: ${i}`);
  }
});
