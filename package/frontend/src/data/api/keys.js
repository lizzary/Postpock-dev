import { request } from './http.js';
import { emit } from './events.js';

// The permission matrix labels differ slightly from the server's flat grant IDs.
const groups = {
  platform: ['query', 'create', 'edit', 'delete'],
  author: ['query', 'create', 'edit', 'delete'],
  post: ['view', 'create', 'editMeta', 'editContent', 'delete'],
};
const grant = (area, action) => `${area}.${({ query: 'read', view: 'read', editMeta: 'editInfo' })[action] ?? action}`;

function input({ name, scope, permissions }) {
  const body = { name, authorIds: scope?.authorIds, includeFutureAuthors: scope?.future };
  if (permissions) {
    body.permissions = Object.entries(groups).flatMap(([area, actions]) =>
      actions.filter((p) => permissions[area][p]).map((p) => grant(area, p)));
    if (permissions.export) body.permissions.push('export');
  }
  return body;
}

function key({ id, name, suffix, createdAt, lastUsedAt, authorIds, includeFutureAuthors, permissions }) {
  const scopes = Object.entries(groups).map(([area, actions]) =>
    [area, Object.fromEntries(actions.map((p) => [p, permissions.includes(grant(area, p))]))]);
  return {
    id, name, last4: suffix, createdAt, lastUsedAt,
    scope: { authorIds, future: includeFutureAuthors },
    permissions: { ...Object.fromEntries(scopes), export: permissions.includes('export') },
  };
}

async function write(path, method, body) {
  try {
    const data = await request(`/mcp/keys${path}`, { method, body });
    emit('mcpKeys');
    return data ? { ok: true, key: key(data), secret: data.secret } : { ok: true };
  } catch {
    return { ok: false };
  }
}

export const keyActions = {
  PERMISSIONS: groups,
  keys: async () => (await request('/mcp/keys')).map(key),
  create: (draft) => write('', 'POST', input(draft)),
  /** before: the key as it was. Authors of a database that is not open right now are not in it, so an unchanged list is not sent: that would take them from the key. */
  update(id, draft, before) {
    const { authorIds, ...body } = input(draft), had = new Set(before?.scope.authorIds);
    const same = before && authorIds?.length === had.size && authorIds.every((x) => had.has(x));
    return write(`/${id}`, 'PATCH', same ? body : { authorIds, ...body });
  },
  remove: (id) => write(`/${id}`, 'DELETE'),
  regenerate: (id) => write(`/${id}/regenerate`, 'POST'),
  clientConfig: (endpoint, secret) => JSON.stringify({
    mcpServers: { postpock: { type: 'http', url: endpoint, headers: { Authorization: `Bearer ${secret}` } } },
  }, null, 2),
};
