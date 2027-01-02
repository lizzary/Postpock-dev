// How the posts of an author stand beside each other, and which of them are on a page.

const CARD = 144, GAP = 16;      // px a card needs at least for its title to be read, and between two that small
export const LEAST = 2, MOST = 8;
/** How many cards can stand beside each other at this width (px); on a phone there is room for three. */
export const mostPerRow = (width, phone) => (phone ? 3 : Math.min(MOST, Math.max(LEAST, Math.floor((width + GAP) / (CARD + GAP)))));

/** How much is written under a cover, by the room there is for a card (px) when n of them share this width: the same for all cards, also where they differ in width. */
export function textFor(width, n) {
  const room = width / n;
  return room > 480 ? 'l' : room > 340 ? 'm' : room > 205 ? 's' : 'xs';
}

const USUAL = 1.5;               // proportions of a cover that there is none of, or that are not known
/** What is narrower or wider than this has a ground of its own, on which it is shown whole. On a phone there is less room to differ. */
const limits = (phone) => (phone ? [0.7, 1.8] : [0.56, 2.4]);

/**
 * Covers as they are, n to a row: each row has one height and is as wide as the page.
 * ratios: width / height of each, in order, undefined where it is not known → [{ share: how much of the width in its row a card gets, ratio: of its cover }]
 */
export function hangRows(ratios, n, phone = false) {
  const [narrowest, widest] = limits(phone), shapes = ratios.map((r) => Math.min(widest, Math.max(narrowest, r || USUAL)));
  const mean = shapes.reduce((a, b) => a + b, 0) / (shapes.length || 1);
  return shapes.map((ratio, i) => {
    const row = shapes.slice(i - (i % n), i - (i % n) + n);
    // the last row is not blown up to the width of the page: it is counted as if it were full
    const sum = row.reduce((a, b) => a + b, 0) + (n - row.length) * mean;
    return { share: Math.floor((ratio / sum) * 1e5) / 1e5, ratio };           // never more than the row has, or its last card would go into the next
  });
}

/** The page on which the i-th of all posts is (from 0), with so many to a page. */
export const pageOf = (i, pageSize) => Math.floor(i / pageSize) + 1;
/** The posts on a page, counted from 1: [first, last]. */
export const rangeOf = (page, pageSize, total) => [Math.min(total, (page - 1) * pageSize + 1), Math.min(total, page * pageSize)];
/** What covers are cut to. Large ones are flat, so that a row does not fill the window; of a small one that would leave next to nothing. */
export const cropFor = (n, phone) => (phone || n > 3 ? 1.5 : n === 3 ? 1.78 : 2);
