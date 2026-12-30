// Which database something is in. Every database has a colour of its own, the same everywhere; what says so is only there
// while several are open. With one it goes without saying.
import { useMemo } from 'react';
import { useDatabaseOf, useDatabases } from '../../bridge/index.js';
import { useT } from '../../i18n/index.jsx';
import { Select } from './controls.jsx';
import s from './database.module.css';

/** A database as a cylinder in its colour, of three equal parts like the icon, small enough to stand in a line of text. One that cannot be opened is only an outline. */
export function Drum({ database, size = 14, className = '', ...rest }) {
  return (
    <svg viewBox="0 0 16 16" width={size} height={size} className={`${s.drum} ${className}`} data-off={!database.available} style={{ '--tone': `var(--database-${database.slot})` }} aria-hidden="true" {...rest}>
      <ellipse className={s.lid} cx="8" cy="3.2" rx="5.7" ry="1.85" />
      {database.available
        ? <><path d="M2.3 4.4a5.7 1.85 0 0 0 11.4 0V8a5.7 1.85 0 0 1-11.4 0Z" /><path d="M2.3 9.2a5.7 1.85 0 0 0 11.4 0v3.6a5.7 1.85 0 0 1-11.4 0Z" /></>
        : <path d="M2.3 3.2v9.6a5.7 1.85 0 0 0 11.4 0V3.2" />}
    </svg>
  );
}

/** Only the cylinder, where there is no room for the name. id: the databaseId of an author, a post, a task … */
export function DatabaseMark({ id, size, className }) {
  const database = useDatabaseOf(id);
  return database ? <span className={`${s.mark} ${className ?? ''}`} title={database.name} role="img" aria-label={database.name}><Drum database={database} size={size} /></span> : null;
}

export function DatabaseTag({ id, className }) {
  const database = useDatabaseOf(id);
  return database ? <span className={`${s.tag} ${className ?? ''}`} title={database.path}><Drum database={database} /><span>{database.name}</span></span> : null;
}

/** One of the databases that can be used right now. all: also none in particular (null) */
export function DatabaseSelect({ value, onChange, all, ...rest }) {
  const t = useT();
  const { list } = useDatabases();
  const options = useMemo(() => [
    ...(all ? [{ value: null, label: t('databases.all'), icon: 'database' }] : []),
    ...list.filter((d) => d.available).map((d) => ({ value: d.id, label: d.name, mark: <Drum database={d} size={16} /> })),
  ], [all, list, t]);
  return <Select value={value} onChange={onChange} options={options} label={t('databases.title')} {...rest} />;
}
