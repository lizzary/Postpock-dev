// The versions there are of a post that was synced from a platform:
//
//   remote original   as the platform has it now
//   local original    as the platform had it when the post was last synced; it is kept unchanged
//   the post itself   as it is in the library, where somebody may have changed it since
//
// Whether there is an update is decided by the two originals alone: a post is 'synced' while they are the same, and
// 'updated' once they are not. One that differs from its local original was modified here. That has no part in the
// decision, it only divides both of these statuses further. When the remote original is gone from the platform there is nothing
// left to compare with: the post is 'only' here then, and stays as it is.

/** What a post and its original are compared by. The day it was saved and the notes on its files are no part of an original. */
const PARTS = {
  title: (p) => p.title,
  subtitle: (p) => p.subtitle,
  published: (p) => p.publishedAt,
  cover: (p) => p.coverFileId,
  body: (p) => JSON.stringify(p.blocks),
};
/** In what a post is not as it was synced any more: any of 'title' | 'subtitle' | 'published' | 'cover' | 'body'. */
export const changedParts = (post, original) => Object.keys(PARTS).filter((k) => PARTS[k](post) !== PARTS[k](original));
