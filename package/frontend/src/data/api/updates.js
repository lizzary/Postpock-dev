// New versions of saved posts. The service fetches them from the platform with everything they need and keeps them beside the
// posts, which stay as they are until somebody has looked at the difference and confirmed it.
import { events, emit, store } from './events.js';
import { fileUrl } from './files.js';
import { request } from './http.js';
import { presentPost } from './postBody.js';

const AT_ONCE = 200;             // what the service takes with one request

function toUpdate({ id, databaseId, remoteId, fetchedAt, changed, modifiedFields, post, difference }) {
  return {
    id, postId: post.id, databaseId, authorId: post.authorId, remoteId, fetchedAt, revision: post.revision,
    title: post.title, cover: fileUrl(post.coverId), changed, difference,
    modified: post.localModified ? { at: post.editedAt, parts: modifiedFields } : null,
  };
}

async function decide(action, updates, options) {
  const done = { applied: [], conflicts: [] };
  try {
    for (let i = 0; i < updates.length; i += AT_ONCE) {
      const items = updates.slice(i, i + AT_ONCE).map(({ postId, id, revision }) => ({ postId, id, revision }));
      const some = await request('/sync/updates/' + action, { method: 'POST', body: { items }, ...options });
      for (const key in done) done[key].push(...some?.[key] ?? []);
    }
  } finally {
    // Also when nothing came of it: what is shown is out of date then, and no event says so.
    emit('postLists', { postIds: updates.map((u) => u.postId) });
  }
  return done;
}

// Those that were decided against are gone from view at once. The service hears of it when that cannot be undone any more,
// or it would have to fetch them again. Should that fail, they simply go on waiting.
const declined = store(new Set());
const waiting = new Set();                         // what the service has not been told yet
const show = (updates) => declined.set(new Set([...declined.getSnapshot()].filter((id) => !updates.some((u) => u.id === id))));
function decline(updates) {
  declined.set(new Set([...declined.getSnapshot(), ...updates.map((u) => u.id)]));
  waiting.add(updates);
  return {
    undo: () => { waiting.delete(updates); show(updates); },
    settle: async () => { if (waiting.delete(updates)) await decide('discard', updates).catch(() => show(updates)); },
  };
}
events.subscribe((topic) => { if (topic === 'reset') { waiting.clear(); declined.set(new Set()); } });
globalThis.addEventListener?.('pagehide', () => {
  for (const updates of waiting) decide('discard', updates, { keepalive: true, quiet: true }).catch(() => {});
  waiting.clear();
});

export const updates = {
  declined, decline,
  list: async () => (await request('/sync/updates')).map(toUpdate),
  /** Both versions in full: { …, before, after, keys }, the posts as on their page, and what only the platform says about them: [{ labels, before, after }] */
  async detail(postId) {
    const raw = await request('/sync/updates/' + encodeURIComponent(postId), { quiet: ['notFound'] });
    return { ...toUpdate(raw), before: presentPost(raw.current, {}), after: presentPost(raw.proposed, {}), keys: raw.keys };
  },
  /** → { applied, conflicts }: IDs of posts. A conflict is a post, or its update, that is not as it was shown any more. */
  apply: (chosen) => decide('apply', chosen),
};
