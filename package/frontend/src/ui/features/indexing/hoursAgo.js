import { useEffect, useState } from 'react';
import { useT } from '../../../i18n/index.jsx';

/** Hours that have passed since a moment (Infinity if it never came), kept up to date while it is on screen. */
export function useHoursSince(at) {
  const [now, setNow] = useState(Date.now);
  useEffect(() => { setNow(Date.now()); const id = setInterval(() => setNow(Date.now()), 20_000); return () => clearInterval(id); }, [at]);
  return at ? Math.max(0, (now - Date.parse(at)) / 3_600_000) : Infinity;
}

/** "31 hours ago": always in hours, since that is what the rule about the last index counts in. */
export function useHoursAgo(at) {
  const t = useT();
  const h = useHoursSince(at);
  return h < 1 ? t('indexing.underAnHour') : t('indexing.hoursAgo', { n: Math.floor(h) });
}
