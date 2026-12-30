// Which library something is in. Every library has a pocket in a colour of its own, the same everywhere; what says so is
// only there while several are open. With one it goes without saying.
import { useMemo } from 'react';
import { useLibraries, useLibraryOf } from '../../bridge/index.js';
import { useT } from '../../i18n/index.jsx';
import { Select } from './controls.jsx';
import s from './library.module.css';

const colour = (library) => ({ '--cloth': `var(--library-${library.slot})` });

/** The pocket of a library, small enough to stand in a line of text. One that cannot be opened is only an outline. */
export function Pocket({ library, size = 14, className = '', ...rest }) {
  return (
    <svg viewBox="0 0 16 16" width={size} height={size} className={`${s.pocket} ${className}`} data-off={!library.available} style={colour(library)} aria-hidden="true" {...rest}>
      <path className={s.cloth} d="M1.5 2.9c0-.6.4-1 1-1h11c.6 0 1 .4 1 1v5.2a6.5 6.5 0 0 1-13 0Z" />
      <path className={s.stitch} d="M3.9 4.8h8.2" />
    </svg>
  );
}

/** Only the pocket, where there is no room for the name. id: the databaseId of an author, a post, a task … */
export function LibraryMark({ id, size, className }) {
  const library = useLibraryOf(id);
  return library ? <span className={`${s.mark} ${className ?? ''}`} title={library.name} role="img" aria-label={library.name}><Pocket library={library} size={size} /></span> : null;
}

export function LibraryTag({ id, className }) {
  const library = useLibraryOf(id);
  return library ? <span className={`${s.tag} ${className ?? ''}`} title={library.path}><Pocket library={library} /><span>{library.name}</span></span> : null;
}

/** → (text, id): the text, and which library it is about while there are several: "X · Archive". For messages. */
export function useWithLibrary() {
  const { list, several } = useLibraries();
  return (text, id) => { const library = several && list.find((l) => l.id === id); return library ? `${text} · ${library.name}` : text; };
}

/** One of the libraries that can be used right now. all: also none in particular (null) */
export function LibrarySelect({ value, onChange, all, ...rest }) {
  const t = useT();
  const { list } = useLibraries();
  const options = useMemo(() => [
    ...(all ? [{ value: null, label: t('libraries.all'), icon: 'libraries' }] : []),
    ...list.filter((l) => l.available).map((l) => ({ value: l.id, label: l.name, mark: <Pocket library={l} size={16} className={s.option} /> })),
  ], [all, list, t]);
  return <Select value={value} onChange={onChange} options={options} label={t('libraries.title')} {...rest} />;
}
