// Files: how their types look wherever they are listed, and asking for local ones.
import { kindOfExt, libraryActions, mediaActions } from '../../bridge/index.js';

/** The icon of each kind of file (see FILE_KINDS). */
export const FILE_ICON = { image: 'image', video: 'video', audio: 'audio', project: 'brush', document: 'file', archive: 'archive', other: 'file' };
/** The colour a file is marked with: that of its kind. */
export const tintOf = (ext) => `var(--kind-${kindOfExt(ext)})`;

const ACCEPT = { image: 'image/*', video: 'video/*', audio: 'audio/*' };

let asking = null;      // referenced while the dialog is open, or the browser may drop it
/** Ask for files. kind: 'image' | 'video' | 'audio' | 'file'. Resolves with none when the dialog is dismissed. */
export const chooseFiles = (kind, { multiple } = {}) => new Promise((resolve) => {
  asking = Object.assign(document.createElement('input'), { type: 'file', accept: ACCEPT[kind] ?? '', multiple: !!multiple });
  asking.addEventListener('change', (e) => resolve([...e.target.files]));
  asking.addEventListener('cancel', () => resolve([]));
  asking.click();
});

/** Hand media files to the browser to save: one as it is, several as an archive. → did it work */
export async function download(ids) {
  const got = await mediaActions.download(ids).catch(() => null);
  if (!got) return false;
  Object.assign(document.createElement('a'), { href: got.url, download: got.name }).click();
  if (got.temporary) setTimeout(() => URL.revokeObjectURL(got.url), 60_000);
  return true;
}

/**
 * Bring a local file into the library: { kind, file }. A picture the browser cannot show (a PSD, say) is kept as a
 * plain file, whatever it was asked for as.
 */
export async function bringIn(file, kind = Object.keys(ACCEPT).find((k) => file.type.startsWith(`${k}/`)) ?? 'file') {
  if (kind === 'image') {
    const image = await libraryActions.importImage(file);
    if (image.width) return { kind, file: image };
    kind = 'file';
  }
  return { kind, file: await libraryActions.importFile(file) };
}
