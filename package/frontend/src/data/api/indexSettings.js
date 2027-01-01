// Shared by settings, the toolbar and the article editor.
import { request } from './http.js';
import { events, store } from './events.js';
import { tasks, waitTask } from './tasks.js';
import { fileUrl, previewUrl } from './files.js';

const state = store(null);
let overview, catalog, gpu, reminderArt;           // catalog: the models, and the folder they are kept in
let queue = Promise.resolve(), generation = 0;
let gpuQueue = Promise.resolve();
const rule = ({ enabled, every, remind, background }) => ({ on: enabled, x: every, remind, background });
const arrival = (flags) => ({ ...flags, enabled: flags.image || flags.text || flags.files });
const active = (task) => task?.state === 'queued' || task?.state === 'running';
const progress = (task, size, done = 0) => ({
  total: task?.total || size, done: Math.max(task?.processed ?? 0, done),
  stage: task?.stage ?? 'downloading', cancelable: task?.cancelable ?? true,
});

function modelView(m) {
  const task = tasks.getSnapshot().find((t) => m.taskId ? t.id === m.taskId : t.type === 'model-download' && t.label === m.name);
  const failed = m.state === 'incomplete' || (m.state === 'missing' && task?.state === 'failed');
  return {
    ...m, state: failed ? 'failed' : m.state === 'installed' ? 'ready' : m.state === 'downloading' ? 'downloading' : 'none',
    progress: m.taskId ? progress(task, m.size, m.done) : null,
    error: failed ? task?.error?.code ?? 'modelIncomplete' : null,
  };
}

function gpuSettings() {
  const cards = gpu.adapters.filter((c) => c.uuid).map((c) => ({
    ...c, id: c.uuid, usable: c.available, driver: gpu.driver.version,
  }));
  // A newly installed runtime has no preference yet. Use the server's
  // default (most memory, UUID breaks ties) until a selection is saved.
  const usable = cards.filter((c) => c.usable).sort((a, b) => b.memory - a.memory || a.id.localeCompare(b.id));
  const devices = (gpu.devices ?? []).filter((id) => usable.some((c) => c.id === id));
  if (!devices.length && usable.length && !gpu.enabled) devices.push(usable[0].id);
  const latest = tasks.getSnapshot().find((t) => t.type.startsWith('gpu-'));
  const busy = active(latest), checking = busy && latest.type === 'gpu-check';
  const steps = ['driver', 'cuda', 'cudnn', 'runtime'].map((key, i) => ({
    id: ['card', 'cuda', 'cudnn', 'components'][i], need: gpu[key].required, version: gpu[key].version,
    state: checking ? 'checking' : ({ passed: 'ok', failed: 'failed' })[gpu[key].status] ?? 'todo',
  }));
  const runtime = steps.at(-1);
  Object.assign(runtime, { size: gpu.downloadBytes, installed: gpu.installed, busy, canInstall: gpu.cudnn.status === 'passed' });
  if (busy && !checking) {
    runtime.state = latest.type === 'gpu-install' ? 'downloading' : 'checking';
    if (latest.type === 'gpu-install') runtime.progress = progress(latest, gpu.downloadBytes);
  } else if (!checking && runtime.canInstall && !gpu.installed) {
    const failed = latest?.type === 'gpu-install' && latest.state === 'failed';
    runtime.state = failed ? 'failed' : 'available';
    runtime.error = failed ? latest.error?.code ?? 'gpuUnavailable' : null;
  }
  const ready = gpu.installed && usable.length > 0 && steps.every((s) => s.state === 'ok');
  return { ...gpu, devices, cards, steps, ready, checking, busy };
}

function reminderView(reminder, settings) {
  if (!reminder) { reminderArt = null; return null; }
  if (reminderArt?.at !== reminder.at) {
    const art = reminderArt = { at: reminder.at, covers: reminderArt?.covers ?? [] };       // those from before stay until there are others
    request('/posts/covers?limit=3', { quiet: true }).then((posts) => {
      if (art !== reminderArt) return;
      art.covers = posts.map((p) => previewUrl(fileUrl(p.coverId), 400)).filter(Boolean);
      show();
    }).catch(() => {}); // Optional artwork must not block the reminder.
  }
  // the rules look at one database after the other: what is said is about those they applied to
  const those = overview.databases?.filter((d) => d.reminder) ?? [overview], since = those.map((d) => d.lastIndexedAt);
  const background = (reminder.count && settings.count.background) || (reminder.time && settings.time.background);
  return {
    rules: [reminder.count && 'count', reminder.time && 'age'].filter(Boolean),
    started: background && tasks.getSnapshot().some((t) => t.type === 'index' && active(t)),
    covers: reminderArt.covers, waiting: those.reduce((n, d) => n + d.waiting, 0), unindexed: those.reduce((n, d) => n + d.unindexed, 0), lastIndexedAt: since.includes(null) ? null : since.sort((a, b) => Date.parse(a) - Date.parse(b))[0],
  };
}

