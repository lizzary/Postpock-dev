import { fileUrl, previewUrl } from './files.js';
import { plainText } from '../domain/content.js';

// Resolved links are presentation data. An edit to surrounding text must not
// replace a connector's original platform URL with the currently linked post.
function displayBody(body, files, links) {
  let index = 0;
  const displayLink = (link) => {
    const resolved = links[index++];
    const target = resolved?.postId ?? link.postId;
    return { postId: target, href: target ? undefined : link.url, missing: resolved?.kind === 'missing', resolved };
  };
  function display(b) {
    const { type } = b;
    switch (type) {
      case 'heading':
      case 'paragraph': return { type, level: b.level, children: (b.runs ?? []).map(({ link, ...run }) => {
        if (!link) return run;
        const { postId, href, missing } = displayLink(link);
        return { ...run, postId, href, missing, source: link };
      }) };
      case 'quote': return { type, blocks: b.children.map(display) };
      case 'orderedList':
      case 'unorderedList': {
        const items = [];
        for (const child of b.children.map(display)) {
          if (child.type === 'list' && items.length) items.at(-1).push(child);
          else items.push([child]);
        }
        return { type: 'list', ordered: type === 'orderedList', start: 1, items };
      }
      case 'code': return { type, text: b.text ?? '' };
      case 'divider': return { type };
      case 'linkCard': {
        const { postId, href, missing, resolved } = displayLink(b.link);
        return {
          type, postId, href, missing, source: b.link, imageId: b.fileId,
          title: resolved?.title ?? b.title ?? '', description: resolved?.description ?? b.description ?? '',
          image: fileUrl(postId ? resolved?.coverId : b.fileId),
          original: postId && b.link.url ? { title: b.title, description: b.description } : null,
        };
      }
      default: {
        const file = files.get(b.fileId);
        if (b.posterId) file.poster = fileUrl(b.posterId);
        return { type, file, title: b.title, caption: b.description, posterId: b.posterId };
      }
    }
  }
  return body.map(display);
}

export function presentPost(raw, author, newer, older) {
  const files = new Map();
  const counts = { images: 0, videos: 0, audio: 0, files: 0 };
  const roles = { image: 'images', video: 'videos', audio: 'audio', attachment: 'files' };
  let size = 0;
  for (const file of raw.files) {
    const url = fileUrl(file.id);
    files.set(file.id, {
      ...file, url, ext: file.extension, duration: (file.durationMs ?? 0) / 1000,
      poster: file.kind === 'video' ? previewUrl(url, 800) : undefined,
    });
    if (roles[file.role]) counts[roles[file.role]]++;
    if (roles[file.role] || file.role === 'cover') size += file.size;
  }
  const blocks = displayBody(raw.body, files, raw.links);
  return {
    id: raw.id, title: raw.title, subtitle: raw.subtitle, revision: raw.revision, hidden: raw.hidden,
    publishedAt: raw.publishedAt, archivedAt: raw.archivedAt, lang: raw.language,
    authorId: raw.authorId, platformId: author.platformId, platform: author.platform, author,
    blocks, cover: files.get(raw.coverId) ?? null, counts, size, newer, older,
    summary: raw.subtitle || plainText(blocks).slice(0, 140),
  };
}

function encodeLink({ source, postId, href }) {
  if (source) return source;
  if (postId) return { postId };
  if (href) return { url: href };
}

/** Convert the editor's blocks to the strict Go content.Body wire format.
 * Local preview addresses stay in a separate list until upload IDs are bound. */
export function postInput(input) {
  const uploads = [];
  function encode(b) {
    const { type } = b;
    switch (type) {
      case 'heading':
      case 'paragraph': return { type, level: b.level, runs: b.children.map(({ text, bold, italic, underline, strike, code, size, ...link }) =>
        ({ text, bold, italic, underline, strike, code, size, link: encodeLink(link) })) };
      case 'quote': return { type, children: b.blocks.map(encode) };
      case 'list': return { type: b.ordered ? 'orderedList' : 'unorderedList', children: b.items.flat().map(encode) };
      case 'code': return { type, text: b.text };
      case 'divider': return { type };
      case 'linkCard': {
        const link = encodeLink(b);
        if (link.postId) return { type, link };
        const { title, description } = b.original ?? b;
        const block = { type, link, title, description, fileId: b.imageId ?? undefined };
        if (b.image) uploads.push({ block, key: 'fileId', url: b.image });
        return block;
      }
      default: {
        const block = { type, fileId: b.fileId, posterId: b.posterId, title: b.title, description: b.caption || undefined };
        if (b.url) uploads.push({ block, key: 'fileId', url: b.url });
        return block;
      }
    }
  }
  const { revision, title, subtitle, publishedAt, archivedAt, cover, blocks } = input;
  const data = { revision, title, subtitle, publishedAt, archivedAt };
  if (publishedAt && !/(Z|[+-]\d\d:\d\d)$/.test(publishedAt)) data.publishedAt = new Date(publishedAt).toISOString();
  if (blocks) data.body = blocks.map(encode);
  if (cover !== undefined) {
    data.coverId = cover?.id ?? '';
    if (cover?.url) uploads.push({ block: data, key: 'coverId', url: cover.url });
  }
  return { data, uploads };
}
