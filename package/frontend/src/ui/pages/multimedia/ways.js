// The ways into the multimedia page, and what it was set to where somebody left it.
import { libraryActions, onDataEvent } from '../../../bridge/index.js';
import { cameBack, navigate, paths } from '../../../app/router.jsx';
import { opened, scopeOf } from './plan.js';

const kept = new Map();          // address → what the page was set to there: back and forward find it again
let brought = null;              // what it is to start with, set by whoever leads there

onDataEvent((topic) => {
  if (topic === 'reset') { kept.clear(); brought = null; }
});

export function keep(address, state) {
  const previous = kept.get(address)?.like?.url;
  kept.set(address, state);
  if (previous && previous !== state.like?.url && ![...kept.values()].some((s) => s.like?.url === previous)) {
    libraryActions.releaseImage(previous);
  }
}
/** What the page is set to on arriving at an address. now: what it is set to so far, when it only goes on to another part */
export function arrive(part, now = null) {
  const start = opened(part), before = cameBack() && kept.get(paths.multimedia(part));
  if (before) return before;
  if (!now) return { ...start, ...brought };
  const { platforms, authors } = start;
  return { ...now, scope: scopeOf(part), platforms, authors, page: 1, unfolded: {} };
}
export const arrived = () => { brought = null; };

/** Look for pictures like this one ({ url, name }), in the whole library. */
export function showAlike({ url, name }) { brought = { like: { url, name } }; navigate(paths.multimedia(), { to: 'top' }); }
/** The files of an author, at this one. */
export function showInMultimedia(file) { brought = { at: file.id }; navigate(paths.multimedia({ authorId: file.author.id })); }
