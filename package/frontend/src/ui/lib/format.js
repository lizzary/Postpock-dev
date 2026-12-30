// Locale-aware presentation of dates, sizes and numbers.
import { useI18n } from '../../i18n/index.jsx';

const parse = (iso) => (iso ? new Date(iso.length <= 10 ? `${iso}T00:00` : iso) : null);
// Calendar dates belong to the database's time zone. Durations still use instants.
const calendarDate = (iso) => parse(typeof iso === 'string' ? iso.slice(0, 10) : iso);
const UNITS = ['B', 'KB', 'MB', 'GB', 'TB'];

export function makeFormat(lang, t) {
  const loc = lang === 'zh-CN' ? 'zh-CN' : 'en';
  const dLong = new Intl.DateTimeFormat(loc, { year: 'numeric', month: 'long', day: 'numeric' });
  const dShort = new Intl.DateTimeFormat(loc, { month: 'short', day: 'numeric' });
  const dMedium = new Intl.DateTimeFormat(loc, { year: 'numeric', month: 'short', day: 'numeric' });
  const dMonth = new Intl.DateTimeFormat(loc, { year: 'numeric', month: 'long' });
  const dMonthShort = new Intl.DateTimeFormat(loc, { month: 'short' });
  const dYear = new Intl.DateTimeFormat(loc, { year: 'numeric' });
  const dDay = new Intl.DateTimeFormat(loc, { year: 'numeric', month: 'long', day: 'numeric', weekday: 'long' });
  const dTime = new Intl.DateTimeFormat(loc, { hour: '2-digit', minute: '2-digit', hour12: false });
  const dNum = new Intl.DateTimeFormat(loc, { year: 'numeric', month: '2-digit', day: '2-digit' });
  const num = new Intl.NumberFormat(loc);
  const share = [0, 1].map((digits) => new Intl.NumberFormat(loc, { style: 'percent', maximumFractionDigits: digits }));
  const rel = new Intl.RelativeTimeFormat(loc, { numeric: 'auto' });
  const thisYear = new Date().getFullYear();
  const dateSmart = (iso) => {
    const d = calendarDate(iso);
    return d ? (d.getFullYear() === thisYear ? dShort.format(d) : dLong.format(d)) : '';
  };
  return {
    date: (iso) => (iso ? dLong.format(calendarDate(iso)) : ''),
    /** Short when it is this year. */
    dateSmart,
    /** From one day to another, or a single one, in as few letters as possible. The years only when they are not this one. */
    range: (from, to) => {
      const days = [from, to].map(calendarDate);
      return (days.every((d) => d.getFullYear() === thisYear) ? dShort : dMedium).formatRange(...days);
    },
    month: (d) => dMonth.format(d),
    monthShort: (d) => dMonthShort.format(d),
    year: (d) => dYear.format(d),
    /** With the day of the week. */
    dayName: (iso) => (iso ? dDay.format(calendarDate(iso)) : ''),
    time: (iso) => (iso ? dTime.format(parse(iso)) : ''),
    dateNum: (iso) => (iso ? dNum.format(calendarDate(iso)) : ''),
    dateTime: (iso) => (iso ? `${dLong.format(parse(iso))} ${dTime.format(parse(iso))}` : ''),
    relative: (iso) => {
      const d = parse(iso);
      if (!d) return '';
      const s = (d.getTime() - Date.now()) / 1000, a = Math.abs(s);
      if (a < 45) return t('time.justNow');
      if (a < 3600) return rel.format(Math.round(s / 60), 'minute');
      if (a < 86400) return rel.format(Math.round(s / 3600), 'hour');
      if (a < 86400 * 7) return rel.format(Math.round(s / 86400), 'day');
      return dateSmart(iso);
    },
    bytes: (n) => {
      if (!n) return '0 B';
      let i = 0, v = n;
      while (v >= 1024 && i < UNITS.length - 1) { v /= 1024; i++; }
      return `${v >= 100 || i === 0 ? Math.round(v) : v.toFixed(1)} ${UNITS[i]}`;
    },
    number: (n) => num.format(n),
    /** A share, 0–1: with a decimal while it is small. */
    percent: (n) => (n > 0 && n < 0.001 ? `< ${share[1].format(0.001)}` : share[n < 0.0995 ? 1 : 0].format(n)),
    /** A length of time in hours and minutes; from 100 hours on, only hours. */
    span: (sec) => {
      const m = Math.round(sec / 60), h = Math.floor(m / 60), minutes = (n) => t('time.minutes', { n });
      if (!h) return minutes(!m && sec ? '< 1' : m);
      const hours = t('time.hours', { n: num.format(h) });
      return h >= 100 || !(m % 60) ? hours : `${hours} ${minutes(m % 60)}`;
    },
    duration: (sec) => {
      if (!Number.isFinite(sec)) return '0:00';
      const m = Math.floor(sec / 60), s = Math.floor(sec % 60);
      return `${m}:${String(s).padStart(2, '0')}`;
    },
  };
}

const made = new WeakMap();        // the words of a language → its formats; they take time to make, so all components share them
export function useFormat() {
  const { lang, t } = useI18n();
  if (!made.has(t)) made.set(t, makeFormat(lang, t));
  return made.get(t);
}

/** Local calendar day "YYYY-MM-DD". */
export const dayKey = (d) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
