// Paints the pictures of the statistics, the multimedia page, the favorites, the databases, the snapshots and the MCP keys away from the pages themselves: one job in, one picture out.
import { Painter, litCanvas } from '../starry/engine.js';
import { paintBookcase } from './bookcase.js';
import { SHELF, paintBooks, paintShelf } from './books.js';
import { paintField } from './crops.js';
import { paintDabs } from './dabs.js';
import { HOUSE, STAR, paintHome, paintLand, paintSky, paintStar, paintWind } from './night.js';
import { FRAME_ROOM, paintFrame, paintRoom } from './room.js';
import { STACK_RATIO, paintStack } from './stacks.js';
import { EDGE } from './strips.js';
import { paintStudy } from './study.js';
import { paintStudio, paintTurned } from './turned.js';

/** Every job has S, the pixels to a unit, and is laid out in units; what is not painted stays clear. */
function on(S, x, y, w, h, paint) {
  const P = new Painter(S, x, y, w, h);
  P.clear();
  paint(P);
  return litCanvas(P, { relief: 0.02 });
}
const JOBS = {
  sky: ({ S, w, h, ...sky }) => on(S, 0, 0, w, h, (P) => paintSky(P, { w, ...sky })),
  wind: ({ S, w, h, y, line }) => on(S, 0, y, w, h, (P) => paintWind(P, { w, line })),
  land: ({ S, w, h, y, ...land }) => on(S, 0, y, w, h, (P) => paintLand(P, { w, h: y + h, ...land })),
  /** All stars on one sheet: a column for each number of rings, a row for each variant. */
  stars: ({ S }) => {
    const size = STAR.size * S, sheet = new OffscreenCanvas(STAR.rings * size, STAR.variants * size), c = sheet.getContext('2d');
    for (let r = 0; r < STAR.rings; r++) for (let v = 0; v < STAR.variants; v++) {
      const star = paintStar(S, r, v);
      c.drawImage(star, (r + 0.5) * size - star.width / 2, (v + 0.5) * size - star.height / 2);
    }
    return sheet;
  },
  dabs: ({ S, colours }) => paintDabs(S, colours),
  houses: ({ S }) => {
    const sheet = new OffscreenCanvas(HOUSE.kinds * HOUSE.w * S, HOUSE.h * S), c = sheet.getContext('2d');
    for (let k = 0; k < HOUSE.kinds; k++) c.drawImage(paintHome(S, k), k * HOUSE.w * S, 0);
    return sheet;
  },
  field: ({ S, colours, dusk, ...field }) => on(S, -EDGE, -EDGE, field.w + 2 * EDGE, field.h + 2 * EDGE, (P) => paintField(P, field, colours, dusk)),
  stack: ({ S, w, room, ...stack }) => on(S, -room / 2, -w * STACK_RATIO - 6, room, w * STACK_RATIO + 6 + w * 0.12 + 4, (P) => paintStack(P, { w, ...stack })),
  /** All parts of a set side by side, see arrange. */
  books: paintBooks,
  shelf: ({ S, w, scale, ...shelf }) => on(S, 0, 0, w, SHELF * scale, (P) => paintShelf(P, { w, scale, ...shelf })),
  study: ({ S, w, h, ...study }) => on(S, 0, 0, w, h, (P) => paintStudy(P, { w, h, ...study })),
  studio: ({ S, w, h, bare }) => on(S, 0, 0, w, h, (P) => paintStudio(P, { w, h, bare })),
  turned: ({ S, w, h, ...turned }) => on(S, 0, 0, w, h, (P) => paintTurned(P, turned)),
  room: ({ S, w, h, ...room }) => on(S, 0, 0, w, h, (P) => paintRoom(P, { w, h, ...room })),
  bookcase: ({ S, w, h, ...bookcase }) => on(S, 0, 0, w, h, (P) => paintBookcase(P, { w, h, ...bookcase })),
  /** With room around it for its shadow and its cord. */
  frame: ({ S, w, h, b, ...frame }) => on(S, -b - FRAME_ROOM.side, -b - FRAME_ROOM.top, w + 2 * (b + FRAME_ROOM.side), h + 2 * b + FRAME_ROOM.top + FRAME_ROOM.bottom, (P) => paintFrame(P, { w, h, b, ...frame })),
};

self.onmessage = ({ data: { id, job } }) => {
  try {
    const bitmap = JOBS[job.type](job).transferToImageBitmap();
    self.postMessage({ id, bitmap }, [bitmap]);
  } catch (error) { self.postMessage({ id, error: String(error) }); }
};
