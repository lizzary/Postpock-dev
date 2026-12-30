export function connectionError(t, code, platform) {
  const key = 'connections.errors.' + code;
  const message = t(key, { platform });
  return message === key ? errorText(t, { code }, platform) : message;
}

/** Server messages are diagnostics. Only localized text belongs in the app. */
export function errorText(t, error, platform = '') {
  const { code, details, fields } = error ?? {};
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
