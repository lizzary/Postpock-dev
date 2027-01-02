import { request } from './http.js';
import { emit } from './events.js';
import { PERMISSIONS, idAt } from '../domain/mcpKey.js';

// The page names a few permissions differently from the service, which has one flat list of them.
const grantOf = (level, action) => `${level}.${({ query: 'read', view: 'read', editMeta: 'editInfo' })[action] ?? action}`;

/** scope: { platforms (places, see domain/mcpKey.js), authors }. It is one thing: a list of authors alone is refused when one of them is in a database that was opened later. */
function input({ name, scope, permissions }) {
  const body = { name };
  if (scope) {
    body.platformIds = [...new Set([...scope.platforms].map(idAt))];
    body.authorIds = [...scope.authors];
  }
  if (permissions) {
    body.permissions = Object.entries(PERMISSIONS).flatMap(([level, actions]) => actions.filter((p) => permissions[level]?.[p]).map((p) => grantOf(level, p)));
    if (permissions.export) body.permissions.push('export');
  }
  return body;
}

/** sources: only while several databases are open, the same as for a platform */
function key({ id, name, suffix, createdAt, lastUsedAt, platformIds, sources, authorIds, permissions }) {
  return {
    id, name, last4: suffix, createdAt, lastUsedAt,
    scope: { platforms: new Set(sources?.map((s) => `${s.databaseId}/${s.id}`) ?? platformIds), authors: new Set(authorIds), along: new Set() },
    permissions: {
      ...Object.fromEntries(Object.entries(PERMISSIONS).map(([level, actions]) => [level, Object.fromEntries(actions.map((p) => [p, permissions.includes(grantOf(level, p))]))])),
      export: permissions.includes('export'),
    },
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
  keys: async () => (await request('/mcp/keys')).map(key),
  create: (draft) => write('', 'POST', input(draft)),
  /** edit: only what has changed: { name, permissions, scope } */
  update: (id, edit) => write(`/${id}`, 'PATCH', input(edit)),
  remove: (id) => write(`/${id}`, 'DELETE'),
  regenerate: (id) => write(`/${id}/regenerate`, 'POST'),
  clientConfig: (endpoint, secret) => JSON.stringify({
    mcpServers: { postpock: { type: 'http', url: endpoint, headers: { Authorization: `Bearer ${secret}` } } },
  }, null, 2),
};
