import assert from 'node:assert/strict';
import { test } from 'node:test';
import { CHECK_RANGES, daysOf, isWithin } from '../src/data/domain/checkRange.js';

test('the last days include today and cross months, years and leap days', () => {
  assert.deepEqual(daysOf('d7', '2026-12-28'), { from: '2026-12-22' });
  assert.deepEqual(daysOf('d30', '2026-12-28'), { from: '2026-11-29' });
  assert.deepEqual(daysOf('d7', '2027-01-03'), { from: '2026-12-28' });
  assert.deepEqual(daysOf('d30', '2028-03-01'), { from: '2028-02-01' });
  // The clocks change in between, which must not cost a day.
  assert.deepEqual(daysOf('d7', '2026-03-10'), { from: '2026-03-04' });
  assert.deepEqual(daysOf('d7', '2026-11-03'), { from: '2026-10-28' });
});

test('chosen days stay as they are, and two of the ranges are not about days', () => {
  const days = { from: '2025-03-03', to: '2025-03-12' };
  assert.equal(daysOf(days, '2026-12-28'), days);
  assert.deepEqual(CHECK_RANGES.map((range) => !!daysOf(range, '2026-12-28')), [false, true, true, false]);
});

test('both days count, by the date of the database whatever the offset, and without an end up to now', () => {
  const days = { from: '2025-03-03', to: '2025-03-12' };
  assert.ok(isWithin(days, '2025-03-03T00:00:00+09:00'));
  assert.ok(isWithin(days, '2025-03-12T23:59:59+09:00'));
  assert.ok(!isWithin(days, '2025-03-02T23:59:59+09:00'));
  assert.ok(!isWithin(days, '2025-03-13T00:00:00+09:00'));
  assert.ok(isWithin({ from: '2025-03-03' }, '2026-12-28T08:00:00+08:00'));
  assert.ok(!isWithin({ from: '2025-03-03' }, ''));
});
