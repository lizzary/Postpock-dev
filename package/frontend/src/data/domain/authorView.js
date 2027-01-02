/** How many posts a page of an author can have. */
export const PAGE_SIZES = [12, 20, 30, 60, 120];

/**
 * How the posts of an author are shown: { sort, layout: 'grid' (side by side) | 'single', perRow, perRowPhone (how many of them
 * stand beside each other, at a computer and on a phone), crop (covers are cut to one shape), pageSize }.
 * saved: what the database has of it, which can be nothing, or come from a time when 1 column was the only other choice
 */
export function authorView(saved) {
  const { sort = 'published-desc', layout, columns, perRow, perRowPhone, crop, pageSize } = saved ?? {};
  const between = (n, least, most, first) => (Number.isInteger(n) && n >= least && n <= most ? n : first);
  return {
    sort, layout: (layout ?? (columns === 1 ? 'single' : 'grid')) === 'single' ? 'single' : 'grid',
    perRow: between(perRow, 2, 8, 5), perRowPhone: between(perRowPhone, 2, 3, 2),
    crop: crop !== false, pageSize: PAGE_SIZES.includes(pageSize) ? pageSize : 30,
  };
}
