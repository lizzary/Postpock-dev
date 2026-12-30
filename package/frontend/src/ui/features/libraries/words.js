import { errorText } from '../../../i18n/errors.js';

/** Why a library cannot be opened. reason: see `problem` of a library */
export function reasonText(t, reason) {
  const key = 'libraries.reasons.' + reason, message = t(key);
  return message === key ? t('libraries.reasons.unavailable') : message;
}

/** Why a folder could not be added or opened. error: as storageActions tell it · libraries: those that are open */
export function refusal(t, error, libraries) {
  const { reason, same } = error.details ?? {};
  if (same) {
    const { name } = libraries.find((l) => l.id === same.databaseId) ?? {}, names = same.names.join(t('common.and'));
    return t(same.count > same.names.length ? 'libraries.sameMore' : 'libraries.same', { names, n: same.count, library: name ?? '' });
  }
  return reason ? reasonText(t, reason) : errorText(t, error);
}
