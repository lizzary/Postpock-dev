// What is in the files of the library, for downloads and exports; the Go service reads it from the disk. The pictures of the
// sample library are drawings, and one video and one recording stand in for all others. In what is attached to its posts
// there is nothing apart from the text of documents.
import { indexKindOf } from '../domain/indexing.js';
import { hashString } from '../domain/random.js';
import { DOCUMENT_TEXT } from './content.js';

/** What is written in a document. The Go service reads it out of the file; here an upload brings it, the rest is made up. */
export function documentText(f, lang) {
  if (indexKindOf(f.ext) !== 'text') return '';
  if (f.url) return f.text ?? '';
  const bank = DOCUMENT_TEXT[lang], k = hashString(f.id);
  return [0, 1, 2].map((i) => bank[(k + i * 2) % bank.length]).join('\n');
}

const PICTURE = { jpg: 'image/jpeg', jpeg: 'image/jpeg', webp: 'image/webp' };
/** A drawing as the kind of picture its name says it is (a PNG, where the browser cannot write that kind). */
async function painted(url, ext) {
  const drawing = Object.assign(new Image(), { src: url });
  await drawing.decode();
  const canvas = new OffscreenCanvas(drawing.naturalWidth, drawing.naturalHeight);
  canvas.getContext('2d').drawImage(drawing, 0, 0);
  return canvas.convertToBlob({ type: PICTURE[ext] ?? 'image/png', quality: 0.9 });
}

/** A file as it is on the disk, as a Blob. lang: that of its post */
async function contentIn(lang, file) {
  if (!file.url) return new Blob([documentText(file, lang)]);
  return file.url.startsWith('data:image/svg') ? painted(file.url, file.ext) : (await fetch(file.url)).blob();
}
const langOf = (L, file) => L.postsById.get(file.postId).lang;
export const contentOf = (L, file) => contentIn(langOf(L, file), file);

/** A file as part of an archive (see zip.js), also when its post is deleted before it is packed. Files that show the same are only read once. */
export const entryOf = (L, file, path) => { const lang = langOf(L, file); return { path, key: `${file.url ?? file.id}.${file.ext}`, read: () => contentIn(lang, file) }; };
