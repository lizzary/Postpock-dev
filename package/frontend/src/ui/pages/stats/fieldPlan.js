// The map of fields: what takes up the room, laid out as land. Every part of the scope is a block with its name on it,
// divided into fields for what it consists of, each as large as what it stands for. Whatever would be too small to
// carry a name is put together in one field: there are no fields on the map that nobody can name.
import { hash } from '../../art/starry/engine.js';
import { byKind } from './kinds.js';

const GAP = 6, PATH = 2;                     // px around a block, and between the fields in it
const HEAD = 24;                             // px for the name of a block
const NAMED = { w: 62, h: 62 };              // px a block needs for its name

/**
 * Squarified treemap: rectangles for values, each row as close to squares as it gets.
 * items: [{ value, … }] in the order they are laid out in → the same with x, y, w, h
 */
function squarify(items, { x, y, w, h }) {
  const total = items.reduce((sum, i) => sum + i.value, 0), scale = (w * h) / total, out = [];
  if (!(scale > 0) || !Number.isFinite(scale)) return out;
  for (let i = 0; i < items.length;) {
    const side = Math.min(w, h);
    let area = 0, most = 0, least = Infinity, worst = Infinity, end = i;
    for (; end < items.length; end++) {
      const a = items[end].value * scale, sum = area + a, max = Math.max(most, a), min = Math.min(least, a);
      const ratio = Math.max((side * side * max) / (sum * sum), (sum * sum) / (side * side * min));
      if (ratio > worst) break;
      area = sum; most = max; least = min; worst = ratio;
    }
    const deep = area / side;
    let at = 0;
    for (; i < end; i++) {
      const long = (items[i].value * scale) / deep;
      out.push({ ...items[i], ...(w >= h ? { x, y: y + at, w: deep, h: long } : { x: x + at, y, w: long, h: deep }) });
      at += long;
    }
    if (w >= h) { x += deep; w -= deep; } else { y += deep; h -= deep; }
  }
  return out;
}

const SUMS = ['authors', 'posts', 'files', 'bytes'];
/** Several parts as one: { rest: how many, of: the parts, …sum }. */
function together(parts) {
  const sum = { rest: parts.length, of: parts, type: parts[0].type, authors: 0, posts: 0, files: 0, bytes: 0, kinds: {} };
  for (const p of parts) addTo(sum, p, 1);
  return sum;
}
function addTo(sum, part, sign) {
  for (const k of SUMS) sum[k] += sign * part[k];
  for (const [kind, n] of Object.entries(part.kinds)) {
    const own = (sum.kinds[kind] ??= { posts: 0, files: 0, bytes: 0 });
    for (const k of ['posts', 'files', 'bytes']) own[k] += sign * n[k];
  }
}
/** What a whole has besides the parts that are listed, or null: only the largest may be. */
function unlisted(whole, parts) {
  const type = parts[0].type, count = { author: 'authors', post: 'posts' }[type];
  // Only platform previews can omit children. A full author may have thousands of posts.
  if (!count || whole[count] <= parts.length) return null;
  const left = { ...whole, id: null, name: null, cover: null, parts: null, type, kinds: structuredClone(whole.kinds) };
  for (const p of parts) addTo(left, p, -1);
  return left[count] > 0 ? { ...left, rest: left[count] } : null;
}

/**
 * Parts on a piece of land, the largest first; those with less than `least` px² share one field at its end.
 * keep: how many parts get land of their own even if the others are left with a sliver
 * net(rect): what is left of a rectangle to stand for its part, once its name and the paths around it are taken off
 */
function settle(parts, land, { measure, least, keep, net }) {
  const known = parts.filter((p) => p[measure] > 0).sort((a, b) => !!a.rest - !!b.rest || b[measure] - a[measure]);
  const per = (land.w * land.h) / known.reduce((sum, p) => sum + p[measure], 0);
  // together they have to be large enough for a name as well, so the next smallest ones join them until they are
  let from = known.findIndex((p) => p.rest || p[measure] * per < least);
  if (from >= 0) {
    let sum = known.slice(from).reduce((n, p) => n + p[measure], 0);
    while (from > keep && (sum * per < least || from === known.length - 1)) sum += known[--from][measure];
  }
  const small = from < 0 ? [] : known.slice(from), large = from < 0 ? known : known.slice(0, from);
  const rest = small.length ? { ...together(small), rest: small.reduce((n, p) => n + (p.rest ?? 1), 0) } : null;
  return fit([...large, ...(rest ? [rest] : [])].map((part) => ({ part, value: part[measure] })), land, net);
}

