// Counting the pages of a long list (see components/paging.jsx). size: how much there is on each, or 'all' for one page with everything.

/** With so few things there is one page, whatever is chosen. */
export const isPaged = (total, sizes) => total > sizes[0];
/** Of all sizes those that make a difference with so many things, the one that is set (now), and the one for all of them. */
export const sizesFor = (sizes, total, now) => sizes.filter((n, i) => !i || n === now || n === 'all' || (sizes.includes('all') ? n : sizes[i - 1]) < total);
export const pageCountOf = (total, size) => (size === 'all' ? 1 : Math.max(1, Math.ceil(total / size)));
/** The page on which the i-th of them is (from 0). */
export const pageOf = (i, size) => (size === 'all' ? 1 : Math.floor(i / size) + 1);
/** What is on a page, counted from 1: [first, last]. */
export const rangeOf = (page, size, total) => (size === 'all' ? [Math.min(total, 1), total] : [Math.min(total, (page - 1) * size + 1), Math.min(total, page * size)]);

/** Page numbers with gaps: 1 … 5 [6] 7 … 20; few: only as many as fit beside each other on a phone, 1 … [6] … 20 */
export function numbersOf(page, count, few) {
  if (count <= (few ? 5 : 7)) return Array.from({ length: count }, (_, i) => i + 1);
  const out = [1], beside = few && page > 2 && page < count - 1 ? 0 : 1;
  const a = Math.max(2, page - beside), b = Math.min(count - 1, page + beside);
  if (a > 2) out.push('…a');
  for (let i = a; i <= b; i++) out.push(i);
  if (b < count - 1) out.push('…b');
  out.push(count);
  return out;
}
