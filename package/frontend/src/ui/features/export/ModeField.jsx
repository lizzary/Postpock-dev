import { useT } from '../../../i18n/index.jsx';
import s from './ModeField.module.css';

const MODES = [['posts', PostArt], ['files', FilesArt]];

/** What goes into the archive: 'posts' to read, with everything in them, or only their 'files'. Each shows what comes out of it. */
export function ModeField({ value, onChange }) {
  const t = useT();
  return (
    <div className={s.modes} role="radiogroup" aria-label={t('export.what')}>
      {MODES.map(([mode, Art]) => (
        <button key={mode} type="button" role="radio" aria-checked={value === mode} className={s.mode} onClick={() => onChange(mode)}>
          <Art />
          <b>{t(`export.modes.${mode}.name`)}</b>
          <span>{t(`export.modes.${mode}.has`)}</span>
        </button>
      ))}
    </div>
  );
}

const Picture = ({ w = 32, h = 22 }) => (
  <>
    <rect width={w} height={h} rx="2.4" className={s.image} />
    <circle cx={w * 0.72} cy={h * 0.33} r="2.5" className={s.light} />
    <path d={`M0 ${h * 0.86}l${w * 0.3}-${h * 0.36} ${w * 0.22} ${h * 0.24} ${w * 0.16}-${h * 0.15}L${w} ${h * 0.86}V${h - 2.4}a2.4 2.4 0 0 1-2.4 2.4H2.4A2.4 2.4 0 0 1 0 ${h - 2.4}Z`} className={s.light} opacity=".72" />
  </>
);
const Film = () => (
  <>
    <rect width="28" height="20" rx="2.4" className={s.video} />
    <path d="M11.4 6.2v7.6a.6.6 0 0 0 .9.5l6-3.8a.6.6 0 0 0 0-1l-6-3.8a.6.6 0 0 0-.9.5Z" className={s.light} />
  </>
);
const Archive = () => (
  <>
    <rect width="26" height="20" rx="2.4" className={s.archive} />
    <path d="M13 0v9" className={s.zip} />
    <rect x="10.6" y="9.6" width="4.8" height="5" rx="1.2" className={s.light} />
  </>
);

/** A page with its picture in it, and what it links to beside it, tied to its lines. */
function PostArt() {
  return (
    <svg viewBox="0 0 132 68" className={s.art} aria-hidden="true">
      <path d="M62 43.5c12 0 12-19 24-19M58 53.5c12 0 14-5 28-5" className={s.thread} />
      <g className={s.behind}>
        <g transform="translate(84 12)"><Film /></g>
        <g transform="translate(84 39)"><Archive /></g>
      </g>
      <g transform="translate(26 5)">
        <rect width="46" height="58" rx="3" className={s.page} />
        <rect x="7" y="7" width="20" height="3.4" rx="1.7" className={s.title} />
        <g transform="translate(7 14.5)"><Picture h={18} /></g>
        <path d="M8 38.5h28M8 43.5h22M8 48.5h24" className={s.lines} />
      </g>
    </svg>
  );
}

/** The same files, on their own. */
function FilesArt() {
  return (
    <svg viewBox="0 0 132 68" className={s.art} aria-hidden="true">
      <g className={s.loose} style={{ '--x': '-29px', '--r': '-9deg' }}><g transform="translate(50 24)"><Picture h={24} /></g></g>
      <g className={s.loose} style={{ '--x': '29px', '--r': '8deg' }}><g transform="translate(53 25)"><Archive /></g></g>
      <g className={s.loose} style={{ '--y': '-7px', '--r': '-2deg' }}><g transform="translate(52 24)"><Film /></g></g>
    </svg>
  );
}
