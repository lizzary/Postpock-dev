// Files: how their types look wherever they are listed, and asking for local ones.
import { libraryActions } from '../../bridge/index.js';

/** The icon of each kind of file (see FILE_KINDS). */
export const FILE_ICON = { image: 'image', video: 'video', audio: 'audio', project: 'brush', document: 'file', archive: 'archive', other: 'file' };
const TINT = { zip: '#c99a4a', rar: '#c99a4a', '7z': '#c99a4a', psd: '#4f7fbf', clip: '#5f9a78', pdf: '#c46a5e', mp4: '#8a6fc0', mp3: '#c0708f' };
/** The colour a file is marked with, by its extension. */
export const tintOf = (ext) => TINT[ext] ?? '#8a8f99';

const ACCEPT = { image: 'image/*', video: 'video/*', audio: 'audio/*' };

let asking = null;      // referenced while the dialog is open, or the browser may drop it
/** Ask for files. kind: 'image' | 'video' | 'audio' | 'file'. Resolves with none when the dialog is dismissed. */
export const chooseFiles = (kind, { multiple } = {}) => new Promise((resolve) => {
  asking = Object.assign(document.createElement('input'), { type: 'file', accept: ACCEPT[kind] ?? '', multiple: !!multiple });
  asking.addEventListener('change', (e) => resolve([...e.target.files]));
  asking.addEventListener('cancel', () => resolve([]));
  asking.click();
});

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
