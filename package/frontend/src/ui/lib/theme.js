import { flushSync } from 'react-dom';
import { settingsActions } from '../../bridge/index.js';
import { calm } from './motion.js';

/** Change the theme ('light' | 'dark'), with a circle that grows from where it was asked for: an element, or { x, y }. */
export function switchTheme(theme, from) {
  settingsActions.update({ theme });
  const apply = () => { document.documentElement.dataset.theme = theme; };
  if (!document.startViewTransition || calm()) { apply(); return; }
  const r = from?.getBoundingClientRect?.();
  const { x, y } = r ? { x: r.left + r.width / 2, y: r.top + r.height / 2 } : from ?? { x: innerWidth / 2, y: 0 };
  const end = Math.hypot(Math.max(x, innerWidth - x), Math.max(y, innerHeight - y));
  const root = document.documentElement;
  root.classList.add('vt-theme');
  const vt = document.startViewTransition(() => flushSync(apply));
  vt.finished.finally(() => root.classList.remove('vt-theme'));
  vt.ready.then(() => {
    document.documentElement.animate(
      { clipPath: [`circle(0px at ${x}px ${y}px)`, `circle(${end}px at ${x}px ${y}px)`] },
      { duration: 620, easing: 'cubic-bezier(.65,0,.35,1)', pseudoElement: '::view-transition-new(root)' },
    );
  }).catch(() => {});
}
