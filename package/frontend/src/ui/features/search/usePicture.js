import { useEffect, useRef, useState } from 'react';
import { libraryActions } from '../../../bridge/index.js';
import { chooseFiles } from '../../lib/files.js';

const holdsFiles = (e) => [...(e.dataTransfer?.types ?? [])].includes('Files');

/**
 * Takes in a picture to search with: chosen, dropped on the window, or pasted. Without a working model (allowed) it is
 * turned away on the spot, before anything is opened or read: onRefused(). onBad(): the file is not a picture.
 * onPicture({ url, name }): from then on it is the caller's, who releases it when it is not needed any more.
 * → { over (a file is held over the window), choose, paste, dropping, settle (nothing is held over it any more) }
 */
export function usePictureIntake({ allowed, onPicture, onRefused, onBad }) {
  const [over, setOver] = useState(false);
  const current = useRef(null);
  useEffect(() => () => current.current?.abort(), [allowed]);
  const admit = () => { if (!allowed) onRefused(); return allowed; };
  const bring = async (file) => {
    if (!file || !admit()) return;
    current.current?.abort();
    const job = new AbortController();
    current.current = job;
    const image = await libraryActions.importImage(file, undefined, job.signal).catch(() => null);
    if (!image) return;
    if (job.signal.aborted || image.kind !== 'image') {
      libraryActions.releaseImage(image.url);
      if (!job.signal.aborted) onBad();
      return;
    }
    onPicture({ url: image.url, name: file.name });
  };
  return {
    over,
    settle: () => { current.current?.abort(); setOver(false); },
    choose: async () => { if (admit()) bring((await chooseFiles('image'))[0]); },
    paste: (e) => { const file = [...e.clipboardData.files].find((f) => f.type.startsWith('image/')); if (file) { e.preventDefault(); bring(file); } },
    dropping: {
      onDragOver: (e) => { if (!holdsFiles(e)) return; e.preventDefault(); e.dataTransfer.dropEffect = allowed ? 'copy' : 'none'; setOver(true); },
      onDragLeave: (e) => { if (!e.currentTarget.contains(e.relatedTarget)) setOver(false); },
      onDrop: (e) => { if (!holdsFiles(e)) return; e.preventDefault(); setOver(false); bring(e.dataTransfer.files[0]); },
    },
  };
}

/** The same with one picture at a time, kept here until it is replaced or cleared: { picture: { url, name } | null, clear, … } */
export function usePicture({ allowed, onBrought, ...rest }) {
  const [picture, setPicture] = useState(null);
  useEffect(() => () => { if (picture) libraryActions.releaseImage(picture.url); }, [picture]);
  const intake = usePictureIntake({ allowed, onPicture: (next) => { setPicture(next); onBrought(); }, ...rest });
  return { ...intake, picture: allowed ? picture : null, clear: () => { setPicture(null); intake.settle(); } };
}
