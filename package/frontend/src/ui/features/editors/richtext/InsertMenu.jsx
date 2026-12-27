import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { useT } from '../../../../i18n/index.jsx';
import { Icon } from '../../../icons/Icon.jsx';
import { Popover } from '../../../components/overlay.jsx';
import { MENU_ITEMS } from './items.js';
import s from './RichEditor.module.css';

/**
 * The menu behind "/": everything that can go into a post, narrowed by what is typed. The keys arrive through the
 * editor, which keeps the focus. menu: { from, query } | null
 */
export function InsertMenu({ session, menu, onChoose }) {
  const t = useT();
  const [at, setAt] = useState(0);
  const list = useRef(null);
  const last = useRef(menu);
  if (menu) last.current = menu;                       // it keeps what it showed while it closes
  const query = last.current?.query.toLowerCase() ?? '';
  const items = useMemo(() => MENU_ITEMS.filter((x) => !query || t(`editor.items.${x.id}`).toLowerCase().includes(query)
    || x.words.split(' ').some((w) => w.startsWith(query))), [query, t]);
  const open = !!menu && items.length > 0;
  // it stands where the "/" is, wherever the page scrolls to
  const anchor = useMemo(() => ({
    getBoundingClientRect: () => { const c = session.view.coordsAtPos(Math.min(last.current?.from ?? 0, session.view.state.doc.content.size)); return new DOMRect(c.left, c.top, 0, c.bottom - c.top); },
  }), [session]);
  useEffect(() => { setAt(0); }, [query, open]);
  useEffect(() => { list.current?.querySelector('[data-on="true"]')?.scrollIntoView({ block: 'nearest' }); }, [at]);

  useLayoutEffect(() => {
    session.host.onMenuKey = (e) => {
      if (!open || e.isComposing) return false;
      if (e.key === 'ArrowDown') setAt((i) => (i + 1) % items.length);
      else if (e.key === 'ArrowUp') setAt((i) => (i + items.length - 1) % items.length);
      else if (e.key === 'Enter' || e.key === 'Tab') onChoose(items[at] ?? items[0]);
      else return false;
      return true;
    };
  });
  return (
    <Popover open={open} onClose={() => session.closeMenu()} anchor={anchor} placement="bottom-start" offset={8} trapFocus={false} label={t('editor.insert')} floats>
      <ul ref={list} className={s.menu} role="listbox" aria-label={t('editor.insert')} onMouseDown={(e) => e.preventDefault()}>
        {items.map((x, i) => (
          <li key={x.id} role="option" aria-selected={i === at} data-on={i === at} className={s.menuItem} onPointerEnter={() => setAt(i)} onClick={() => onChoose(x)}>
            <Icon name={x.icon} size={18} />{t(`editor.items.${x.id}`)}
          </li>
        ))}
      </ul>
    </Popover>
  );
}
