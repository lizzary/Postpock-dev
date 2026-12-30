import { fetchAuthor, optional, toPostSummary } from './catalog.js';
import { emit, events } from './events.js';
import { request, ApiError } from './http.js';
import { presentPost, postInput } from './postBody.js';
import { prepareFiles } from './uploads.js';

const path = (id) => `/posts/${encodeURIComponent(id)}`;

async function detail(item) {
  if (!item) return null;
  const author = await fetchAuthor(item.authorId);
  return author && presentPost(item, author, item.previous && toPostSummary(item.previous), item.next && toPostSummary(item.next));
}

export async function post(id) {
  return detail(await optional(path(id)));
}

// A file edit can conflict either in PATCH itself or when the ingest task
// commits. Listen before announcing it, including when it has already finished.
function completion(id) {
  return new Promise((resolve) => {
    const off = events.subscribe((topic, data) => {
      if (topic === 'reset' || (topic === 'ingestDone' && data.taskId === id)) {
        off();
        resolve(topic === 'reset' ? 'reset' : data.code);
      }
    });
  });
}

export async function createPost(authorId, input) {
  const { data, uploads } = postInput(input);
  const claim = await prepareFiles(uploads);
  const accepted = await request(`/authors/${encodeURIComponent(authorId)}/posts`, { method: 'POST', body: data });
  claim();
  emit('ingest', { ...accepted, editing: false });
  return accepted;
}

export async function updatePost(id, input) {
  const { data, uploads } = postInput(input);
  const claim = await prepareFiles(uploads, input.onProgress);
  let result;
  try {
    result = await request(path(id), { method: 'PATCH', body: data, quiet: ['conflict', 'notFound'] });
  } catch (err) {
    if (err.code === 'notFound') return null;
    if (err.code === 'conflict') emit('library', { postIds: [id] });
    throw err;
  }
  claim();
  if (result.taskId) {
    const done = completion(result.taskId);
    emit('ingest', { ...result, editing: true });
    return { ...result, done };
  }
  emit('library', { postIds: [id] });
  return detail(result);
}

// Only the title field is needed inside the link picker. No model search.
export async function findTitles(text, signal) {
  let result, problem;
  await request('/search', {
    method: 'POST', reads: true, body: { text, fields: ['title'] }, signal,
    onFrame(frame) {
      if (frame.type === 'result' && frame.method === 'words') result = frame;
      if (frame.status === 'failed') problem = frame;
    },
  });
  if (!result) {
    const error = new ApiError(0, problem);
    emit('error', error);
    throw error;
  }
  return result.posts.map((hit) => ({
    ...toPostSummary({ ...hit, title: hit.title.text }), summary: hit.excerpt.text,
    author: { id: hit.authorId, name: hit.authorName, databaseId: hit.databaseId },
  }));
}
