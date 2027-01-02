import { events } from './events.js';
import { previewUrl } from './files.js';

// The service does not say how large a cover is, and the page has to know its proportions before it can be laid out. The small
// preview has the same ones. It is made when a post is saved, and the browser keeps it, so this is done once for every cover.
const PATIENCE = 1500;           // ms that a page waits for them at most
const known = new Map();         // address of a cover → width / height
events.subscribe((topic) => { if (topic === 'reset') known.clear(); });

const measure = (url) => new Promise((resolve) => {
  const img = new Image();
  img.onload = () => {
    if (img.naturalHeight) known.set(url, img.naturalWidth / img.naturalHeight);
    resolve();
  };
  img.onerror = resolve;
  img.src = previewUrl(url, 400);
});

/** Proportions of covers: (address) => width / height, undefined for one that could not be read in time. */
export async function proportionsOf(urls) {
  const missing = [...new Set(urls)].filter((url) => !known.has(url));
  if (missing.length) await Promise.race([Promise.all(missing.map(measure)), new Promise((resolve) => { setTimeout(resolve, PATIENCE); })]);
  return (url) => known.get(url);
}
