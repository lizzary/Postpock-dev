import { request } from './http.js';
import { fileUrl } from './files.js';
import { connectionState } from './connections.js';

export async function optional(path) {
  try { return await request(path, { quiet: ['notFound'] }); }
  catch (error) {
    if (error.code === 'notFound') return null;
    throw error;
  }
}

/** databaseId: the library whose account counts, for the platform of an author; without it all that are open */
export function toPlatform(p, databaseId) {
  return {
    ...p, kind: p.builtin ? 'builtin' : 'custom', site: p.url,
    authorUrl: p.authorUrl?.replace('{id}', '{handle}') ?? '',
    connection: connectionState(p.id, databaseId) ?? (p.builtin ? (p.connectable ? 'disconnected' : 'unsupported') : null),
  };
}

export function platformInput({ name, color, icon, site, authorUrl }) {
  return {
    name, color, icon: icon === null ? '' : icon, url: site?.trim(),
    authorUrl: authorUrl?.trim().replace('{handle}', '{id}'),
  };
}

// The server accepts a pattern name or a file ID. The fallback for imported
// authors without a header must be stable, including on a different device.
const patterns = ['swirl', 'dawnhills', 'tide', 'snowfield', 'cloudland', 'mosaic', 'meadow', 'lanterns'];
function fallback(id) {
  let seed = 0;
  for (const c of id) seed = (seed * 31 + c.charCodeAt(0)) >>> 0;
  return patterns[seed % patterns.length];
}
const picture = (value) => value && !value.startsWith('file_') ? 'default:' + value : fileUrl(value);

export function toAuthor(a) {
  return {
    ...a,
    avatar: picture(a.avatar), banner: picture(a.header || fallback(a.id)), cover: picture(a.cover),
    coverFocus: { x: a.crop, y: a.crop },
    stats: { files: a.fileCount, media: a.mediaCount, bytes: a.bytes },
  };
}

export async function fetchAuthor(id) {
  const [author, platforms] = await Promise.all([optional('/authors/' + encodeURIComponent(id)), request('/platforms')]);
  if (!author) return null;
  const platform = platforms.find((p) => p.id === author.platformId);
  return platform ? { ...toAuthor(author), platform: toPlatform(platform, author.databaseId) } : null;
}

// Sending a field marks it as manually edited, so keep untouched details
// out of a PATCH, including a URL synthesized from the platform template.
export function authorInput(form, before) {
  const body = {};
  for (const name of ['platformId', 'name', 'bio', 'handle', 'url']) {
    if (form[name] == null) continue;
    const value = name === 'bio' ? form[name] : form[name].trim();
    if (value !== (before?.[name] ?? '')) body[name] = value;
  }
  for (const name of ['banner', 'avatar', 'cover']) {
    const value = form[name];
    if (value === undefined || value === (before?.[name] ?? null)) continue;
    body[name === 'banner' ? 'header' : name] = value?.id ?? value?.replace(/^default:/, '') ?? '';
  }
  // Only the overflowing axis can move in a 16:10 crop.
  if (form.coverFocus) {
    const { x, y } = form.coverFocus;
    const crop = x === 0.5 ? y : x;
    if (crop !== (before?.crop ?? 0.5)) body.crop = crop;
  }
  return body;
}

export function toPostSummary(p) {
  return {
    ...p,
    cover: p.coverId ? { id: p.coverId, url: fileUrl(p.coverId) } : null,
    counts: { images: p.imageCount, videos: p.videoCount, audio: p.audioCount, files: p.attachmentCount },
  };
}
