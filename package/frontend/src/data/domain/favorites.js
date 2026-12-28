// Favorites: whole posts, and single files out of posts. Each is known by the id of the post or the file it stands for.
//
//   { id, type: 'post' | 'file', addedAt, publishedAt, author, platform, post: { id, title } }
//   of a post   title, subtitle, cover, counts, size (of everything in it)
//   of a file   what is known about media files (see api.media.items); kind is null for one that is neither picture, video nor audio

/** What there is to choose from: whole posts, the kinds of media, and every other file. */
export const FAVORITE_KINDS = ['post', 'image', 'video', 'audio', 'file'];
export const favoriteKind = (x) => (x.type === 'post' ? 'post' : x.kind ?? 'file');

/** What a favorite is called: what can be looked at or listened to goes by the title of its post, any other file by its own name. */
export const nameOf = (x) => (x.type === 'post' ? x.title : x.kind ? x.post.title : `${x.name}.${x.ext}`);
