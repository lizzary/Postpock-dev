import { useEffect, useState } from 'react';
import { libraryActions } from '../../../bridge/index.js';
import { chooseFiles } from '../../lib/files.js';

const holdsFiles = (e) => [...(e.dataTransfer?.types ?? [])].includes('Files');

/**
 * The picture a search starts from: chosen, dropped on the window, or pasted. Without a working model (allowed) it is
 * turned away on the spot, before anything is opened or read: onRefused(). onBad(): the file is not a picture.
 * → { picture: { url, name } | null, over (a file is held over the window), choose, clear, paste, dropping }
 */
export function usePicture({ allowed, onBrought, onRefused, onBad }) {
  const [picture, setPicture] = useState(null);
  const [over, setOver] = useState(false);
  useEffect(() => () => { if (picture) libraryActions.releaseImage(picture.url); }, [picture]);

  const admit = () => { if (!allowed) onRefused(); return allowed; };
  const bring = async (file) => {
    if (!file || !admit()) return;
    const image = await libraryActions.importImage(file);
    if (!image.width) { libraryActions.releaseImage(image.url); onBad(); return; }
    setPicture({ url: image.url, name: file.name });
    onBrought();
  };
  return {
    picture: allowed ? picture : null,
    over,
    choose: async () => { if (admit()) bring((await chooseFiles('image'))[0]); },
    clear: () => { setPicture(null); setOver(false); },
    paste: (e) => { const file = [...e.clipboardData.files].find((f) => f.type.startsWith('image/')); if (file) { e.preventDefault(); bring(file); } },
    dropping: {
      onDragOver: (e) => { if (!holdsFiles(e)) return; e.preventDefault(); e.dataTransfer.dropEffect = allowed ? 'copy' : 'none'; setOver(true); },
      onDragLeave: (e) => { if (!e.currentTarget.contains(e.relatedTarget)) setOver(false); },
      onDrop: (e) => { if (!holdsFiles(e)) return; e.preventDefault(); setOver(false); bring(e.dataTransfer.files[0]); },
    },
  };
}
