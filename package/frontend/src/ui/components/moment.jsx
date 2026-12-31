import { useFormat } from '../lib/format.js';
import s from './moment.module.css';

/**
 * A moment of a video or a recording, as notes show it on the time line of the lightbox: a small flag with the time on
 * it. On a picture it stands on the lower edge, 6 px under it. at: seconds
 */
export function MomentFlag({ at, className = '' }) {
  const fmt = useFormat();
  return <span className={`${s.flag} num ${className}`}>{fmt.duration(at)}</span>;
}
