import { events, store } from './events.js';
import { request } from './http.js';
import { toPostSummary } from './catalog.js';
import { saveOrder } from './library.js';
import { toMedia } from './media.js';

// These stars also appear on individual posts and files in the library.
const state = store({ on: {} });
let version = 0, writes = Promise.resolve(), pending = [];
function show(ids) {
  state.set({ on: Object.assign(Object.fromEntries(ids.map((id) => [id, true])), ...pending) });
}
export async function readFavorites() {
  const at = ++version;
  const { ids } = await request('/favorites');
  if (at === version) show(ids);
}
events.subscribe((topic) => {
  if (topic === 'reset') {
    version++;
    pending = [];
    writes = Promise.resolve();
    show([]);
  }
  if (topic === 'favorites' || topic === 'refresh') readFavorites().catch(() => {});
});

function favorite({ id, file, bytes, post, author, platform, addedAt, notes }) {
  const base = { post, author, platform, addedAt, publishedAt: post.publishedAt };
  if (!file) return { ...base, ...toPostSummary(post), type: 'post', size: bytes };
  const media = toMedia({ ...file, ...base, notes });
  return { ...media, type: 'file', id, kind: file.kind === 'attachment' ? null : file.kind };
}

export const stars = {
  ...state,
  async all() {
    const { ids, view } = await request('/favorites?sort=custom');
    const items = [];
    for (let i = 0; i < ids.length; i += 500) {
      const rows = await request('/favorites/items', { method: 'POST', body: { ids: ids.slice(i, i + 500) } });
      items.push(...rows.map(favorite));
    }
    return { items, view: { sort: 'added-desc', titles: true, ...view, order: ids } };
  },
  set(change) {
    pending.push(change);
    state.set({ on: { ...state.getSnapshot().on, ...change } });
    const batch = pending;
    writes = writes.then(async () => {
      const ids = Object.keys(change);
      for (let i = 0; i < ids.length && batch === pending; i += 500) {
        const part = ids.slice(i, i + 500);
        await request('/favorites', { method: 'PATCH', body: { add: part.filter((id) => change[id]), remove: part.filter((id) => !change[id]) } });
      }
    }).catch(() => {}).finally(() => {
      if (batch !== pending) return;
      pending.shift();
      if (!pending.length) return readFavorites().catch(() => {});
    });
  },
  saveView({ order, ...view }) {
    saveOrder('/views/favorites', view);
    if (view.sort === 'custom') saveOrder('/favorites/order', { ids: order });
  },
};
