// Library search. Each selected domain is a place to look; the result is the union of all of them.
//   title / body / image / files / notes: posts whose title, body text, image names, files (names, and the text of
//                                         documents) or notes on pictures, video and audio match
//   platforms / authors:                  posts on those platforms or by those authors whose title, body or notes match
// With no domain selected, title, body and notes are searched.

export const norm = (s) => (s || '').normalize('NFKC').toLowerCase();

function ranges(hay, q) {
  const out = [];
  if (!q) return out;
  let i = hay.indexOf(q);
  while (i !== -1 && out.length < 8) { out.push([i, i + q.length]); i = hay.indexOf(q, i + q.length); }
  return out;
}

function snippet(text, normText, q, radius = 34) {
  const i = normText.indexOf(q);
  if (i < 0) return null;
  const a = Math.max(0, i - radius), b = Math.min(text.length, i + q.length + radius);
  return { text: (a > 0 ? '…' : '') + text.slice(a, b) + (b < text.length ? '…' : ''), ranges: [[i - a + (a > 0 ? 1 : 0), i - a + (a > 0 ? 1 : 0) + q.length]] };
}

/** → (post) => { title, body, image, files, notes }: which of its fields are searched. */
export function fieldsIn(domains) {
  const any = domains.platforms.length || domains.authors.length || domains.title || domains.body || domains.image || domains.files || domains.notes;
  const D = any ? domains : { ...domains, title: true, body: true, notes: true };
  const plats = new Set(D.platforms), auths = new Set(D.authors);
  return (post) => {
    const own = plats.has(post.platformId) || auths.has(post.authorId);
    return { title: D.title || own, body: D.body || own, notes: D.notes || own, image: D.image, files: D.files };
  };
}

/**
 * docs: [{ post, title, body, imageNames, files: [{ id, name, kind, text }], notes: [{ fileId, name, kind, text }] }] with
 * plain-text fields precomputed, and their normalised copies (nTitle, nBody, nImages; nName and nText of a file, nText
 * of a note).
 * domains: { platforms: [], authors: [], title, body, image, files, notes }
 */
export function searchLibrary(docs, authors, text, domains, limit = 60) {
  const q = norm(text.trim());
  if (!q) return { authors: [], posts: [], total: 0 };
  const fieldsOf = fieldsIn(domains);

  const hits = [];
  for (const d of docs) {
    const look = fieldsOf(d.post);
    const matched = [];
    if (look.title && d.nTitle.includes(q)) matched.push('title');
    if (look.body && d.nBody.includes(q)) matched.push('body');
    if (look.image && d.nImages.includes(q)) matched.push('image');
    const files = look.files ? d.files.filter((f) => f.nName.includes(q) || f.nText.includes(q)) : [];
    if (files.length) matched.push('files');
    const notes = look.notes ? d.notes.filter((n) => n.nText.includes(q)) : [];
    if (notes.length) matched.push('notes');
    if (!matched.length) continue;
    const score = (matched.includes('title') ? 8 : 0) + (matched.includes('body') ? 4 : 0) + (notes.length ? 3 : 0) + (files.length ? 2 : 0) + (matched.includes('image') ? 1 : 0);
    hits.push({ d, matched, files, notes, score });
  }
  hits.sort((a, b) => b.score - a.score || b.d.post.publishedAt.localeCompare(a.d.post.publishedAt));

  const posts = hits.slice(0, limit).map(({ d, matched, files, notes }) => ({
    postId: d.post.id,
    matched,
    titleRanges: ranges(d.nTitle, q),
    snippet: matched.includes('body') ? snippet(d.body, d.nBody, q) : null,
    image: matched.includes('image') ? d.imageNames.find((n) => norm(n).includes(q)) ?? null : null,
    files: files.map((f) => ({ id: f.id, name: f.name, kind: f.kind, ranges: ranges(f.nName, q), snippet: snippet(f.text, f.nText, q) })),
    notes: notes.map((n) => ({ fileId: n.fileId, name: n.name, kind: n.kind, snippet: snippet(n.text, n.nText, q) })),
  }));
  const people = authors.filter((a) => norm(a.name).includes(q) || norm(a.handle).includes(q)).slice(0, 6).map((a) => a.id);
  return { authors: people, posts, total: hits.length, ids: hits.map((h) => h.d.post.id) };
}

/**
 * What several ways to search have found so far, as one result. Each part is missing until its way is done.
 * words: see searchLibrary · meaning: { posts, total }: posts close in meaning that do not have the words · scenes: { images } ·
 * picture: { images, searched }
 * What has the words stays in front, so that nothing somebody is looking at moves when the rest comes in.
 */
export function gather({ words, meaning, scenes, picture }) {
  const authors = words?.authors ?? [], exact = words?.posts ?? [], there = new Set(exact.map((h) => h.post.id));
  return {
    authors, posts: [...exact, ...(meaning?.posts ?? []).filter((h) => !there.has(h.post.id))], total: words?.total ?? 0, similar: meaning?.total ?? 0,
    scenes: scenes?.images ?? [], images: picture?.images ?? [], searched: picture?.searched ?? null,
  };
}
