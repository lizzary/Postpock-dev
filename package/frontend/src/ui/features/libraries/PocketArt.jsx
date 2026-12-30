import { Avatar } from '../../components/media.jsx';
import s from './PocketArt.module.css';

/** The moon of the PostPock mark. It is in the pocket of the primary library. */
export const Moon = ({ size = 26, className, ref }) => (
  <svg ref={ref} viewBox="0 0 26 26" width={size} height={size} className={`${s.moon} ${className ?? ''}`} aria-hidden="true">
    <path d="M14.6 1.4a11.4 11.4 0 1 0 9.2 18.2 9.3 9.3 0 1 1-9.2-18.2Z" />
  </svg>
);

/**
 * A library as a pocket, with some of its authors looking out. faces: see api.library.contents · empty: the place for one
 * that is not there yet · children: what is in it as well
 */
export function PocketArt({ library, faces = [], empty, children }) {
  const off = library && !library.available;
  return (
    <span className={s.art} data-off={off || empty} style={library && { '--cloth': `var(--library-${library.slot})` }} aria-hidden="true">
      {children}
      {!off && faces.length > 0 && <span className={s.faces}>{faces.map((a) => <Avatar key={a.id} src={a.avatar} name={a.name} size={30} className={s.face} />)}</span>}
      <svg className={s.front} viewBox="0 0 76 48">
        <path className={s.cloth} d="M2 5a3 3 0 0 1 3-3h66a3 3 0 0 1 3 3v12a29 29 0 0 1-29 29H31A29 29 0 0 1 2 17Z" />
        {!empty && <path className={s.stitch} d="M8.5 9.5h59" />}
        {empty && <path className={s.plus} d="M38 17v14M31 24h14" />}
      </svg>
    </span>
  );
}
