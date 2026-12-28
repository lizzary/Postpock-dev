import { toAuthor } from './catalog.js';
import { fileUrl, previewUrl } from './files.js';
import { request } from './http.js';
import { readView, saveOrder } from './library.js';
import { tasks, waitTask } from './tasks.js';
import { kindOfExt } from '../domain/fileKinds.js';
import { stripIllegal, validateTemplate } from '../domain/filename.js';
import { editorKeys } from '../domain/keys.js';

const path = (scope) => '/views/export:' + encodeURIComponent(scope);
const post = (suffix, body, quiet) => request('/exports' + suffix, { method: 'POST', body, quiet });

async function options({ scope, authorIds, language }) {
  const result = await post('/options', { home: scope === 'home', authorIds });
  return {
    authors: result.authors.map(toAuthor),
    calendar: Object.fromEntries(result.days.map(({ day, count }) => [day, count])),
    fileTypes: result.extensions.map(({ extension: ext, count }) => ({ ext, count, kind: kindOfExt(ext) })),
    keys: editorKeys(result, language),
  };
}

async function dayPosts({ authorIds, day }) {
  const rows = await post('/day-posts', { authorIds, day });
  return rows.map((p) => ({ ...p, cover: previewUrl(fileUrl(p.coverId), 400) }));
}

function selection({ authorIds, dates, dayPosts, fileTypes, template }) {
  const { from, to } = dates.mode === 'range' ? dates : {};
  return {
    authorIds, from, to, postIds: from && from === to ? dayPosts ?? undefined : undefined,
    extensions: fileTypes ?? undefined,
    template: template.map((p) => p.type === 'text' ? { text: p.text } : { key: p.fmt ?? p.id }),
  };
}

function folder(row, path = '') {
  return {
    path, name: row.name || 'PostPock.zip', count: row.count, bytes: row.bytes, hidden: row.remaining,
    dirs: row.directories.map((d) => folder(d, path + '/' + d.name)),
    files: row.files.map((file) => ({ ...file, resource: kindOfExt(file.name.includes('.') ? file.name.split('.').pop() : '') })),
  };
}

async function preview(config) {
  const body = { ...selection(config), limit: config.maxPerDir };
  try {
    const { time, files, bytes, root } = await post('/preview', body, ['invalid']);
    // Keep the exact request with its preview. No later keystroke or new
    // clock reading can change the names of the submitted export.
    return { files, bytes, root: folder(root), request: { ...body, time } };
  } catch (error) {
    if (error.details?.problems) return { errors: [...new Set(error.details.problems.map((p) => p.code))] };
    throw error;
  }
}

// A view is editable UI state, not an export request. Never persist preview
// timestamps. The optional single-day selection distinguishes none from all.
async function lastConfig(scope) {
  const view = await readView(path(scope));
  if (!view) return null;
  const { authorIds, dates, dayPosts, fileTypes, template, maxPerDir } = view;
  const ids = (rows) => Array.isArray(rows) && rows.every((id) => typeof id === 'string');
  if (!ids(authorIds) || !Array.isArray(template) || !template.every((p) => p?.type === 'text'
    ? typeof p.text === 'string' : p?.type === 'key' && typeof p.id === 'string')) return null;
  return {
    authorIds, template, dayPosts: ids(dayPosts) ? dayPosts : null, fileTypes: ids(fileTypes) ? fileTypes : null,
    dates: dates?.mode === 'range' && dates.from && dates.to ? dates : { mode: 'all' },
    maxPerDir: Number.isInteger(maxPerDir) && maxPerDir > 0 && maxPerDir <= 50 ? maxPerDir : 5,
  };
}

export const exporter = {
  options, dayPosts, preview, lastConfig, filterText: stripIllegal, validate: validateTemplate,
  saveConfig: (scope, config) => saveOrder(path(scope), config),
  start: (plan) => post('', plan.request),
  async archive(taskId) {
    await waitTask(taskId);
    return { url: tasks.archive(taskId), name: 'PostPock.zip' };
  },
};
