import { useDatabases, useSettings } from '../../../bridge/index.js';
import { errorText } from '../../../i18n/errors.js';
import { useT } from '../../../i18n/index.jsx';

/** That a database cannot be opened, in a few words. */
export const goneText = (t, { name, needs }) => t(needs ? 'databases.needsUpdate' : 'databases.missing', { name });

/** Why databases cannot be opened. of(database): one of those that belong together · refusal(error): a folder that was chosen; error: as storageActions tell it */
export function useReasons() {
  const t = useT();
  const { list } = useDatabases(), { version: current } = useSettings();
  const say = (reason, version) => {
    if (reason === 'databaseVersion') return t('databases.reasons.version.' + (version?.reason ?? 'unknown'), { found: version?.found, version: current });
    const key = 'databases.reasons.' + reason, message = t(key);
    return message === key ? t('databases.reasons.unavailable') : message;
  };
  return {
    of: ({ problem, version }) => say(problem, version),
    refusal(error) {
      const { reason, version, same } = error.details ?? {};
      if (same) {
        const { name } = list.find((d) => d.id === same.databaseId) ?? {}, names = same.names.join(t('common.and'));
        return t(same.count > same.names.length ? 'databases.sameMore' : 'databases.same', { names, n: same.count, database: name ?? '' });
      }
      return reason ? say(reason, version) : errorText(t, error);
    },
  };
}
