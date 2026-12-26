import { useMemo } from 'react';
import { resolveArt } from '../../art/banners/banners.js';
import { Icon } from '../../icons/Icon.jsx';
import s from './Record.module.css';

const R = 200;
/** Strokes that wind outwards like the sky of the home page: the grooves of the record. */
function grooves() {
  const out = [];
  for (let ring = 0; ring < 15; ring++) {
    const r = 66 + ring * 8.4, n = Math.round(r / 7.2), tone = ring % 5 === 2 ? 'light' : ring % 3 === 0 ? 'mid' : 'deep';
    for (let k = 0; k < n; k++) {
      const chance = Math.abs(Math.sin(ring * 12.9 + k * 78.2) * 43758.5) % 1, from = ((k + chance * 0.35) / n) * Math.PI * 2 + ring * 0.6, to = from + (Math.PI * 2 / n) * (0.62 + chance * 0.26), q = r + (chance - 0.5) * 3;
      const at = (a, d) => `${(R + Math.cos(a) * d).toFixed(1)} ${(R + Math.sin(a) * d).toFixed(1)}`;
      out.push({ d: `M${at(from, q)}A${q.toFixed(1)} ${q.toFixed(1)} 0 0 1 ${at(to, q + 3.4)}`, tone: chance > 0.93 ? 'gold' : tone });
    }
  }
  return ['deep', 'mid', 'light', 'gold'].map((tone) => [tone, out.filter((x) => x.tone === tone).map((x) => x.d).join('')]);
}

/** A recording: its cover as a sleeve, and the record that looks out of it, further while it is played. held: it stands still under a hand */
export function Record({ cover, playing, held }) {
  const rings = useMemo(grooves, []);
  return (
    <div className={s.record} data-playing={playing} data-held={held}>
      <div className={s.disc}>
        <svg viewBox="0 0 400 400" aria-hidden="true">
          <circle cx={R} cy={R} r="198" className={s.ground} />
          {rings.map(([tone, d]) => <path key={tone} d={d} className={s[tone]} />)}
        </svg>
        <span className={s.label}>{cover && <img src={resolveArt(cover)} alt="" draggable={false} />}</span>
      </div>
      <div className={s.cover}>{cover ? <img src={resolveArt(cover)} alt="" draggable={false} /> : <Icon name="audio" size={72} />}</div>
    </div>
  );
}
