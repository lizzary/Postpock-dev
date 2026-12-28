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
