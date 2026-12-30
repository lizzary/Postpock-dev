import { errorText } from '../../../i18n/errors.js';

/** Why a database cannot be opened. reason: see `problem` of a database */
export function reasonText(t, reason) {
  const key = 'databases.reasons.' + reason, message = t(key);
  return message === key ? t('databases.reasons.unavailable') : message;
}

/** Why a folder could not be added or opened. error: as storageActions tell it · databases: those that are open */
export function refusal(t, error, databases) {
  const { reason, same } = error.details ?? {};
  if (same) {
    const { name } = databases.find((d) => d.id === same.databaseId) ?? {}, names = same.names.join(t('common.and'));
    return t(same.count > same.names.length ? 'databases.sameMore' : 'databases.same', { names, n: same.count, database: name ?? '' });
  }
  return reason ? reasonText(t, reason) : errorText(t, error);
}
