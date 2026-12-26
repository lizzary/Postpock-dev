import { useCallback, useRef } from 'react';
import { usePostMedia } from '../../../bridge/index.js';
import { useOverlays } from '../../../app/shell.jsx';

/** The page behind comes along: where the lightbox is closed, its file is in view. */
function follow(id) {
  const el = document.querySelector(`main [data-media="${id}"]`), r = el?.getBoundingClientRect();
  if (r && (r.top < 80 || r.bottom > innerHeight)) el.scrollIntoView({ block: 'center' });
}

/** → view(file id, { time }): show a file of a post large, with everything else there is to see and hear in that post beside it. */
export function usePostLightbox(postId) {
  const { open } = useOverlays();
  const { data } = usePostMedia(postId);
  const list = useRef(data);
  list.current = data;
  return useCallback((id, { time = 0 } = {}) => {
    const at = list.current?.ids.indexOf(id) ?? -1;
    open('lightbox', { ...(at < 0 ? { ids: [id], starts: [0], at: 0 } : { ids: list.current.ids, starts: list.current.starts, at }), time, onMove: follow });
  }, [open]);
}
