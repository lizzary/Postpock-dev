import { mcpKey } from '../../../bridge/index.js';

const { LEVELS, LOOK, PERMISSIONS } = mcpKey;
/** How far a tooth reaches: not at all, looking, changing something, and deleting it. */
const reach = (permissions, level) => {
  const has = (p) => !!permissions[level]?.[p];
  return has('delete') ? 3 : PERMISSIONS[level].some((p) => p !== LOOK[level] && has(p)) ? 2 : has(LOOK[level]) ? 1 : 0;
};

/** A key that is cut the way it can be used: a tooth for platforms, authors and posts, the longer the more it may do there. */
export function KeyShape({ permissions, width = 30 }) {
  return (
    <svg viewBox="0 0 40 24" width={width} height={width * 0.6} fill="none" stroke="currentColor" strokeWidth="2.3" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <circle cx="8.2" cy="9.4" r="5.6" /><path d="M13.8 9.4h23.4" />
      {LEVELS.map((level, i) => <path key={level} d="M0 0v10.6" style={{ transform: `translate(${21.2 + i * 7.4}px, 9.4px) scaleY(${[0, 0.36, 0.68, 1][reach(permissions, level)]})`, transition: 'transform 420ms var(--ease-back)' }} vectorEffect="non-scaling-stroke" opacity={reach(permissions, level) ? 1 : 0} />)}
    </svg>
  );
}
