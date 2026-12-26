import { useMemo } from 'react';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { Dialog } from '../../components/overlay.jsx';
import { METRICS } from './nightLayout.js';
import s from './DaysDialog.module.css';

/** The same days as a table: the latest first, by month, with the sums of each month. */
export function DaysDialog({ open, onClose, days }) {
  const t = useT();
  return (
    <Dialog open={open} onClose={onClose} title={t('stats.table')} size="lg" className={s.dialog}>
      <Days days={days} />
    </Dialog>
  );
}

function Days({ days }) {
  const t = useT();
  const fmt = useFormat();
  const show = { bytes: fmt.bytes, seconds: fmt.span };          // everything else is a plain number: the column says of what
  const months = useMemo(() => {
    const out = new Map();
    for (const d of [...days].reverse()) {
      const key = d.day.slice(0, 7), month = out.get(key) ?? { key, days: [], sum: Object.fromEntries(METRICS.map((m) => [m, 0])), total: d.total.posts };
      out.set(key, month);
      for (const m of METRICS) month.sum[m] += d[m];
      if (METRICS.some((m) => d[m])) month.days.push(d);
    }
    return [...out.values()];
  }, [days]);
  const cells = (row, total) => [...METRICS.map((m) => <td key={m} data-col={m}>{row[m] ? (show[m] ?? fmt.number)(row[m]) : ''}</td>), <td key="total" data-col="total">{fmt.number(total)}</td>];
  return (
    <table className={`${s.table} num`}>
      <thead><tr><th scope="col">{t('stats.date')}</th>{METRICS.map((m) => <th key={m} scope="col" data-col={m}>{t(`stats.metrics.${m}`)}</th>)}<th scope="col" data-col="total">{t('stats.allPosts')}</th></tr></thead>
      {months.map((month) => (
        <tbody key={month.key}>
          <tr className={s.month}><th scope="rowgroup">{fmt.month(new Date(`${month.key}-01T12:00`))}</th>{cells(month.sum, month.total)}</tr>
          {month.days.map((d) => <tr key={d.day}><th scope="row">{fmt.dateSmart(d.day)}</th>{cells(d, d.total.posts)}</tr>)}
        </tbody>
      ))}
    </table>
  );
}
