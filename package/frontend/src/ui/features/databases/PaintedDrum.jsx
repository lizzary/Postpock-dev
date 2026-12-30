import { useEffect, useRef, useState } from 'react';
import { useSettings } from '../../../bridge/index.js';
import { Painted } from '../../art/land/Painted.jsx';
import { DRUM } from '../../art/land/drums.js';
import { hash } from '../../art/starry/engine.js';
import s from './PaintedDrum.module.css';

const { ratio, side, top, foot } = DRUM;

/** What it is painted with depends on where it stands: a place marked data-night is dark in both themes. */
function useInks(box, slot) {
  const { theme } = useSettings();
  const [inks, setInks] = useState(null);
  // after the theme has been put on the page
  useEffect(() => {
    const css = getComputedStyle(box.current), of = (name) => css.getPropertyValue(name).trim();
    setInks({ colour: of(`--database-${slot}`), shade: of('--shade'), dusk: Number(of('--dusk')) });
  }, [box, slot, theme]);
  return inks;
}

/** The same shape in plain colour, which is there before it is painted, or as an outline: a lid and two bands, each a third of the height. */
function Shape({ w, className, children }) {
  const rx = w / 2, ry = (w * ratio) / 6, arc = (y) => `A${rx} ${ry} 0 0 0 ${w} ${y * ry}`;
  return (
    <svg className={`${s.shape} ${className ?? ''}`} width={w} height={6 * ry} viewBox={`0 0 ${w} ${6 * ry}`}>
      <path d={`M0 ${ry}V${5 * ry}${arc(5)}V${ry}`} />
      <ellipse className={s.lid} cx={rx} cy={ry} rx={rx} ry={ry} />
      {children ?? <path className={s.seam} d={`M0 ${3 * ry}${arc(3)}`} />}
    </svg>
  );
}

/** A database as a painted cylinder, w px wide and a little higher than that. One that cannot be opened is only an outline. rank: see Painted */
export function PaintedDrum({ database: { id, path, slot, available }, w, rank = 1, className }) {
  const box = useRef(null), inks = useInks(box, slot);
  return (
    <span ref={box} className={`${s.drum} ${className ?? ''}`} style={{ width: w, height: w * ratio, '--tone': `var(--database-${slot})` }} data-drum={id} aria-hidden="true">
      <Shape w={w} className={available ? undefined : s.outline} />
      {available && inks && (
        <Painted w={w * (1 + 2 * side)} h={w * (ratio + top + foot)} rank={rank} job={{ type: 'drum', w, seed: hash(id || path) % 997, ...inks }} className={s.painted} style={{ left: -w * side, top: -w * top }} />
      )}
    </span>
  );
}

/** The place of one that is not there yet. */
export function NoDrum({ w, className }) {
  const x = w / 2, y = (w * ratio * 3.9) / 6, r = w * 0.11;
  return <span className={`${s.drum} ${className ?? ''}`} style={{ width: w, height: w * ratio }} aria-hidden="true"><Shape w={w} className={s.outline}><path className={s.plus} d={`M${x} ${y - r}v${2 * r}M${x - r} ${y}h${2 * r}`} /></Shape></span>;
}
