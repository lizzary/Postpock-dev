import { emit, events } from './events.js';
import { request } from './http.js';
import { watch } from './tasks.js';

// The service answers for each file by its place in the list and never says where it lies. Keep the list, so
// that what could not be imported can be tried again without looking for it once more.
const batches = new Map();       // task → { author, files }
events.subscribe((topic) => { if (topic === 'reset') batches.clear(); });

export const importing = {
  /** The Markdown files in a folder and all those below it: { files, truncated: there are more } */
  find: (path, signal) => request('/posts/import/files?' + new URLSearchParams({ path }), { signal }),

  /** files: [{ path, … }] on the computer PostPock runs on. Resolves once the task is accepted; 'importDone' tells how it went. */
  async start(author, files) {
    const { taskId } = await request('/posts/import', {
      method: 'POST', body: { platformId: author.platformId, authorId: author.id, paths: files.map((f) => f.path) },
    });
    batches.set(taskId, { author, files });
    emit('import', { taskId });
    const tell = (task) => {
      const rows = task.imports ?? [], posts = rows.flatMap((row) => row.postId ?? []);
      if (posts.length) emit('library', { postIds: posts, authorIds: [author.id] });
      emit('importDone', { taskId, author, posts, failed: rows.filter((row) => row.reason).length });
    };
    // Nothing imported at all counts as a failed task, but it has a reason for every file. Somebody who stops it knows.
    watch(taskId).then(tell, (error) => { if (error.details?.state === 'failed') tell(error.details); });
    return taskId;
  },

  /** What could not be imported by a task, and the way to try again, where that was started from here. */
  failures(task) {
    const batch = batches.get(task.id);
    const rows = (task.imports ?? []).flatMap(({ name, reason }, i) => reason ? [{ name, reason, file: batch?.files[i] }] : []);
    return { rows, again: batch && rows.length ? () => importing.start(batch.author, rows.map((row) => row.file)) : null };
  },
};
