import { events } from './events.js';
import { request, upload } from './http.js';

// /uploads returns a token, not a readable media address. Keep local previews only
// while the editor owns them. Documents and requests refer to tokens, never URLs.
const previews = new Map();
export const uploadId = (url) => previews.get(url)?.id;
const send = (file, onProgress, signal) => upload(`/uploads?name=${encodeURIComponent(file.name)}`, file, onProgress, signal);

export async function importFile(file, onProgress, signal) {
  const result = await send(file, onProgress, signal);
  const url = URL.createObjectURL(file);
  const dot = result.name.lastIndexOf('.');
  const name = dot > 0 ? result.name.slice(0, dot) : result.name;
  const ext = dot > 0 ? result.name.slice(dot + 1).toLowerCase() : '';
  previews.set(url, { id: result.id, file });
  return { ...result, url, name, ext, duration: result.durationMs / 1000 || 0 };
}
export const importImage = importFile;

export function releaseImage(url, consumed = false) {
  const entry = previews.get(url);
  if (!entry) return;
  previews.delete(url);
  URL.revokeObjectURL(url);
  if (!consumed && entry.id) {
    request(`/uploads/${entry.id}`, { method: 'DELETE', quiet: true }).catch(() => {});
  }
}

events.subscribe((topic) => {
  if (topic === 'reset' || topic === 'unauthorized') {
    for (const url of previews.keys()) releaseImage(url, true);
  }
});

// An edit may lose a revision race after the server accepted its uploads.
// Reuse the source file on a deliberate retry, without modifying editor history.
export async function prepareFiles(links, onProgress) {
  const used = new Set();
  for (const { block, key, url } of links) {
    const entry = previews.get(url);
    if (!entry) continue;
    if (!entry.id) entry.id = (await send(entry.file, onProgress)).id;
    block[key] = entry.id;
    used.add(entry);
  }
  return () => { for (const entry of used) entry.id = null; };
}
