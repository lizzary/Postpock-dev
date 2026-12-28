import { events, store } from './events.js';
import { request } from './http.js';

const list = store([]);
let platforms = [], states = [];
function show() {
  list.set(states.map(({ platformId, state, account, authorCount, progress, error }) => {
    const step = progress?.kind === 'signIn' && progress.stage;
    const status = !step ? state : step === 'waiting' ? 'awaiting' : step === 'blocked' ? 'blocked' : 'verifying';
    return {
      ...platforms.find((p) => p.id === platformId), platformId, status, state, error, step,
      account: account?.name, authors: authorCount, found: progress?.authors ?? 0, opened: progress?.headed, progress,
    };
  }));
}

export async function readConnections() {
  [platforms, states] = await Promise.all([request('/platforms'), request('/connections')]);
  show();
}

events.subscribe((topic, data) => {
  if (topic === 'reset') { platforms = []; states = []; list.set([]); }
  if (topic === 'connections') { states = data; show(); }
  if (topic === 'refresh' || (topic === 'library' && !data?.postIds?.length)) {
    request('/platforms', { quiet: true }).then((rows) => { platforms = rows; show(); }, () => {});
  }
});

const change = (id, action, method) => request('/connections/' + encodeURIComponent(id) + action, { method }).catch(() => null);
export const connections = {
  ...list,
  startLogin: (id) => change(id, '/sign-in', 'POST'),
  confirmLogin: (id) => change(id, '/sign-in/continue', 'POST'),
  cancelLogin: (id) => change(id, '/sign-in', 'DELETE'),
  disconnect: (id) => change(id, '', 'DELETE'),
};
