import { useCallback, useEffect, useRef } from 'react';
import { usePostMedia } from '../../../bridge/index.js';
import { useOverlays } from '../../../app/shell.jsx';

/** The page behind comes along: where the lightbox is closed, its file is in view. */
function follow(id) {
  const el = document.querySelector(`main [data-media="${id}"]`), r = el?.getBoundingClientRect();
  if (r && (r.top < 80 || r.bottom > innerHeight)) el.scrollIntoView({ block: 'center' });
}

/** → view(file id, { time, moment, noted }): show a file of a post large, with everything else there is to see and hear in that post beside it. See Lightbox */
export function usePostLightbox(postId) {
  const { open } = useOverlays();
  const { data, settled, error } = usePostMedia(postId);
  const pending = useRef(null);
  const view = useCallback((id, { time = 0, moment = null, noted = false } = {}) => {
    // The reader can tap the first picture before its siblings have arrived.
    if (!settled && !error) { pending.current = { postId, id, time, moment, noted }; return; }
    const at = settled ? data.ids.indexOf(id) : -1;
    open('lightbox', { ...(at < 0 ? { ids: [id], starts: [0], at: 0 } : { ids: data.ids, starts: data.starts, at }), time, moments: moment ? { [id]: moment } : undefined, noted, onMove: follow });
  }, [open, postId, data, settled, error]);
  useEffect(() => {
    const next = pending.current;
    if (next && (settled || error)) {
      pending.current = null;
      if (next.postId === postId) view(next.id, next);
    }
  }, [postId, view, settled, error]);
  return view;
}
