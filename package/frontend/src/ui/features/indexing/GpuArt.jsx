// The graphics card on the night band of the GPU page: a line drawing whose parts are filled in as the checks pass.
import s from './GpuPane.module.css';

const BLADES = Array.from({ length: 9 }, (_, i) => i * 40);

function Fan({ x, y, lit, busy }) {
  return (
    <g className={s.part} data-lit={lit} data-busy={busy} transform={`translate(${x} ${y})`}>
      <circle r="31" />
      <g className={s.blades}>{BLADES.map((a) => <path key={a} d="M1-7.5C8-13 11.5-20.5 7.5-27.5" transform={`rotate(${a})`} />)}</g>
      <circle r="6.5" className={s.hub} />
    </g>
  );
}

/** on: { card, cuda, cudnn, components } — what is there; busy: the one being looked at; running: the card is in use */
export function GpuArt({ on, busy, running }) {
  return (
    <svg className={s.art} viewBox="0 0 360 168" aria-hidden="true" data-running={running}>
      <defs>
        <radialGradient id="ppg-glow"><stop offset="0" stopColor="#f1d35a" stopOpacity=".32" /><stop offset="1" stopColor="#f1d35a" stopOpacity="0" /></radialGradient>
      </defs>
      <ellipse className={s.glow} cx="184" cy="84" rx="176" ry="82" fill="url(#ppg-glow)" />
      <g className={s.part} data-lit={on.card} data-busy={busy === 'card'}>
        <path d="M36 22v124M36 22h12M36 146h-9" />
        <rect x="48" y="38" width="272" height="88" rx="10" />
        <path d="M166 38l12 14v60l-12 14M202 38l-12 14v60l12 14" className={s.fine} />
        <path d="M62 50v64M306 50v64" className={s.fine} />
      </g>
      <Fan x={117} y={82} lit={on.cuda} busy={busy === 'cuda'} />
      <Fan x={251} y={82} lit={on.cudnn} busy={busy === 'cudnn'} />
      <g className={`${s.part} ${s.gold}`} data-lit={on.components} data-busy={busy === 'components'}>
        <path d="M88 126v13h104v-13" />
        <path d="M98 130v6M108 130v6M118 130v6M128 130v6M138 130v6M148 130v6M158 130v6M168 130v6M178 130v6" />
        <path d="M272 38v-9h26v9M280 29v-6M290 29v-6" />
      </g>
      {[[336, 34, 7], [20, 66, 4.5], [344, 122, 3.5]].map(([x, y, r]) => (
        <path key={x} className={s.star} d={`M${x} ${y - r}c${r * 0.1} ${r * 0.62} ${r * 0.28} ${r * 0.84} ${r} ${r}c${-r * 0.72} ${r * 0.16} ${-r * 0.9} ${r * 0.38} ${-r} ${r}c${-r * 0.1} ${-r * 0.62} ${-r * 0.28} ${-r * 0.84} ${-r} ${-r}c${r * 0.72} ${-r * 0.16} ${r * 0.9} ${-r * 0.38} ${r} ${-r}Z`} />
      ))}
    </svg>
  );
}
