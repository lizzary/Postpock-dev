import { PENS } from '../domain/media.js';
import { hashString } from '../domain/random.js';
import { events } from './events.js';
import { fileUrl, previewUrl } from './files.js';
import { request } from './http.js';
import { library, saveOrder } from './library.js';
import { uploadId } from './uploads.js';

export { PENS };

const penNames = new Map(Object.entries(PENS).map(([name, hex]) => [hex, name]));
function toNote(note, i) {
  const id = 'note-' + i;
  if (note.atMs != null) return { id, title: note.title ?? '', text: note.text, at: note.atMs / 1000 };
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

export function toMedia(raw) {
  const url = raw.url ?? fileUrl(raw.id);
  return {
    ...raw, url: raw.mime === 'image/tiff' ? previewUrl(url, 1600) : url,
    ext: raw.extension, duration: raw.durationMs ? raw.durationMs / 1000 : null,
    preview: raw.thumbnailUrl ?? (['image', 'video'].includes(raw.kind) ? previewUrl(url, 800) : null),
    savedAt: raw.post?.archivedAt, index: raw.kind === 'image' ? raw.indexStatus : null,
    notes: (raw.notes ?? []).map(toNote),
  };
}

// /media/items supplies author and platform names only. Share their artwork
// between batches and discard it on catalog changes or a different library.
let directory;
events.subscribe((topic, data) => {
  if (topic === 'reset' || topic === 'refresh' || (topic === 'library' && !data?.postIds?.length)) directory = null;
});
const byId = (list) => new Map(list.map((x) => [x.id, x]));
function owners() {
  if (!directory) {
    const attempt = Promise.all([library.authors(), library.platforms()]).then(([authors, platforms]) => ({
      authors: byId(authors.map(({ id, name, avatar, platformId }) => ({ id, name, avatar, platformId }))),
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
      request('/media/items', { method: 'POST', body: { ids: list.slice(i, i + 500) } }), owners(),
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
  const result = await request('/media/query', { method: 'POST', body });
  const starts = Object.values(result.postStarts).sort((a, b) => a - b);
  const found = { ids: result.ids, counts: result.counts, starts, groups: [], parts: [], similar: 0 };
  if (body.postId || !result.groups.length || body.pictureId || body.fuzzy) return found;
  const catalog = await owners(), authors = byId(result.authors);
  const type = body.authorIds?.length || body.platformIds?.length > 1 ? null : body.platformIds?.length ? 'author' : 'platform';
  const parts = new Map();
  let p = 0;
  for (const { authorId, month, start, count } of result.groups) {
    const first = p;
    while (starts[p] < start + count) p++;
    const author = catalog.authors.get(authorId) ?? authors.get(authorId);
    found.groups.push({ start, count, posts: p - first, author, month });
    if (!author || !type) continue;
    const owner = type === 'author' ? author : catalog.platforms.get(author.platformId);
    if (!owner) continue;
    if (!parts.has(owner.id)) {
      const preview = body.kind === 'audio' || result.counts.audio === result.ids.length ? null : previewUrl(fileUrl(result.ids[start]), 400);
      parts.set(owner.id, { ...owner, type, count: 0, preview });
    }
    parts.get(owner.id).count += count;
  }
  found.parts = [...parts.values()];
  return found;
}

async function pick(scope, { count, seed }) {
  const n = hashString(String(seed));
  if (!scope.platforms?.length && !scope.authors?.length) {
    const picks = await request(`/media/picks?limit=${count}&seed=${n}`);
    return items(picks.map((p) => p.id));
  }
  const { ids } = await find({ ...scope, sort: 'random', seed: n, kind: 'image' });
  return items(ids.slice(0, count));
}

export const media = { find, items, pick, saveNotes, download };
const viewPath = (scope) => scope === 'all' ? '/views/media' : '/views/media:' + encodeURIComponent(scope);
export const multimediaView = {
  async get(scope) {
    const [all, own] = await Promise.all([request(viewPath('all')), scope === 'all' ? null : request(viewPath(scope))]);
    const view = { ...all, ...own };
    const columns = Number.isInteger(view.columns) && view.columns >= 2 && view.columns <= 12 ? view.columns : null;
    return { columns, crop: !!view.crop, titles: view.titles !== false };
  },
  save: (scope, view) => saveOrder(viewPath(scope), view),
};
