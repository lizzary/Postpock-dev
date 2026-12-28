// Shared by settings, the toolbar and the article editor.
import { request } from './http.js';
import { events, store } from './events.js';
import { tasks } from './tasks.js';

const state = store(null);
let overview, models, gpu;
let queue = Promise.resolve(), generation = 0;
const rule = ({ enabled, every, remind, background }) => ({ on: enabled, x: every, remind, background });
const arrival = (flags) => ({ ...flags, enabled: flags.image || flags.text || flags.files });

function gpuSettings() {
  const cards = gpu.adapters.map((c) => ({
    ...c, id: c.uuid, usable: c.available, driver: gpu.driver.version, cuda: gpu.cuda.version, cudnn: gpu.cudnn.version,
  }));
  const steps = ['driver', 'cuda', 'cudnn', 'runtime'].map((key, i) => ({
    id: ['card', 'cuda', 'cudnn', 'components'][i], need: gpu[key].required,
    state: key === 'runtime' && !gpu.installed && gpu.cudnn.status === 'passed'
      ? 'available' : ({ passed: 'ok', failed: 'failed' })[gpu[key].status] ?? 'todo',
    size: gpu.downloadBytes, installed: gpu.installed,
  }));
  return { ...gpu, cards, steps, ready: steps.every((s) => s.state === 'ok') };
}

function show() {
  if (!overview || !models || !gpu) return;
  const { total, indexed, unindexed, lastIndexedAt, reminder, settings: s } = overview;
  const available = models.map((m) => ({
    ...m, state: m.state === 'installed' ? 'ready' : m.state === 'downloading' ? 'downloading' : 'none',
    progress: m.taskId ? { total: m.size, done: m.done, stage: 'downloading' } : null,
  }));
  const selected = (kind) => available.find((m) => m.kind === kind && m.inUse && m.state === 'ready')?.name ?? null;
  state.set({
    unindexed, lastIndexedAt, coverage: { posts: { total, indexed, none: unindexed, queued: overview.pending } },
    ready: { text: selected('text'), image: selected('image') }, models: available, gpu: gpuSettings(),
    settings: {
      onCreate: arrival(s.onCreate), onSync: arrival(s.onSync), remindersOff: !s.reminders,
      auto: { enabled: s.automatic, rules: { count: rule(s.count), age: rule(s.time) } },
    },
    reminder: reminder && { rules: [reminder.count && 'count', reminder.time && 'age'].filter(Boolean), covers: [] },
  });
}
export async function readIndexSettings() {
  [overview, models, gpu] = await Promise.all([request('/index'), request('/models'), request('/gpu')]);
  show();
}
events.subscribe((topic, data) => {
  if (topic === 'reset') {
    generation++;
    queue = Promise.resolve();
    overview = models = gpu = null;
    state.set(null);
    return;
  }
  if (topic === 'index') overview = data;
  else if (topic === 'models') models = data;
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
const command = (path, method = 'POST', body) => request(path, { method, body }).then(() => ({ ok: true }), () => ({ ok: false }));
export const indexSettings = {
  ...state,
  updateSettings(patch) {
    const at = generation;
    queue = queue.then(async () => {
      if (at !== generation || !overview) return;
      const settings = await request('/index/settings', { method: 'PATCH', body: options(patch) });
      overview = { ...overview, settings };
      show();
    }).catch(() => {});
    return queue;
  },
  dismissReminder: () => command('/index/reminder/dismiss', 'POST', { never: false }),
  muteReminders: () => command('/index/reminder/dismiss', 'POST', { never: true }),
  downloadModel: (id) => command('/models/' + id + '/download'),
  redownloadModel: (id) => command('/models/' + id + '/download', 'POST', { reset: true }),
  cancelDownload: (id) => tasks.cancel(models.find((m) => m.id === id).taskId),
  chooseModel: (id) => command('/models/' + id + '/use', 'PUT'),
  deleteModel: (id) => command('/models/' + id, 'DELETE'),
  checkGpu: () => command('/gpu/check'),
  installGpuComponents: () => command('/gpu/runtime'),
  reinstallGpuComponents: () => command('/gpu/runtime'),
  cancelGpuComponents: () => {
    const task = tasks.getSnapshot().find((t) => t.type === 'gpu-install' && t.cancelable);
    if (task) return tasks.cancel(task.id);
  },
  deleteGpuComponents: () => command('/gpu/runtime', 'DELETE'),
  setGpu: (patch) => command('/gpu/use', 'PUT', { enabled: gpu.enabled, devices: gpu.devices, ...patch }),
};
