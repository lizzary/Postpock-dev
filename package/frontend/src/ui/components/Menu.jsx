import { useRef, useState } from 'react';
import { Icon } from '../icons/Icon.jsx';
import { IconButton } from './controls.jsx';
import { Popover } from './overlay.jsx';
import s from './Menu.module.css';

/**
 * Things that can be done, behind one button: for what is needed now and then. items: [{ icon, label, onClick, danger }],
 * anything falsy among them is left out · headed: the drawer on a phone goes without `label` as its heading · the rest goes to the button
 */
export function Menu({ items, label, headed, placement = 'bottom-end', icon = 'more', ...button }) {
  const [open, setOpen] = useState(false);
  const anchor = useRef(null);
  const onKey = (e) => {
    const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
    if (!step) return;
    e.preventDefault();
    const all = [...e.currentTarget.querySelectorAll('button')];
    all[(all.indexOf(document.activeElement) + step + all.length) % all.length].focus();
  };
  return (
    <>
      <IconButton ref={anchor} icon={icon} label={label} active={open || undefined} aria-expanded={open} aria-haspopup="menu" onClick={() => setOpen((v) => !v)} {...button} />
      <Popover open={open} onClose={() => setOpen(false)} anchor={anchor} placement={placement} label={label} headed={headed}>
        <ul className={s.menu} role="menu" onKeyDown={onKey}>
          {items.filter(Boolean).map((x, i) => (
            <li key={x.label} role="none"><button type="button" role="menuitem" data-danger={x.danger} data-autofocus={i ? undefined : ''} onClick={() => { setOpen(false); x.onClick(); }}><Icon name={x.icon} size={17} />{x.label}</button></li>
          ))}
        </ul>
      </Popover>
    </>
  );
}
