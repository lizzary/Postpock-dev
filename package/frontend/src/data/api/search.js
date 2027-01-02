import { ApiError, request } from './http.js';
import { fileUrl } from './files.js';
import { toFiles, toMoment } from './media.js';
import { uploadId } from './uploads.js';
import { toAuthor, toPlatform, toPostSummary } from './catalog.js';

const fields = ['title', 'body', 'image', 'files', 'notes'];
const fieldName = (id) => id === 'file' ? 'files' : id;
function input({ text, domains, fields: selected = domains, fuzzy, picture, ...filters }) {
  const pictureId = picture && (uploadId(picture) ?? picture.match(/^\/media\/([^/]+)/)?.[1]);
  if (picture && !pictureId) throw new ApiError(404, { code: 'notFound' });
  return {
    ...filters, text, fuzzy, pictureId: pictureId || undefined,
    fields: fields.filter((id) => selected[id]).map((id) => id === 'files' ? 'file' : id),
    platformIds: selected.platforms, authorIds: selected.authors,
  };
}

// The server's half-open UTF-16 ranges already index the excerpt itself.
// A favorite can highlight its entire caption, which needs the source offset.
const ranges = (mark, offset = 0) => mark.ranges.map(({ start, end }) => [start + offset, end + offset]);
const snippet = (mark) => mark && { text: mark.text, ranges: ranges(mark) };
/** A note that was found, and the file it is on. moment: when, in a video or a recording (see toMoment) */
const note = (hit, text) => ({ fileId: hit.fileId, kind: hit.fileKind, url: fileUrl(hit.fileId), moment: toMoment(hit), snippet: text });
const author = (hit) => ({ id: hit.authorId, name: hit.authorName, platformId: hit.platformId, databaseId: hit.databaseId });
function article(hit) {
  const { id, authorId, publishedAt, coverId, title } = hit;
  return {
    post: toPostSummary({ id, authorId, publishedAt, coverId, title: title.text ?? title }),
    author: author(hit),
  };
}
function exact(hit) {
  return {
    ...article(hit), matched: hit.fields.map(fieldName), titleRanges: ranges(hit.title),
    snippet: hit.fields.includes('body') ? snippet(hit.excerpt) : null,
    files: hit.files.map(({ id, kind, name, excerpt }) => ({
      id, kind, name: name.text, ranges: ranges(name), snippet: snippet(excerpt),
    })),
    notes: hit.notes.map((n) => note(n, snippet(n.excerpt))),
  };
}
function similar(hit) {
  const text = hit.excerpt && { text: hit.excerpt, ranges: [] };
  return {
    ...article(hit), similar: true, matched: [fieldName(hit.field)],
    ...(hit.field === 'notes' ? { notes: [note(hit, text)] } : { snippet: text }),
  };
}
/** A picture, or a video by the one of its frames that fits best. */
function image(hit) {
  return {
    id: hit.id, kind: hit.kind, url: fileUrl(hit.id), moment: toMoment(hit), name: hit.extension ? hit.name + '.' + hit.extension : hit.name,
    cover: hit.role === 'cover', post: { id: hit.postId, title: hit.title }, author: author(hit),
  };
}

function libraryPart(frame) {
  switch (frame.method) {
    case 'words': return {
      platforms: (frame.platforms ?? []).map(toPlatform),
      authors: frame.authors.map((a) => ({ ...toAuthor({ ...a, name: a.name.text }), nameRanges: ranges(a.name) })),
      posts: frame.posts.map(exact), total: frame.total,
    };
    case 'meaning': return { posts: frame.posts.map(similar), total: frame.total };
    default: return { images: frame.images.map(image), searched: frame.hasIndexedPictures };
  }
}

function libraryResult({ words, meaning, scenes, picture }) {
  return {
    platforms: words?.platforms ?? [], authors: words?.authors ?? [], posts: [...(words?.posts ?? []), ...(meaning?.posts ?? [])],
    total: words?.total ?? 0, similar: meaning?.total ?? 0,
    scenes: scenes?.images ?? [], images: picture?.images ?? [], searched: picture?.searched ?? null,
  };
}

function favoritePart({ favorites, method, hasIndexedPictures }) {
  const hits = favorites.map((found) => {
    const { id, field, excerpt, fileId } = found;
    const hit = { id, way: method, fileId, moment: toMoment(found) };
    if (!excerpt) return hit;
    if (field === 'title' || field === 'author') {
      hit[field + 'Ranges'] = ranges(excerpt, excerpt.offset);
      hit.caption = snippet(excerpt);
    } else if (field === 'notes') hit.notes = [{ snippet: snippet(excerpt) }];
    else if (field === 'file' || field === 'image') hit.files = [{ kind: field, snippet: snippet(excerpt) }];
    else hit.snippet = snippet(excerpt);
    return hit;
  });
  return { hits, searched: hasIndexedPictures };
}

function favoriteResult(parts) {
  // Several methods can find the same favorite. Keep the server's rank
  // within each group and prefer the exact match regardless of arrival order.
  const seen = new Set(), hits = [];
  for (const id of ['words', 'meaning', 'scenes', 'picture']) {
    for (const hit of parts[id]?.hits ?? []) {
      if (seen.has(hit.id)) continue;
      seen.add(hit.id);
      hits.push(hit);
    }
  }
  return { hits, searched: parts.picture?.searched ?? null };
}

