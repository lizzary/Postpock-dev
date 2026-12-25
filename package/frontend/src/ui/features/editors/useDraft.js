// Posts that are being written. A draft is kept from its first change until it is saved or given up, so closing
// "Add post" or leaving a page half-edited loses nothing while the app is open.
import { useRef, useState } from 'react';

const kept = new Map();           // key → draft
let seq = 0;
window.addEventListener('beforeunload', (e) => { if (kept.size) e.preventDefault(); });

const FIELDS = ['title', 'subtitle', 'publishedAt', 'archivedAt', 'cover', 'body'];
export const isChanged = (draft) => FIELDS.some((k) => draft[k] !== draft.saved[k]);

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
    begin: (now) => show(kept.get(key) ?? { ...now, saved: now, id: ++seq }),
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
