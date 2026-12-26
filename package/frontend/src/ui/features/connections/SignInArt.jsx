import { useId } from 'react';
import { useFormat } from '../../lib/format.js';
import { LogoMark } from '../../icons/Logo.jsx';
import s from './SignInArt.module.css';

const THREAD = 'M64 47C118 94 184 4 246 13C290 19 310 25 310 47';
const SEWN = { account: 0.32, done: 1 };
/** How much of the thread is sewn. How long the list of authors is shows only at its end: each one brings it a little closer. */
const sewn = (phase, found) => (phase === 'authors' ? 0.42 + 0.38 * (1 - Math.exp(-found / 24)) : SEWN[phase] ?? 0);
const STARS = [[24, 14, 0.9], [128, 18, 1], [152, 74, 0.8], [196, 62, 1], [226, 80, 0.7], [262, 58, 0.9], [346, 16, 0.8], [338, 74, 0.9]];

/**
 * How far a sign-in is: the window somebody signs in in folds up into a star, and that sews its way into the pocket. With
 * it goes the number of authors that were read.
 * phase: 'awaiting' | 'closing' | 'blocked' | 'account' | 'authors' | 'done' · color: that of the platform ·
 * found: authors read so far · opened: the how manieth window this is
 */
export function SignInArt({ phase, color, found, opened }) {
  const id = useId();
  const fmt = useFormat();
  return (
    <svg className={s.art} viewBox="0 0 364 92" data-phase={phase} style={{ '--platform': color, '--p': sewn(phase, found) }} aria-hidden="true">
      <mask id={id} maskUnits="userSpaceOnUse" x="0" y="0" width="364" height="92"><path className={s.drawn} d={THREAD} pathLength="1" /></mask>
      <g fill="#f6f0de" opacity="0.4">{STARS.map(([x, y, r]) => <circle key={x} cx={x} cy={y} r={r} />)}</g>
      <path className={s.thread} d={THREAD} />
      <g mask={`url(#${id})`}><path className={`${s.thread} ${s.sewn}`} d={THREAD} /></g>
      <g className={s.star} style={{ offsetPath: `path('${THREAD}')` }}><path d="M0-8C.9-2.8 2.8-.9 8 0 2.8.9.9 2.8 0 8-.9 2.8-2.8.9-8 0-2.8-.9-.9-2.8 0-8Z" />{phase === 'authors' && <text className="num" y="23">{fmt.number(found)}</text>}</g>
      <g className={s.window}>
        <g key={opened} className={s.opening}>
          <rect className={s.sheet} x="24" y="18" width="80" height="58" rx="5" />
          <path className={s.bar} d="M24 23a5 5 0 0 1 5-5h70a5 5 0 0 1 5 5v8H24Z" />
          <circle cx="31" cy="24.5" r="1.5" /><circle cx="36.5" cy="24.5" r="1.5" />
          <g className={s.form}>
            <circle cx="64" cy="40.5" r="4.2" />
            <rect x="42" y="49" width="44" height="7.5" rx="2" /><path className={s.caret} d="M45.6 51v3.5" />
            <rect x="42" y="60.5" width="44" height="7.5" rx="2" />
          </g>
          <g className={s.shut}><circle cx="96" cy="24.5" r="4.6" /><path d="m94.3 22.8 3.4 3.4m0-3.4-3.4 3.4" /></g>
        </g>
      </g>
      <g transform="translate(280 23)"><LogoMark size={62} className={s.pocket} /></g>
    </svg>
  );
}
