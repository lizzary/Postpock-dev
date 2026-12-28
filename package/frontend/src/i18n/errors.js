/** Server messages are diagnostics. Only localized text belongs in the app. */
export function errorText(t, error, platform = '') {
  const { code, details, fields } = error ?? {};
  const params = { platform, n: details?.retryAfter ?? 0 };
  const keys = [
    details?.reason && 'api.' + details.reason,
    fields?.includes('password') && code === 'invalid' && 'api.password',
    'api.' + code, 'tasks.errors.' + code, 'api.internal',
  ];
  for (const key of keys) {
    if (!key) continue;
    const message = t(key, params);
    if (message !== key) return message;
  }
}
