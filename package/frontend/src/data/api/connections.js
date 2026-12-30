import { emit, events, store } from './events.js';
import { request } from './http.js';

const list = store([]);
const signInStatus = {
  preparing: 'preparing', waiting: 'awaiting', closing: 'verifying',
  blocked: 'blocked', account: 'verifying', authors: 'verifying',
};
const rechecking = new Set();
let platforms = [], states = [], revision = 0;

// state belongs to the saved session. Only the connection controls use the
// temporary status, and refreshing the author list never opens a sign-in form.
function forPanel({ platformId, state, account, authorCount, progress, error }, previous) {
  const step = progress?.kind === 'signIn' ? progress.stage : null;
  const status = signInStatus[step] ?? state;
  if (step !== 'blocked') rechecking.delete(platformId);
  return {
    ...platforms.find((p) => p.id === platformId), platformId, status, state, error, step, progress,
    accountId: account?.id, account: account?.name || account?.handle || account?.id, authors: authorCount,
    found: progress?.authors ?? 0, closed: step === 'waiting' && progress.windowClosed,
    // A replacement window has a fresh deadline even if no stage change was observed.
    opened: step === 'waiting' ? progress.expiresAt : previous?.opened,
    again: rechecking.has(platformId),
    driver: step === 'preparing' && (progress.downloaded || progress.totalBytes)
      ? { done: progress.downloaded, total: progress.totalBytes } : null,
  };
}

function show() {
  const before = list.getSnapshot();
  const next = states.map((row) => forPanel(row, before.find((c) => c.platformId === row.platformId)));
  list.set(next);
  // Bytes and counts can arrive several times a second. Only invalidate
  // queries when their connection or account list may actually have changed.
  if (before.length !== next.length || next.some((c, i) => {
    const old = before[i];
    return c.platformId !== old.platformId || c.state !== old.state || c.status !== old.status ||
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

const change = (id, action, method) => request('/connections/' + encodeURIComponent(id) + action, { method }).catch(() => null);
/** The accounts of the primary database. Whichever database an author is in, they are reached with these. id: that of the platform */
export const connections = {
  ...list,
  startLogin: (id) => change(id, '/sign-in', 'POST'),
  async confirmLogin(id) {
    // A second blocked event after confirmation means the window is still open.
    if (list.getSnapshot().some((c) => c.platformId === id && c.step === 'blocked')) rechecking.add(id);
    const accepted = await change(id, '/sign-in/continue', 'POST');
    if (!accepted) rechecking.delete(id);
    return accepted;
  },
  cancelLogin: (id) => change(id, '/sign-in', 'DELETE'),
  disconnect: (id) => change(id, '', 'DELETE'),
};
