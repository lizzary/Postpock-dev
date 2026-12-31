import { snapshotTrouble } from '../data/domain/snapshots.js';

export function connectionError(t, code, platform) {
  const key = 'connections.errors.' + code;
  const message = t(key, { platform });
  return message === key ? errorText(t, { code }, platform) : message;
}

/** Why something could not be indexed. */
export function indexError(t, code) {
  const key = 'indexing.errors.' + code;
  const message = t(key);
  return message === key ? errorText(t, { code }) : message;
}

/** What is the matter with snapshots, in a line, and with which one if that is known. trouble: see snapshotTrouble */
export function troubleText(t, { kind, found, snapshot }) {
  const why = t('backup.trouble.' + kind, { found });
  return snapshot?.name ? t('backup.trouble.of', { name: snapshot.name, why }) : why;
}

/** Server messages are diagnostics. Only localized text belongs in the app. */
export function errorText(t, error, platform = '') {
  const { code, status, details, fields } = error ?? {};
  // files that are downloaded can have a wrong checksum as well
  const trouble = (status || details?.type?.startsWith('snapshot-')) && snapshotTrouble(error);
  if (trouble) return troubleText(t, trouble);
  const params = { platform, n: details?.retryAfter ?? 0 };
  const { reason } = details ?? {};
  const keys = [
    // about a folder. A failed connection has the same name
    reason && (reason === 'network' ? 'databases.reasons.network' : 'api.' + reason),
    fields?.includes('password') && code === 'invalid' && 'api.password',
    'api.' + code, 'tasks.errors.' + code, 'api.internal',
  ];
  for (const key of keys) {
    if (!key) continue;
    const message = t(key, params);
    if (message !== key) return message;
  }
}
