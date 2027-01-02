// Where the statistics, the multimedia page, the favorites, the databases and the MCP keys have their pictures painted. Jobs wait in line for one of two workers; finished pictures are
// kept for a while, so that a view that comes back is there at once.

const HANDS = Math.min(2, Math.max(1, (navigator.hardwareConcurrency ?? 2) - 1));
const REST = 30_000;               // ms without work after which the workers go
const ROOM = 20e6;                 // pixels of pictures that are kept without being on show

let workers = [], resting = 0, count = 0, closed = false;
const line = [];                   // jobs that wait: { id, job, rank, done, failed }

function hire() {
  const worker = new Worker(new URL('./land.worker.js', import.meta.url), { type: 'module' });
  const hand = { worker, task: null };
  worker.onmessage = ({ data }) => {
    const { task } = hand;
    hand.task = null;
    if (data.error) task.failed(new Error(data.error)); else task.done(data.bitmap);
    next();
  };
  // a browser that cannot run it: the page keeps the plain colours it starts with
  worker.onerror = () => { closed = true; hand.task?.failed(new Error('no painter')); for (const task of line.splice(0)) task.failed(new Error('no painter')); };
  workers.push(hand);
  return hand;
}
function next() {
  clearTimeout(resting);
  while (line.length) {
    const hand = workers.find((x) => !x.task) ?? (workers.length < HANDS ? hire() : null);
    if (!hand) return;
    hand.task = line.shift();
    hand.worker.postMessage({ id: hand.task.id, job: hand.task.job });
  }
  if (workers.every((x) => !x.task)) resting = setTimeout(() => { for (const { worker } of workers) worker.terminate(); workers = []; }, REST);
}

// ------------------------------------------------------------------ finished pictures
const shelf = new Map();           // key → { picture (ImageBitmap) or promise, holders }, the last used at the end
const area = (x) => (x.picture ? x.picture.width * x.picture.height : 0);
function tidy() {
  let over = [...shelf.values()].reduce((sum, x) => sum + (x.holders ? 0 : area(x)), 0) - ROOM;
  for (const [key, x] of shelf) {
    if (over <= 0) return;
    if (x.holders || !x.picture) continue;
    over -= area(x);
    x.picture.close();
    shelf.delete(key);
  }
}

/**
 * A picture for as long as it is needed: { get picture (null until it is painted), ready (a promise), release() }.
 * The same key gives the same picture. rank: what is needed first (the lowest)
 */
export function order(key, job, rank = 1) {
  let entry = shelf.get(key);
  if (!entry) {
    entry = { picture: null, holders: 0, ready: null, task: null };
    entry.ready = closed ? Promise.reject(new Error('no painter')) : new Promise((done, failed) => {
      entry.task = { id: ++count, job, rank, done, failed };
      const at = line.findIndex((x) => x.rank > rank);
      line.splice(at < 0 ? line.length : at, 0, entry.task);
      queueMicrotask(next);
    }).then((picture) => { entry.picture = picture; entry.task = null; tidy(); });
    entry.ready.catch(() => { shelf.delete(key); });
  } else shelf.delete(key);
  shelf.set(key, entry);
  entry.holders++;
  let held = true;
  return {
    get picture() { return entry.picture; },
    ready: entry.ready,
    release() {
      if (!held) return;
      held = false;
      entry.holders--;
      const waiting = entry.holders ? -1 : line.indexOf(entry.task);
      if (waiting >= 0) { line.splice(waiting, 1); shelf.delete(key); } else tidy();    // nobody waits for it any more
    },
  };
}

/** Pixels to a unit that suit this screen. */
export const density = () => Math.min(2, Math.max(1, window.devicePixelRatio || 1));
