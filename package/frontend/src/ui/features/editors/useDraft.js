// Posts that are being written. A draft is kept from its first change until it is saved or given up, so closing
// "Add post" or leaving a page half-edited loses nothing while the app is open.
import { useRef, useState } from 'react';
import { libraryActions, onDataEvent } from '../../../bridge/index.js';

const kept = new Map();           // key → draft
onDataEvent((topic) => { if (topic === 'reset' || topic === 'unauthorized') kept.clear(); });
let seq = 0;
window.addEventListener('beforeunload', (e) => { if (kept.size) e.preventDefault(); });

const FIELDS = ['title', 'subtitle', 'publishedAt', 'archivedAt', 'cover', 'body'];
export const isChanged = (draft) => FIELDS.some((k) => draft[k] !== draft.saved[k]);

// Keep replaced pictures alive too, since the editor can still undo a replacement.
export function releaseDraft(draft) {
  for (const url of draft.uploads) libraryActions.releaseImage(url);
  draft.uploads.clear();
}

/** What a draft is kept as: that of a post, or of a new one (no postId). */
export const draftKey = (authorId, postId = 'new') => `${authorId}/${postId}`;
/** Put drafts away, those of single posts or all of an author ('…/'): what they were for is deleted. → put them back */
export function putAway(keys) {
  const selected = new Set(keys);
  const had = [...kept].filter(([key]) => selected.has(key) || selected.has(key.slice(0, key.indexOf('/') + 1)));
  for (const [key] of had) kept.delete(key);
  const restore = (restored) => {
    for (const [key, draft] of had) {
      if (!restored || restored.has(key)) kept.set(key, draft);
      else releaseDraft(draft);
    }
    had.length = 0;
  };
  restore.discard = () => restore(new Set());
  return restore;
}

/**
 * draft: { id, saved, title, subtitle, publishedAt, archivedAt, cover, body } | null, where `saved` holds the same fields
 * as they were at the start. cover is undefined until it is changed: an upload replaces it, null removes it. body is
 * the text (see RichEditor).
 */
export function useDraft(key) {
  const [draft, setDraft] = useState(() => kept.get(key) ?? null);
  const latest = useRef(draft);
  const show = (next) => { latest.current = next; setDraft(next); };
  return {
    draft,
    /** Go on with the draft that was kept, or start one from what is there now. */
    begin: (now) => show(kept.get(key) ?? { ...now, saved: now, id: ++seq, uploads: new Set() }),
    change: (patch) => {
      const next = { ...latest.current, ...patch };
      if (isChanged(next)) kept.set(key, next); else kept.delete(key);
      show(next);
    },
    /** Nothing is left to keep: it was saved, or given up. It stays on screen until `begin` or `close`. */
    drop: () => kept.delete(key),
    close: () => show(null),
    /** Take back a draft that was given up. */
    restore: (given) => { kept.set(key, given); show(given); },
    isKept: () => kept.has(key),
  };
}
