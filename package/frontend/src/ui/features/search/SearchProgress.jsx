import { useT } from '../../../i18n/index.jsx';
import { errorText } from '../../../i18n/errors.js';
import { useFormat } from '../../lib/format.js';
import { Icon } from '../../icons/Icon.jsx';
import s from './SearchProgress.module.css';

const ICON = { words: 'text', meaning: 'fuzzy', scenes: 'image', picture: 'image-search' };
/** Is a way to search through, whatever came of it? */
export const isOver = (way) => way.state === 'done' || way.state === 'failed';

const GAP = 0.34;                // radians between two parts of the ring
function arc(i, n) {
  if (n === 1) return 'M18 2.5a15.5 15.5 0 1 1 0 31a15.5 15.5 0 1 1 0 -31';
  const at = (a) => `${(18 + 15.5 * Math.sin(a)).toFixed(2)} ${(18 - 15.5 * Math.cos(a)).toFixed(2)}`, whole = (Math.PI * 2) / n;
  return `M${at(i * whole + GAP / 2)}A15.5 15.5 0 ${whole - GAP > Math.PI ? 1 : 0} 1 ${at((i + 1) * whole - GAP / 2)}`;
}
/**
 * The magnifier of a search box. While something is searched for there is a ring around it, in as many parts as there are
 * ways to search: a part closes when its way is done, and once all of them are the ring lets go.
 */
export function SearchMark({ ways, size = 21, className = '' }) {
  return (
    <span className={`${s.mark} ${className}`} style={{ '--size': `${size}px` }} data-many={ways.length > 1} data-busy={ways.some((w) => !isOver(w))}>
      <svg viewBox="0 0 36 36" aria-hidden="true">
        {ways.map((w, i) => <g key={w.id} data-state={w.state}><path d={arc(i, ways.length)} /><path d={arc(i, ways.length)} pathLength="1" /></g>)}
      </svg>
      <Icon name="search" size={size} />
    </span>
  );
}

/**
 * The lower edge of a search box: a line with a stretch for every way to search. A star runs along it until the way is
 * done; when all of them are, the stretches join up again. With more than one way each says its name, and what it has found
 * (found: null when that cannot be told · repeated: only what others have found as well).
 * onGo(id): lead to what a way has found
 */
export function SearchLanes({ ways, onGo, className = '' }) {
  const t = useT();
  const fmt = useFormat();
  const says = ({ id, state, found, repeated }) => (state !== 'done' ? t(`search.states.${state}`) : found ? t(`search.found.${id}`, { n: fmt.number(found) }) : found === 0 && t(`search.states.${repeated ? 'repeated' : 'none'}`));
  return (
    <div className={`${s.lanes} ${className}`} data-many={ways.length > 1} data-busy={ways.some((w) => !isOver(w))}>
      {(ways.length ? ways : [{ id: 'none' }]).map((w) => {
        const text = <><Icon name={ICON[w.id]} size={13} /><b>{t(`search.ways.${w.id}`)}</b><span className="num">{says(w)}</span></>;
        return (
          <div key={w.id} className={s.lane} data-state={w.state} title={w.state === 'failed' && w.code ? errorText(t, w) : undefined}>
            {ways.length > 1 && <div className={s.text}>{onGo && w.found ? <button type="button" onClick={() => onGo(w.id)}>{text}</button> : <p>{text}</p>}</div>}
            <span className={s.track} aria-hidden="true"><i /></span>
          </div>
        );
      })}
    </div>
  );
}
