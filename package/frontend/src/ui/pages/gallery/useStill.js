import { startTransition, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { mediaActions } from '../../../bridge/index.js';

const NONE = [];

/**
 * What hangs on the wall. The answer to a question is hung at once. What comes or goes after that, while posts are synced
 * or files indexed, would move everything about: for somebody in the midst of the wall it waits until they are back at its
 * start, or ask for it.
 * newest: what is found by now · question: what was asked for, as text · filesOf(found): what must be at hand to show it
 * → { found, arrived: ids of the new files that wait, take(then): hang them as well }
 */
export function useStill(newest, question, inMidst, filesOf) {
  const [hung, setHung] = useState({ question, found: newest });
  const other = hung.question !== question;
  if (other) setHung({ question, found: newest });
  const found = other ? newest : hung.found;
  const files = useRef(filesOf);
  files.current = filesOf;
  const take = useCallback(async (then, wanted = () => true) => {
    await mediaActions.load(files.current(newest)).catch(() => { /* they come in one by one then */ });
    if (wanted()) startTransition(() => { setHung({ question, found: newest }); then?.(); });
  }, [question, newest]);
  useEffect(() => {
    if (found === newest || inMidst) return undefined;
    let now = true;
    take(undefined, () => now);
    return () => { now = false; };
  }, [found, newest, inMidst, take]);
  const arrived = useMemo(() => {
    if (found === newest) return NONE;
    const there = new Set(found.ids);
    return newest.ids.filter((id) => !there.has(id));
  }, [found, newest]);
  return { found, arrived, take };
}

/** Whether somebody has scrolled past the first row. top: what stands before the wall */
export function useInMidst(top) {
  const [past, setPast] = useState(false);
  useEffect(() => {
    const look = () => setPast(top.current.getBoundingClientRect().top < -160);
    look();
    window.addEventListener('scroll', look, { passive: true });
    return () => window.removeEventListener('scroll', look);
  }, [top]);
  return past;
}
