import { emit, events, store } from './events.js';
import { request } from './http.js';
import { within } from './libraries.js';

const list = store([]);
const signInStatus = {
  preparing: 'preparing', waiting: 'awaiting', closing: 'verifying',
  blocked: 'blocked', account: 'verifying', authors: 'verifying',
};
const rechecking = new Set();
let platforms = [], states = [], revision = 0;
/** Every library signs in to a platform for itself. */
const keyOf = ({ databaseId, platformId }) => (databaseId ?? '') + '/' + platformId;

// state belongs to the saved session. Only the connection controls use the
// temporary status, and refreshing the author list never opens a sign-in form.
function forPanel(row, previous) {
  const { platformId, databaseId, state, account, authorCount, progress, error } = row, key = keyOf(row);
  const step = progress?.kind === 'signIn' ? progress.stage : null;
  const status = signInStatus[step] ?? state;
  if (step !== 'blocked') rechecking.delete(key);
  return {
    ...platforms.find((p) => p.id === platformId), key, platformId, databaseId, status, state, error, step, progress,
    accountId: account?.id, account: account?.name || account?.handle || account?.id, authors: authorCount,
    found: progress?.authors ?? 0, closed: step === 'waiting' && progress.windowClosed,
    // A replacement window has a fresh deadline even if no stage change was observed.
    opened: step === 'waiting' ? progress.expiresAt : previous?.opened,
    again: rechecking.has(key),
    driver: step === 'preparing' && (progress.downloaded || progress.totalBytes)
      ? { done: progress.downloaded, total: progress.totalBytes } : null,
  };
}

function show() {
  const before = list.getSnapshot();
  const next = states.map((row) => forPanel(row, before.find((c) => c.key === keyOf(row))));
  list.set(next);
  // Bytes and counts can arrive several times a second. Only invalidate
  // queries when their connection or account list may actually have changed.
  if (before.length !== next.length || next.some((c, i) => {
    const old = before[i];
    return c.key !== old.key || c.state !== old.state || c.status !== old.status ||
      c.accountId !== old.accountId || c.authors !== old.authors || c.error !== old.error ||
      c.progress?.kind !== old.progress?.kind;
  })) emit('connectionChange');
}

export async function readConnections() {
  const at = revision;
  const [rows, snapshot] = await Promise.all([request('/platforms'), request('/connections')]);
  platforms = rows;
  if (revision === at) states = snapshot;
  show();
}

events.subscribe((topic, data) => {
  if (topic === 'reset') { revision++; rechecking.clear(); platforms = []; states = []; list.set([]); }
  if (topic === 'connections') { revision++; states = data; show(); }
  if (topic === 'refresh' || (topic === 'library' && !data?.postIds?.length)) {
    request('/platforms', { quiet: true }).then((rows) => { platforms = rows; show(); }, () => {});
  }
});

const change = (c, action, method) => request(within('/connections/' + encodeURIComponent(c.platformId) + action, c.databaseId), { method }).catch(() => null);
// c: one of the list, or { platformId, databaseId }
export const connections = {
  ...list,
  startLogin: (c) => change(c, '/sign-in', 'POST'),
  async confirmLogin(c) {
    const key = keyOf(c);
    // A second blocked event after confirmation means the window is still open.
    if (list.getSnapshot().some((x) => x.key === key && x.step === 'blocked')) rechecking.add(key);
    const accepted = await change(c, '/sign-in/continue', 'POST');
    if (!accepted) rechecking.delete(key);
    return accepted;
  },
  cancelLogin: (c) => change(c, '/sign-in', 'DELETE'),
  disconnect: (c) => change(c, '', 'DELETE'),
};

const TELLING = ['expired', 'connected'];
/** How a platform is connected in one library, or in all that are open: there an account that has expired is what matters most. */
export function connectionState(platformId, databaseId) {
  const found = list.getSnapshot().filter((c) => c.platformId === platformId && (!databaseId || c.databaseId === databaseId)).map((c) => c.state);
  return TELLING.find((state) => found.includes(state)) ?? found[0];
}
