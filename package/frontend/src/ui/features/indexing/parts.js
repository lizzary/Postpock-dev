// The parts of a post that can be indexed, as the index page chooses and counts them.

/** The states of a post, in the order they are listed in (see the indexing API). */
export const STATES = ['none', 'partial', 'stale', 'failed', 'queued', 'indexed'];
/** The post itself (its text), then its files: [{ id, kind, status }]. */
export const partsOf = (p) => [{ id: p.id, kind: 'text', status: p.status }, ...p.files];
export const idsOf = (p) => [p.id, ...p.files.map((f) => f.id)];
/** Not in its index, or only in an old version. */
export const isLacking = (part) => part.status === 'none' || part.status === 'stale';
export const tickState = (n, total) => (n === 0 ? 'off' : n === total ? 'on' : 'mixed');

/** Posts per state, and how much of each kind of thing is indexed. */
export function countUp(authors) {
  const blank = () => ({ total: 0, none: 0, queued: 0, stale: 0, failed: 0, indexed: 0 });
  const out = { all: 0, ...Object.fromEntries(STATES.map((x) => [x, 0])), coverage: { posts: blank(), images: blank(), documents: blank() } };
  const add = (to, status) => { to.total++; to[status]++; };
  for (const a of authors) for (const p of a.posts) {
    out.all++; out[p.state]++;
    add(out.coverage.posts, p.status);
    for (const f of p.files) add(out.coverage[f.kind === 'image' ? 'images' : 'documents'], f.status);
  }
  return out;
}
