import { useMemo } from 'react';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';

/** → (what, n) => "1,970 posts", "155 authors", "1.2 GB": the same in a sentence, where nothing else says what it is of. */
export function useCount() {
  const t = useT();
  const fmt = useFormat();
  return useMemo(() => (what, n) => (what === 'bytes' ? fmt.bytes(n) : t(`stats.count.${what}`, { n: fmt.number(n) })), [t, fmt]);
}
/** → (metric, n) => "47 posts", "3 h 12 min", "1.2 GB": an amount of what the statistics count, with its unit. */
export function useAmount() {
  const t = useT();
  const fmt = useFormat();
  return useMemo(() => (metric, n) => (metric === 'bytes' ? fmt.bytes(n) : metric === 'seconds' ? fmt.span(n) : t(`stats.amount.${metric}`, { n: fmt.number(n) })), [t, fmt]);
}