function show() {
  if (!overview || !catalog || !gpu) return;
  const { total, indexed, unindexed, waiting, pending, lastIndexedAt, reminder, settings: s } = overview;
  const available = catalog.models.map(modelView);
  const selected = (kind) => available.find((m) => m.kind === kind && m.inUse && m.state === 'ready')?.name ?? null;
  state.set({
    // unindexed: posts that never were · waiting: those, and posts that need an update, which is what the rules count · pending: every part of a post
    unindexed, waiting, pending, lastIndexedAt, schedule: overview.schedule,
    // the rules are the same for all databases that are open, but each of them counts for itself
    each: (overview.databases ?? []).map((d) => ({ databaseId: d.databaseId, waiting: d.waiting, lastIndexedAt: d.lastIndexedAt, schedule: d.schedule })),
    coverage: { posts: { total, indexed, none: unindexed } },
    ready: { text: selected('text'), image: selected('image') }, models: available, gpu: gpuSettings(),
    // free: the room that is left on its drive, or null when that cannot be read
    modelFolder: { path: catalog.directory, free: catalog.freeBytes },
    settings: {
      onCreate: arrival(s.onCreate), onSync: arrival(s.onSync), remindersOff: !s.reminders,
      auto: { enabled: s.automatic, rules: { count: rule(s.count), age: rule(s.time) } },
    },
    reminder: reminderView(reminder, s),
  });
}
export async function readIndexSettings() {
  const at = generation;
  const result = await Promise.all([request('/index'), request('/models'), request('/gpu')]);
  if (generation !== at) return;
  [overview, catalog, gpu] = result;
  show();
}
// The GPU probe and runtime installation only publish their final checklist.
// In-flight stages, byte counts and cancellation come from the task stream.
tasks.subscribe(show);
events.subscribe((topic, data) => {
  if (topic === 'reset') {
    generation++;
    queue = gpuQueue = Promise.resolve();
    overview = catalog = gpu = reminderArt = null;
    state.set(null);
    return;
  }
  if (topic === 'index') overview = data;
  else if (topic === 'models') catalog = data;
  else if (topic === 'gpu') gpu = data;
  else return;
  show();
});

function options(patch) {
  const body = {};
  for (const key of ['onCreate', 'onSync']) {
    const change = patch[key];
    if (!change) continue;
    const before = overview.settings[key];
    const { text, image, files } = { ...before, ...change };
    body[key] = change.enabled === false ? { text: false, image: false, files: false }
      : change.enabled && !arrival(before).enabled ? { text: true, image: true, files: true } : { text, image, files };
  }
  if (patch.remindersOff != null) body.reminders = !patch.remindersOff;
  if (patch.auto) {
    body.automatic = patch.auto.enabled;
    for (const [id, change] of Object.entries(patch.auto.rules ?? {})) {
      const { on, x, remind, background } = change;
      body[id === 'age' ? 'time' : id] = { enabled: on, every: x, remind, background };
    }
  }
  return body;
}
async function command(path, method = 'POST', body, apply, quiet) {
  const at = generation;
  try {
    const result = await request(path, { method, body, quiet });
    if (at !== generation) return { ok: false };
    if (apply) { apply(result); show(); }
    return { ok: true, taskId: result?.taskId };
  } catch (error) { return { ok: false, error }; }
}
const dismiss = (never) => command('/index/reminder/dismiss', 'POST', { never }, () => {
  overview.reminder = null;
  if (never) overview.settings.reminders = false;
});
const modelPath = (id) => '/models/' + encodeURIComponent(id);
const takeModels = (next) => { catalog = next; };
export const indexSettings = {
  ...state,
  updateSettings(patch) {
    const at = generation;
    queue = queue.then(async () => {
      if (at !== generation || !overview) return;
      const settings = await request('/index/settings', { method: 'PATCH', body: options(patch) });
      if (at !== generation) return;
      overview = { ...overview, settings };
      show();
    }).catch(() => {});
    return queue;
  },
  dismissReminder: () => dismiss(false),
  muteReminders: () => dismiss(true),
  downloadModel: (id) => command(modelPath(id) + '/download'),
  redownloadModel: (id) => command(modelPath(id) + '/download', 'POST', { reset: true }),
  cancelDownload(id) {
    const taskId = catalog?.models.find((m) => m.id === id)?.taskId;
    if (taskId) return tasks.cancel(taskId);
  },
  chooseModel: (id) => command(modelPath(id) + '/use', 'PUT', undefined, takeModels),
  /**
   * Look for the models in another folder, and download them there from now on. None is moved. → { ok, error, models }, models: as they are there
   * Why a folder cannot be used is said where it was chosen.
   */
  async changeModelFolder(path) {
    const done = await command('/models/directory', 'PUT', { path }, takeModels, true);
    return { ...done, models: state.getSnapshot()?.models };
  },
  /** How much has to be indexed with the models that are in use now. Another model changes that, without the service saying so. */
  async leftToDo() {
    const at = generation, now = await request('/index', { quiet: true }).catch(() => null);
    if (now && at === generation) { overview = now; show(); }
    return now?.pending ?? 0;
  },
  deleteModel: (id) => command(modelPath(id), 'DELETE'),
  checkGpu: () => command('/gpu/check'),
  installGpuComponents: () => command('/gpu/runtime'),
  reinstallGpuComponents: () => command('/gpu/runtime'),
  cancelGpuComponents: () => {
    const task = tasks.getSnapshot().find((t) => t.type === 'gpu-install' && t.cancelable);
    if (task) return tasks.cancel(task.id);
  },
  async deleteGpuComponents() {
    const { taskId } = await command('/gpu/runtime', 'DELETE');
    if (!taskId) return { ok: false };
    try { await waitTask(taskId); return { ok: true }; }
    catch { return { ok: false }; }
  },
  setGpu(patch) {
    const at = generation;
    gpuQueue = gpuQueue.then(() => {
      if (at !== generation || !gpu) return { ok: false };
      const enabled = patch.enabled ?? gpu.enabled;
      const devices = patch.devices ?? (enabled && gpu.devices?.length ? state.getSnapshot().gpu.devices : undefined);
      return command('/gpu/use', 'PUT', { enabled, devices }, (next) => { gpu = next; });
    });
    return gpuQueue;
  },
};
