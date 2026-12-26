import { useLayoutEffect, useRef } from 'react';
import { useT } from '../../i18n/index.jsx';
import { Button, IconButton } from './controls.jsx';
import { Portal, usePresence } from './overlay.jsx';
import s from './SelectionBar.module.css';

/**
 * What can be done with things that are chosen, at the lower edge of the window for as long as there are any.
 * count: how many · says(count): that in words · detail: what else there is to know · all: { label, onClick } to choose
 * everything, null when that is done · children: the buttons · onDone: choose nothing any more
 */
export function SelectionBar({ count, says, detail, all, label, onDone, children }) {
  const t = useT();
  const { mounted, state } = usePresence(count > 0, 260);
  const last = useRef(0);                          // still said while the bar goes
  if (count) last.current = count;
  // messages stand above it
  useLayoutEffect(() => {
    if (!count) return undefined;
    document.documentElement.dataset.choosing = '';
    return () => { delete document.documentElement.dataset.choosing; };
  }, [count > 0]); // eslint-disable-line react-hooks/exhaustive-deps
  if (!mounted) return null;
  return (
    <Portal>
      <div className={s.bar} data-state={state} role="region" aria-label={label}>
        <span className={`${s.count} num`} role="status">{says(last.current)}{detail && <span>{detail}</span>}</span>
        {all && <Button variant="quiet" size="sm" onClick={all.onClick}>{all.label}</Button>}
        <span className={s.sep} />
        <span className={s.acts}>{children}</span>
        <IconButton icon="close" size="sm" label={t('common.selectNone')} placement="top" onClick={onDone} />
      </div>
    </Portal>
  );
}
