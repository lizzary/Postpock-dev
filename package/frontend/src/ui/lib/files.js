// Files: how their types look wherever they are listed, asking for local ones, and handing those of the library to the browser.
import { exportActions, kindOfExt, libraryActions, mediaActions } from '../../bridge/index.js';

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

/** Have the browser save what can be fetched at an address. */
function save({ url, name, temporary }) {
  Object.assign(document.createElement('a'), { href: url, download: name }).click();
  if (temporary) setTimeout(() => URL.revokeObjectURL(url), 60_000);
}
/** Hand files of the library to the browser to save: one as it is, several as an archive. → did it work */
export async function download(ids) {
  const got = await mediaActions.download(ids).catch(() => null);
  if (got) save(got);
  return !!got;
}
/** The same for the archive of an export, as soon as it is packed. → did it work; an export that was canceled is no failure */
export async function downloadExport(taskId) {
  try { const got = await exportActions.archive(taskId); if (got) save(got); return true; } catch { return false; }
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
