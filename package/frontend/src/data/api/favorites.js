import { events, store } from './events.js';
import { request } from './http.js';
import { toPostSummary } from './catalog.js';
import { readView, saveOrder } from './library.js';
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

function favorite({ id, databaseId, file, bytes, post, author, platform, addedAt, notes }) {
  const base = { post, author: { ...author, databaseId }, platform, addedAt, publishedAt: post.publishedAt };
  if (!file) return { ...base, ...toPostSummary(post), type: 'post', size: bytes };
  const media = toMedia({ ...file, ...base, notes });
  return { ...media, type: 'file', id, kind: file.kind === 'attachment' ? null : file.kind };
}

async function order(sort) {
  const path = '/favorites?sort=' + encodeURIComponent(sort);
  const result = sort === 'custom' ? await readView('/favorites/order', () => request(path)) : await request(path);
  return result.ids;
}

export const stars = {
  ...state,
  order,
  async all() {
    const list = await readView('/views/favorites', () => request('/favorites'));
    const view = { sort: 'added-desc', titles: true, ...list.view };
    const ids = view.sort === 'added-desc' ? list.ids : await order(view.sort);
    const items = [];
    for (let i = 0; i < ids.length; i += 500) {
      const rows = await request('/favorites/items', { method: 'POST', reads: true, body: { ids: ids.slice(i, i + 500) } });
      items.push(...rows.map(favorite));
    }
    return { items, view };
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
  saveView(view, ids) {
    // Only a drag or a move command changes the manual order. Resizing
    // cards must never rewrite another tab's arrangement.
    return Promise.all([saveOrder('/views/favorites', view), ids && saveOrder('/favorites/order', { ids })]);
  },
};
