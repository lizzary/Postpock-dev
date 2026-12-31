import { PENS } from '../domain/media.js';
import { optional } from './catalog.js';
import { events } from './events.js';
import { fileUrl, frameUrl, previewUrl } from './files.js';
import { request } from './http.js';
import { library, readView, saveOrder } from './library.js';
import { uploadId } from './uploads.js';

export { PENS };

const penNames = new Map(Object.entries(PENS).map(([name, hex]) => [hex, name]));
function toNote(note, i, file, frames) {
  const id = 'note-' + i;
  if (note.atMs != null) {
    const frame = frames.includes(note.atMs) ? frameUrl(file, note.atMs) : null;
    return { id, title: note.title ?? '', text: note.text, at: note.atMs / 1000, frame };
  }
  return {
    id, text: note.text, x: note.x ?? 0.5, y: note.y ?? 0.5,
    marks: (note.strokes ?? []).map(({ color, width, points }) => ({
      pen: penNames.get(color?.toLowerCase()) ?? 'yellow', color, width, points: points.flat(),
    })),
  };
}

// A note card may sit outside the picture, while stored coordinates and
// strokes are fractions of the original dimensions in the closed range 0–1.
const fraction = (x) => Math.max(0, Math.min(x, 1));
function noteInput(note) {
  if (note.at != null) return { title: note.title, text: note.text, atMs: Math.round(note.at * 1000) };
  return {
    text: note.text, x: fraction(note.x), y: fraction(note.y),
    strokes: note.marks.map((mark) => {
      const points = [];
      for (let i = 0; i < mark.points.length; i += 2) points.push([fraction(mark.points[i]), fraction(mark.points[i + 1])]);
      return { color: mark.color ?? PENS[mark.pen], width: fraction(mark.width), points };
    }),
  };
}

/** Where in a video or a recording something was found: { at (seconds), frame (its picture, if there is one) }. null for the file as a whole. */
export const toMoment = ({ atMs, thumbnailUrl }) => (atMs == null ? null : { at: atMs / 1000, frame: thumbnailUrl ?? null });

/**
 * What a file has in the indexes: { state (of all of it), image, text: { state, error }, null for the one it does not have }.
 * image: a picture, or the cover of a video and the moments of its notes · text: what is written in its notes
 */
const toEntry = (entry) => (entry ? { state: entry.status, error: entry.reason } : null);
function toIndex({ indexStatus, imageIndex, textIndex }) {
  return imageIndex || textIndex ? { state: indexStatus, image: toEntry(imageIndex), text: toEntry(textIndex) } : null;
}

export function toMedia(raw) {
  const url = raw.url ?? fileUrl(raw.id);
  const previewSource = ['image', 'video'].includes(raw.kind) ? url : null;
  return {
    ...raw, url: raw.mime === 'image/tiff' ? previewUrl(url, 1600) : url,
    previewSource, preview: raw.thumbnailUrl ?? previewUrl(previewSource, 800),
    ext: raw.extension, duration: raw.durationMs ? raw.durationMs / 1000 : null,
    savedAt: raw.post?.archivedAt, index: toIndex(raw),
    notes: (raw.notes ?? []).map((note, i) => toNote(note, i, raw.id, raw.frames ?? [])),
  };
}

// Media, index and statistics lists omit artwork. Share it between batches and discard
// it on catalog changes or a different database.
let directory;
events.subscribe((topic, data) => {
  if (topic === 'reset' || topic === 'refresh' || (topic === 'library' && !data?.postIds?.length)) directory = null;
});
const byId = (list) => new Map(list.map((x) => [x.id, x]));
export function owners() {
  if (!directory) {
    const attempt = Promise.all([library.authors(), library.platforms()]).then(([authors, platforms]) => ({
      authors: byId(authors.map(({ id, name, avatar, platformId, databaseId, cover, banner }) => ({ id, name, avatar, platformId, databaseId, cover: cover ?? banner }))),
      platforms: byId(platforms.map(({ id, name, icon, color }) => ({ id, name, icon, color }))),
    }));
    attempt.catch(() => { if (directory === attempt) directory = null; });
    directory = attempt;
  }
  return directory;
}

async function items(ids) {
  const list = [...new Set(ids)], files = [];
  for (let i = 0; i < list.length; i += 500) {
    const [batch, catalog] = await Promise.all([
      request('/media/items', { method: 'POST', reads: true, body: { ids: list.slice(i, i + 500) } }), owners(),
    ]);
    for (const row of batch) files.push(toMedia({
      ...row, author: catalog.authors.get(row.author.id) ?? row.author, platform: catalog.platforms.get(row.platform.id) ?? row.platform,
    }));
  }
  return files;
}