/** Squarified, and then again with the values corrected, until the land that is left of each part is true to its value. */
function fit(items, land, net) {
  const total = items.reduce((sum, i) => sum + i.value, 0);
  let values = items.map((i) => i.value), best = null;
  for (let round = 0; round < 12 && !(best?.off < 0.03); round++) {
    const rects = squarify(items.map((i, k) => ({ ...i, value: values[k] })), land), left = rects.map((r) => Math.max(1, net(r)));
    const all = left.reduce((sum, x) => sum + x, 0), short = items.map((i, k) => (i.value / total) * (all / left[k]));
    const off = Math.max(0, ...short.map((x) => Math.abs(Math.log(x))));
    if (!best || off < best.off) best = { rects, off };
    values = values.map((v, k) => v * Math.min(2, Math.max(0.5, short[k])) ** 0.8);
  }
  return best?.rects ?? [];
}

const isNamed = ({ w, h }) => w - 2 * GAP >= NAMED.w && h >= NAMED.h;
/** The land of a block: without its name and the gaps around it. */
function landOf({ x, y, w, h }) {
  const top = isNamed({ w, h }) ? HEAD : 0;
  return { x: x + GAP, y: y + top, w: Math.max(0, w - 2 * GAP), h: Math.max(0, h - top - (top ? GAP : 2 * GAP)) };
}
const areaOf = ({ w, h }) => w * h;

const MOST_COVERS = 48;
/** What a part looks like: its cover, or the covers of what it consists of. */
function coversOf(part, covers = []) {
  if (part.cover) covers.push(part.cover);
  else for (const child of part.of ?? part.parts ?? []) {
    coversOf(child, covers);
    if (covers.length === MOST_COVERS) break;
  }
  return covers;
}

/** A rectangle without the paths around it: what is left for the field, and the field itself. */
const fieldArea = (r) => areaOf({ w: r.w - 2 * PATH, h: r.h - 2 * PATH });
const fieldOf = (block, { part, whole, x, y, w, h }, measure) => ({
  key: `${block}/${whole ? '' : part.id ?? 'rest'}`, part, whole: !!whole,
  x: x + PATH, y: y + PATH, w: Math.max(1, w - 2 * PATH), h: Math.max(1, h - 2 * PATH),
  seed: hash(part.id ?? block, 'field'), covers: coversOf(part), strips: slivers(byKind(part, measure), { w, h }),
});

/**
 * space: see api.stats.space · measure: 'bytes' | 'files' | 'posts' · size: { w, h } of the map in px, narrow: on a phone
 * → { w, h, blocks: [{ key, part, x, y, w, h, named, fields: [field] }] }; the posts of an author are the fields of a
 *   single block that is the whole map, without a name or a part of its own
 * field: { key, part, x, y, w, h, seed, covers: [src], strips: [{ kind, value }] }; part.rest: how many are together in one
 */
export function planFields(space, measure, { w, h, narrow }) {
  const leastBlock = narrow ? 2400 : 3400, leastField = narrow ? 4200 : 5200;
  if (!space.parts.length) return { w, h, blocks: [] };
  const missing = unlisted(space.sum, space.parts), all = missing ? [...space.parts, missing] : space.parts;
  if (space.author) {
    const posts = settle(all, { x: -PATH, y: -PATH, w: w + 2 * PATH, h: h + 2 * PATH }, { measure, least: leastBlock, keep: 1, net: fieldArea });
    return { w, h, blocks: [{ key: space.author.id, part: null, named: false, x: 0, y: 0, w, h, fields: posts.map((f) => fieldOf(space.author.id, f, measure)).filter((f) => f.strips.length) }] };
  }
  // the gaps around the blocks run off the edge, so that the land itself lines up with the page
  const blocks = settle(all, { x: -GAP, y: 0, w: w + 2 * GAP, h: h + GAP }, { measure, least: leastBlock, keep: 1, net: (r) => areaOf(landOf(r)) });
  return {
    w, h,
    blocks: blocks.map(({ part, ...rect }) => {
      const key = part.id ?? 'rest', land = landOf(rect);
      const parts = part.parts?.filter((p) => p[measure] > 0) ?? [], left = parts.length ? unlisted(part, part.parts) : null;
      const inside = parts.length > 1 || left ? settle(left ? [...parts, left] : parts, land, { measure, least: leastField, keep: 0, net: fieldArea }) : [];
      // a single part and a sliver beside it: the strips of the whole say as much
      const divided = inside.length > 2 || (inside.length === 2 && inside.every((f) => Math.min(f.w, f.h) >= 34));
      const fields = divided ? inside : [{ part, whole: true, ...land }];
      return {
        key, part, named: isNamed(rect), x: land.x, y: rect.y, w: land.w, h: land.y - rect.y + land.h,
        fields: fields.map((f) => fieldOf(key, f, measure)).filter((f) => f.strips.length),
      };
    }),
  };
}

/** Without the strips that would be thinner than a stroke of the brush. */
function slivers(strips, { w, h }) {
  const total = strips.reduce((sum, x) => sum + x.value, 0), length = Math.max(w, h);
  const kept = strips.filter((x) => (x.value / total) * length >= 3);
  return kept.length ? kept : strips.slice(0, 1);
}
