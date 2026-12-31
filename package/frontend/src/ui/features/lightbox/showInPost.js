// The way to one file of a post from anywhere, such as from what a search has found: the post is opened, and the file is
// shown large over it.
import { useEffect, useRef } from 'react';
import { onDataEvent } from '../../../bridge/index.js';
import { currentRoute, navigate, paths } from '../../../app/router.jsx';

let brought = null;              // { postId, id, moment, noted }: what somebody is on the way to
const open = new Set();          // the pages of posts that are there already

const forget = () => { brought = null; };
onDataEvent((topic) => { if (topic === 'reset') forget(); });
// gone somewhere else before the post was there
window.addEventListener('hashchange', () => { if (brought && currentRoute().id !== brought.postId) forget(); });

/** moment: where to begin in a video or a recording, { at, frame } · noted: it is about a note on the file */
export function showInPost(postId, id, { moment = null, noted = false } = {}) {
  brought = { postId, id, moment, noted };
  if (currentRoute().name === 'post' && currentRoute().id === postId) for (const show of open) show(); else navigate(paths.post(postId));
}

/** For the page of a post: show what somebody came to it for. view: see usePostLightbox */
export function useBrought(postId, view) {
  const latest = useRef(view);
  latest.current = view;
  useEffect(() => {
    const show = () => {
      if (brought?.postId !== postId) return;
      const { id, moment, noted } = brought;
      forget();
      latest.current(id, { moment, noted });
    };
    show();
    open.add(show);
    return () => { open.delete(show); };
  }, [postId]);
}