async function saveNotes(id, notes) {
  try {
    await request(`/files/${encodeURIComponent(id)}/notes`, { method: 'PUT', body: { notes: notes.map(noteInput) }, quiet: ['notFound'] });
  } catch (error) {
    if (error.code === 'notFound') return null;
    throw error;
  }
  return (await items([id]))[0] ?? null;
}

async function download(ids) {
  const selected = new Set();
  for (const id of new Set(ids)) {
    if (!id.startsWith('post_')) selected.add(id);
    else {
      const { files } = await request('/posts/' + encodeURIComponent(id));
      for (const file of files) if (['cover', 'image', 'video', 'audio', 'attachment'].includes(file.role)) selected.add(file.id);
    }
  }
  const fileIds = [...selected];
  if (!fileIds.length) return null;
  if (fileIds.length === 1) return { url: `/api/files/${encodeURIComponent(fileIds[0])}/download`, name: '' };
  const { token } = await request('/downloads', { method: 'POST', body: { fileIds } });
  return { url: '/api/downloads/' + encodeURIComponent(token), name: 'PostPock.zip' };
}

// A file is submitted as a whole. The service indexes its picture or frames
// and its notes, and skips whichever of them is up to date.
const submitIndex = (fileIds) => request('/index/runs', { method: 'POST', body: { fileIds: [...new Set(fileIds)] } });

function query({ platforms, authors, sort = 'library', fields, like, ...filters }) {
  const [field, order] = sort.split('-');
  return {
    ...filters, platformIds: platforms, authorIds: authors, order,
    sort: ({ published: 'publishedAt', archived: 'archivedAt' })[field] ?? field,
    fields: fields && [...(fields.title ? ['title', 'author'] : []), ...(fields.name ? ['name'] : []), ...(fields.notes ? ['notes'] : [])],
    pictureId: like && (uploadId(like) ?? like.match(/^\/media\/([^/]+)/)?.[1]),
  };
}

async function find(input) {
  const body = query(input);
  const result = await request('/media/query', { method: 'POST', reads: true, body });
  const starts = Object.values(result.postStarts).concat(result.continuedAt ?? []).sort((a, b) => a - b);
  const found = {
    ids: result.ids, counts: { ...result.counts, authors: result.authors?.length ?? 0 }, starts, groups: [], parts: [],
    similar: result.similarCount, searched: result.hasIndexedPictures, moments: {},
  };
  for (const [id, frame] of Object.entries(result.frames ?? {})) {
    const moment = toMoment(frame);
    if (moment) found.moments[id] = moment;
  }
  if (body.postId || !result.ids.length) return found;
  const catalog = await owners();
  if (!body.authorIds?.length && (body.platformIds?.length ?? 0) <= 1) {
    const type = body.platformIds?.length ? 'author' : 'platform';
    const parts = type === 'author' ? result.authors : result.platforms;
    found.parts = parts.map(({ id, name, count, previewId }) => ({
      ...catalog[type + 's'].get(id), type, id, name, count, preview: previewUrl(fileUrl(previewId), 400),
    }));
  }
  // Relevance can return to the same author or month repeatedly. The wall
  // stays flat in that order, with navigation available above it.
  if (body.pictureId || body.fuzzy || (body.sort === 'library' && body.text) || !result.groups.length) return found;
  const authors = byId(result.authors);
  let p = 0;
  for (const { authorId, month, start, count } of result.groups) {
    const first = p;
    while (starts[p] < start + count) p++;
    const author = catalog.authors.get(authorId) ?? authors.get(authorId);
    found.groups.push({ start, count, posts: p - first, author, month });
  }
  return found;
}

async function pick(scope, { count, seed }) {
  if (!scope.platforms?.length && !scope.authors?.length) {
    const picks = await request(`/media/picks?limit=${count}&seed=${seed}`);
    return items(picks.map((p) => p.id));
  }
  const body = query({ ...scope, sort: 'random', seed, kind: 'image' });
  const { ids, postStarts } = await request('/media/query', { method: 'POST', reads: true, body });
  return items(Object.values(postStarts).sort((a, b) => a - b).slice(0, count).map((i) => ids[i]));
}

export const media = { find, items, pick, saveNotes, download, submitIndex };
const viewPath = (scope) => scope === 'all' ? '/views/media' : '/views/media:' + encodeURIComponent(scope);
export const multimediaView = {
  async get(scope) {
    const [all, own] = await Promise.all([readView(viewPath('all')), scope === 'all' ? null : readView(viewPath(scope), optional)]);
    const view = { ...all, ...own };
    const columns = Number.isInteger(view.columns) && view.columns >= 2 && view.columns <= 12 ? view.columns : null;
    return { columns, crop: !!view.crop, titles: view.titles !== false };
  },
  save: (scope, view) => saveOrder(viewPath(scope), view),
};
