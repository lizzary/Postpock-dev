// The parts of a post that can be indexed, as the index page chooses and counts them.

/** The states of a post, in the order they are listed in (see the indexing API). */
export const STATES = ['none', 'partial', 'stale', 'failed', 'queued', 'indexed'];
/** The kinds of files that can have an index, in the order they are counted in. A recording has one once there are notes on it. */
export const FILES = ['image', 'video', 'audio', 'attachment'];
/** The indexes a file has: what is to be seen of it, and what there is to read (a document, or the notes on it). */
export const indexesOf = (f) => ['image', 'text'].filter((kind) => f[kind]);
/**
 * Everything of a post that has an index: the post itself (its text), then its files: [{ id, of (what it belongs to: 'post' or a
 * kind of file), kind: 'text' | 'image', status }]. A picture or a video with notes is in there twice, with the same id
 */
export const partsOf = (p) => [{ id: p.id, of: 'post', kind: 'text', status: p.status },
  ...p.files.flatMap((f) => indexesOf(f).map((kind) => ({ id: f.id, of: f.kind, kind, status: f[kind] })))];
export const idsOf = (p) => [p.id, ...p.files.map((f) => f.id)];
/** Not in its index, or only in an old version. */
export const isLacking = (part) => part.status === 'none' || part.status === 'stale';
export const tickState = (n, total) => (n === 0 ? 'off' : n === total ? 'on' : 'mixed');

/** What a part counts as: posts, documents and notes are found by their text, images and videos by how they look. */
const coveredAs = ({ of, kind }) => (of === 'post' ? 'posts' : kind === 'image' ? (of === 'video' ? 'videos' : 'images') : of === 'attachment' ? 'documents' : 'notes');
/** Posts per state, and how much of each kind of thing is indexed. */
export function countUp(authors) {
  const blank = () => ({ total: 0, none: 0, queued: 0, stale: 0, failed: 0, indexed: 0 });
  const out = { all: 0, ...Object.fromEntries(STATES.map((x) => [x, 0])), coverage: { posts: blank(), documents: blank(), notes: blank(), images: blank(), videos: blank() } };
  for (const a of authors) for (const p of a.posts) {
    out.all++; out[p.state]++;
    for (const part of partsOf(p)) { const to = out.coverage[coveredAs(part)]; to.total++; to[part.status]++; }
  }
  return out;
}
