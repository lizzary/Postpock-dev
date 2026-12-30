import { ApiError, request } from './http.js';
import { emit, events, store } from './events.js';

const list = store([]);
const watching = new Map();
let revision = 0, timer;

function forPanel(task) {
  const { state, authorId, author, platform, subject, done, started, finished, error, databaseId, databaseIds = [] } = task;
  return {
    ...task, stage: task.stage || state, state: state === 'active' ? 'running' : state, processed: done,
    startedAt: started, finishedAt: finished, label: subject || task.path, platformId: platform,
    databases: [...new Set([databaseId, ...databaseIds].filter(Boolean))],      // a joint export needs several
    authors: task.authors ?? (authorId ? [{ id: authorId, name: author }] : []),
    error: error ? { code: error, platformId: platform } : null,
    archive: state === 'done' && task.type === 'export',
  };
}

function inspect(rows) {
  for (const [id, job] of watching) {
    const task = rows.find((row) => row.id === id);
    if (!task) continue;
    job.progress?.(task);
    if (task.state === 'queued' || task.state === 'active') continue;
    watching.delete(id);
    if (task.state === 'done' || task.result?.saved) job.resolve(task);
    else job.reject(new ApiError(0, { code: task.error || task.state, data: task }));
  }
}

// A very short job can reach history before its HTTP acceptance arrives.
// While a dialog waits, a single shared poll also covers loss of the event stream.
let latest = [];
function accept(rows) {
  revision++;
  latest = rows;
  list.set(rows.map(forPanel));
  inspect(rows);
  schedule();
}
function schedule() {
  clearTimeout(timer);
  if (watching.size) timer = setTimeout(async () => {
    try { await readTasks(); } catch { schedule(); }
  }, 2500);
}
export async function readTasks() {
  const at = revision;
  const expected = [...watching.keys()];
  const rows = await request('/tasks', { quiet: true });
  if (revision !== at) return;
  // The task can vanish if another tab clears history before this one reconnects.
  for (const id of expected) {
    if (rows.some((row) => row.id === id)) continue;
    watching.get(id)?.reject(new ApiError(404, { code: 'notFound' }));
    watching.delete(id);
  }
  accept(rows);
}
/** Like waitTask, but it is left to the caller to say what went wrong. The error has the task as its details. */
export function watch(id, progress) {
  let job = watching.get(id);
  if (!job) {
    job = Promise.withResolvers();
    watching.set(id, job);
  }
  if (progress) job.progress = progress;
  inspect(latest);
  schedule();
  return job.promise;
}
export async function waitTask(id, progress) {
  try { return await watch(id, progress); }
  catch (error) {
    if (error.name !== 'AbortError') emit('error', error);
    throw error;
  }
}

events.subscribe((topic, data) => {
  if (topic === 'tasks') accept(data);
  if (topic === 'reset') {
    for (const job of watching.values()) job.reject(new DOMException('Reset', 'AbortError'));
    watching.clear();
    accept([]);
  }
  if (topic === 'ingest') {
    watch(data.taskId).then((task) => {
      emit('library', { postIds: [data.postId] });
      emit('ingestDone', { ...data, code: null, warning: task.error });
    }, (error) => {
      if (error.name !== 'AbortError') emit('ingestDone', { ...data, code: error.code });
    });
  }
});

async function command(path, method) {
  try {
    await request(path, { method });
    await readTasks();
    return true;
  } catch { return false; } // HTTP errors are announced by the client.
}

export const tasks = {
  ...list,
  archive: (id) => '/api/exports/' + encodeURIComponent(id) + '/archive',
  clearHistory: () => command('/tasks/history', 'DELETE'),
  cancel: (id) => command('/tasks/' + encodeURIComponent(id) + '/cancel', 'POST'),
};
