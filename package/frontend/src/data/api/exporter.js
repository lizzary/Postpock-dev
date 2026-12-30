import { toAuthor } from './catalog.js';
import { fileUrl, previewUrl } from './files.js';
import { request } from './http.js';
import { readView, saveOrder } from './library.js';
import { tasks, waitTask } from './tasks.js';
import { kindOfExt } from '../domain/fileKinds.js';
import { stripIllegal, validateTemplate } from '../domain/filename.js';
import { editorKeys } from '../domain/keys.js';

const path = (scope) => '/views/export:' + encodeURIComponent(scope);
// Only the address itself starts an export. Everything below it is asked for beforehand.
const post = (suffix, body, quiet) => request('/exports' + suffix, { method: 'POST', reads: suffix !== '', body, quiet });

// Always asked for as files: a post is exported whole, so there are no types to choose from, and its keys are some of
// those of a file. That way nothing has to be read again when somebody changes between the two.
async function options({ scope, authorIds, language }) {
  const result = await post('/options', { mode: 'files', home: scope === 'home', authorIds });
  return {
    authors: result.authors.map(toAuthor),
    calendar: Object.fromEntries(result.days.map(({ day, count }) => [day, count])),
    fileTypes: result.extensions.map(({ extension: ext, count }) => ({ ext, count, kind: kindOfExt(ext) })),
    keys: { posts: editorKeys(result, language, 'posts'), files: editorKeys(result, language, 'files') },
  };
}

async function dayPosts({ authorIds, day }) {
  const rows = await post('/day-posts', { authorIds, day });
  return rows.map((p) => ({ ...p, cover: previewUrl(fileUrl(p.coverId), 400) }));
}

// A name that suits a post does not tell its files apart, so posts and files each have a template of their own.
const templateOf = ({ mode, template, postTemplate }) => mode === 'files' ? template : postTemplate;

function selection(config) {
  const { mode, authorIds, dates, dayPosts, fileTypes } = config;
  const { from, to } = dates.mode === 'range' ? dates : {};
  return {
    mode, authorIds, from, to, postIds: from && from === to ? dayPosts ?? undefined : undefined,
    extensions: mode === 'files' ? fileTypes ?? undefined : undefined,
    template: templateOf(config).map((p) => p.type === 'text' ? { text: p.text } : { key: p.fmt ?? p.id }),
  };
}

// The service keeps /access for what the exported posts refer to. A folder somebody calls so gets another name.
const attachments = '/access';
function folder(row, mode, path = '') {
  return {
    path, name: row.name || 'PostPock.zip', count: row.count, bytes: row.bytes, hidden: row.remaining,
    attachments: mode === 'posts' && path === attachments,
    dirs: row.directories.map((d) => folder(d, mode, path + '/' + d.name)),
    files: row.files.map((file) => ({ ...file, kind: file.postId ? 'post' : kindOfExt(file.name.includes('.') ? file.name.split('.').pop() : '') })),
  };
}

async function preview(config) {
  const body = { ...selection(config), limit: config.maxPerDir };
  try {
    const { time, posts, files, bytes, root } = await post('/preview', body, ['invalid']);
    // Keep the exact request with its preview. No later keystroke or new
    // clock reading can change the names of the submitted export.
    return { posts, files, bytes, root: folder(root, config.mode), request: { ...body, time } };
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
  const { mode, authorIds, dates, dayPosts, fileTypes, template, postTemplate, maxPerDir } = view;
  const ids = (rows) => Array.isArray(rows) && rows.every((id) => typeof id === 'string');
  const parts = (rows) => Array.isArray(rows) && rows.every((p) => p?.type === 'text'
    ? typeof p.text === 'string' : p?.type === 'key' && typeof p.id === 'string');
  if (!ids(authorIds) || !parts(template)) return null;
  return {
    mode: mode === 'files' ? 'files' : 'posts', authorIds, template, ...(parts(postTemplate) && { postTemplate }),
    dayPosts: ids(dayPosts) ? dayPosts : null, fileTypes: ids(fileTypes) ? fileTypes : null,
    dates: dates?.mode === 'range' && dates.from && dates.to ? dates : { mode: 'all' },
    maxPerDir: Number.isInteger(maxPerDir) && maxPerDir > 0 && maxPerDir <= 50 ? maxPerDir : 5,
  };
}

export const exporter = {
  options, dayPosts, preview, lastConfig, filterText: stripIllegal, validate: (config) => validateTemplate(templateOf(config)),
  saveConfig: (scope, config) => saveOrder(path(scope), config),
  start: (plan) => post('', plan.request),
  async archive(taskId) {
    await waitTask(taskId);
    return { url: tasks.archive(taskId), name: 'PostPock.zip' };
  },
};
