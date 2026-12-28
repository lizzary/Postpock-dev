// File details used by the remaining favorites search.
import { getPlatforms } from './backend.js';
import { statusOfMedia } from './indexing.js';
import { mediaKindOf } from '../domain/media.js';

const lookOf = (L, a) => ({ id: a.id, name: a.name, avatar: a.avatar, platformId: a.platformId });
const previewOf = (f, kind) => (kind === 'image' ? f.url : f.poster ?? f.cover ?? null);
/** A file as it is shown; kind is null for one that is neither picture, video nor audio. */
export function fileView(L, f, platforms) {
  const kind = mediaKindOf(f.ext), post = L.postsById.get(f.postId), author = L.authorsById.get(post.authorId), p = platforms.get(post.platformId);
  const { picture, notes } = statusOfMedia(L, f, post);
  return {
    id: f.id, kind, name: f.name, ext: f.ext, size: f.size, url: f.url, preview: previewOf(f, kind), alt: f.alt ?? null,
    width: f.width ?? null, height: f.height ?? null, duration: f.duration ?? null,
    savedAt: post.archivedAt, index: picture, notes: f.notes ?? [], notesIndex: notes,
    post: { id: post.id, title: post.title }, author: lookOf(L, author), platform: { id: p.id, name: p.name, color: p.color, icon: p.icon },
  };
}
export const platformMap = () => new Map(getPlatforms().map((p) => [p.id, p]));
