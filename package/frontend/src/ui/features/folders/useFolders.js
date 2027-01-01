import { useEffect, useRef, useState } from 'react';
import { folderActions } from '../../../bridge/index.js';

/**
 * Going through the folders of the computer PostPock runs on, from the start again each time it is opened.
 * accept: the extensions of files that are listed as well · models: say how many index models are in each folder · start(places): paths to begin at; the first one that is there is opened
 * → places: { places, drives } · dir: { path, parent, entries, files, models } · busy · missing: there is no such folder; dismiss() stops saying so
 *   visit(path) → the folder, null if there is none, undefined if somewhere else was gone to meanwhile · create(name) → the path of a new folder in this one, or null
 */
export function useFolders(open, { accept, models, start }) {
  const [places, setPlaces] = useState(null);
  const [dir, setDir] = useState(null);
  const [busy, setBusy] = useState(false);
  const [missing, setMissing] = useState(false);
  const turn = useRef(0);

  const visit = async (path) => {
    const own = ++turn.current;
    setBusy(true);
    const found = await folderActions.list(path, { accept, models });
    if (own !== turn.current) return undefined;
    setBusy(false);
    setMissing(!found.ok);
    if (!found.ok) return null;
    setDir(found);
    return found;
  };
  const create = async (name) => {
    const own = ++turn.current;
    setBusy(true);
    const made = await folderActions.create(dir.path, name);
    if (own !== turn.current) return null;
    setBusy(false);
    return made.ok ? made.path : null;
  };
  useEffect(() => {
    if (!open) return undefined;
    const own = ++turn.current;
    setPlaces(null); setDir(null); setMissing(false); setBusy(false);
    (async () => {
      const found = await folderActions.roots().catch(() => null);
      if (own !== turn.current) return;
      setPlaces(found);
      for (const path of [...start(found), found?.drives[0]?.path, found?.places[0]?.path]) if (path && await visit(path) !== null) return;
      setMissing(true);
    })();
    return () => { turn.current++; };
  }, [open]); // eslint-disable-line react-hooks/exhaustive-deps

  return { places, dir, busy, missing, dismiss: () => setMissing(false), visit, create };
}
