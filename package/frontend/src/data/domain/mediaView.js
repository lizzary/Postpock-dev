/** How many files the multimedia page can have on a page; the last choice is all of them on one. Whole rows, as far as there are 2, 3, 4, 5, 6, 10 or 12 to a row. */
export const MEDIA_PAGE_SIZES = [30, 60, 120, 240, 480, 'all'];

/**
 * How files hang on the multimedia page: { columns (how many to a row, null for as many as suit the width), crop (cut to squares),
 * titles (those of their posts stand over them), pageSize }. saved: what the database has of it, which can be nothing
 */
export function mediaView(saved) {
  const { columns, crop, titles, pageSize } = saved ?? {};
  return {
    columns: Number.isInteger(columns) && columns >= 2 && columns <= 12 ? columns : null,
    crop: !!crop, titles: titles !== false,
    pageSize: MEDIA_PAGE_SIZES.includes(pageSize) ? pageSize : 120,
  };
}