/** The ways to search in the order their files hang on the multimedia page: what was found by its look first, as in the results of the library. */
const MEDIA_WAYS = ['picture', 'scenes', 'words', 'meaning'];

function mediaPart({ files, platforms = [], authors = [], hasIndexedPictures }) {
  return {
    ...toFiles(files), hits: files.hits, searched: hasIndexedPictures,
    titles: Object.fromEntries(Object.entries(files.titles).map(([id, marked]) => [id, ranges({ ranges: marked })])),
    platforms: platforms.map(toPlatform), authors: authors.map((a) => a.id),
  };
}

/**
 * One list of all files that were found. Each is there once: among those with the words if it has them, otherwise where it comes first.
 * groups: [{ way, start, count }] · moments: where in a video or a recording something was found · reasons: the note or the name with the words, by file ·
 * titles: where the words are in the titles of posts · platforms, authors (ids): called by the words
 */
function mediaResult(parts) {
  const found = {
    ids: [], ratios: [], starts: [], groups: [], moments: {}, reasons: {}, titles: parts.words?.titles ?? {},
    platforms: parts.words?.platforms ?? [], authors: parts.words?.authors ?? [], searched: parts.picture?.searched ?? null,
  };
  const worded = new Set(parts.words?.ids), there = new Set();
  for (const way of MEDIA_WAYS) {
    const { ids = [], ratios, starts, hits } = parts[way] ?? {}, start = found.ids.length;
    for (let i = 0, post = -1, last = -1; i < ids.length; i++) {
      const id = ids[i];
      if (starts[post + 1] === i) post++;
      if (there.has(id) || (way !== 'words' && worded.has(id))) continue;
      there.add(id);
      if (post !== last) { found.starts.push(found.ids.length); last = post; }
      found.ids.push(id);
      found.ratios.push(ratios[i]);
      const hit = hits[id], moment = hit && toMoment(hit);
      if (moment) found.moments[id] = moment;
      if (hit?.excerpt) found.reasons[id] = { field: hit.field, ...snippet(hit.excerpt) };
    }
    if (found.ids.length > start) found.groups.push({ way, start, count: found.ids.length - start });
  }
  return found;
}

const finished = (w) => w.state === 'done' || w.state === 'failed';
function client(path, part, join) {
  return {
    run(query, tell) {
      const controller = new AbortController();
      const parts = {};
      let ways, skipped, done = false, results = join(parts);
      const publish = () => tell({ ways, skipped, done, ...results });
      function onFrame(frame) {
        if (frame.type === 'start') {
          ways = frame.running.map((id) => ({ id, state: 'running' }));
          skipped = frame.skipped;
        } else if (frame.type === 'end') {
          if (!ways?.every(finished)) throw new SyntaxError('Incomplete search');
          done = true;
        } else {
          const id = frame.method;
          if (!ways?.some((w) => w.id === id && !finished(w))) throw new SyntaxError('Unexpected search method');
          let update;
          if (frame.type === 'result') {
            parts[id] = part(frame);
            results = join(parts);
            const hits = (frame.files?.ids ?? frame.images)?.length ?? frame.total;
            const found = hits + (frame.authors?.length ?? 0) + (frame.platforms?.length ?? 0);
            update = { id, state: 'done', found };
          } else if (frame.type === 'status') {
            update = { id, state: frame.status === 'searching' ? 'running' : frame.status, code: frame.code };
          } else throw new SyntaxError('Unexpected search frame');
          ways = ways.map((w) => w.id === id ? update : w);
        }
        publish();
      }
      async function run() {
        try {
          await request(path, { method: 'POST', reads: true, body: input(query), signal: controller.signal, onFrame, quiet: true });
          if (!done) throw new ApiError(0, { code: 'badResponse' });
        } catch (error) {
          if (controller.signal.aborted || error.name === 'AbortError' || done) return;
          const failed = { state: 'failed', code: error.code };
          ways = (ways ?? [{ id: query.text ? 'words' : 'picture' }]).map((w) => finished(w) ? w : { ...w, ...failed });
          done = true;
          publish();
        }
      }
      run();
      return () => controller.abort();
    },
  };
}

export const search = client('/search', libraryPart, libraryResult);
export const favoriteSearch = client('/favorites/search', favoritePart, favoriteResult);

/**
 * The files of the multimedia page. What the page is about is not among the platforms and authors that are called by the words. What a way has
 * found is counted as it is listed, without what is in the list already · repeated: that is all it has found
 */
const files = client('/media/search', mediaPart, mediaResult);
export const mediaSearch = {
  run: (query, tell) => files.run(query, ({ ways, ...found }) => {
    const platforms = found.platforms.filter((p) => !query.fields.platforms.includes(p.id)), authors = found.authors.filter((id) => !query.fields.authors.includes(id));
    const count = (way) => found.groups.find((g) => g.way === way)?.count ?? 0;
    const counted = (w) => (w.id === 'words' ? { ...w, found: count('words') + platforms.length + authors.length } : { ...w, found: count(w.id), repeated: w.found > 0 && !count(w.id) });
    tell({ ...found, platforms, authors, ways: ways.map((w) => (w.state === 'done' ? counted(w) : w)) });
  }),
};
