import { events } from './events.js';
import { request, upload } from './http.js';
import { within } from './databases.js';

// The server serves previews. Retain the original File only for resubmission
// if a staged edit loses a revision race.
const previews = new Map();
export const uploadId = (url) => previews.get(url)?.id;
const send = (file, onProgress, signal, databaseId) => upload(within(`/uploads?name=${encodeURIComponent(file.name)}`, databaseId), file, onProgress, signal);
const discard = (id) => request(`/uploads/${id}`, { method: 'DELETE', quiet: true }).catch(() => {});

/** databaseId: the database it is going to be saved in. An upload can only be used there; without it that is the primary one. */
export async function importFile(file, onProgress, signal, databaseId) {
  const result = await send(file, onProgress, signal, databaseId);
  const url = `/api/uploads/${encodeURIComponent(result.id)}/preview`;
  const dot = result.name.lastIndexOf('.');
  const name = dot > 0 ? result.name.slice(0, dot) : result.name;
  const ext = dot > 0 ? result.name.slice(dot + 1).toLowerCase() : '';
  previews.set(url, { id: result.id, file, databaseId });
  return { ...result, url, name, ext, duration: result.durationMs / 1000 || 0 };
}
export const importImage = importFile;

export function releaseImage(url, consumed = false) {
  const entry = previews.get(url);
  if (!entry) return;
  previews.delete(url);
  if (!consumed && entry.id) discard(entry.id);
}

/** The database may be chosen after the pictures were: those that are elsewhere are sent there. → what they are called now */
export async function moveUploads(images, databaseId) {
  return Promise.all(images.map(async (image) => {
    const entry = previews.get(image?.url);
    if (!entry || entry.databaseId === databaseId) return image;
    const { id } = await send(entry.file, undefined, undefined, databaseId);
    if (entry.id) discard(entry.id);
    Object.assign(entry, { id, databaseId });
    return { ...image, id };
  }));
}

events.subscribe((topic) => {
  if (topic === 'reset' || topic === 'unauthorized') {
    previews.clear();
  }
});

// An edit may lose a revision race after the server accepted its uploads.
// Reuse the source file on a deliberate retry, without modifying editor history.
export async function prepareFiles(links, onProgress) {
  const used = new Set();
  for (const { block, key, url } of links) {
    const entry = previews.get(url);
    if (!entry) continue;
    if (!entry.id) entry.id = (await send(entry.file, onProgress, undefined, entry.databaseId)).id;
    block[key] = entry.id;
    used.add(entry);
  }
  return () => { for (const entry of used) entry.id = null; };
}
