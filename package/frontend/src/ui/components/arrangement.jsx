import { useRef, useState } from 'react';
import { useNarrow } from '../lib/useNarrow.js';
import { IconButton, Opener } from './controls.jsx';
import { Popover } from './overlay.jsx';
import s from './arrangement.module.css';

/** How what is on a page stands beside each other, behind one button that says what it is set to; on a phone behind an icon. children: what can be set */
export function Arrangement({ icon, label, says, children }) {
  const narrow = useNarrow();
  const [open, setOpen] = useState(false);
  const anchor = useRef(null);
  const button = { ref: anchor, size: 'sm', onClick: () => setOpen((v) => !v) };
  return (
    <>
      {narrow ? <IconButton icon="sliders" label={label} active={open || undefined} aria-expanded={open} aria-haspopup="dialog" {...button} />
        : <Opener open={open} icon={icon} className="num" aria-label={`${label}: ${says}`} {...button}>{says}</Opener>}
      <Popover open={open} onClose={() => setOpen(false)} anchor={anchor} placement="bottom-end" label={label}>
        <div className={s.arrangement}>{children}</div>
      </Popover>
    </>
  );
}

/** One thing that can be set in a small panel. off: it makes no difference now */
export function Setting({ label, off, children }) {
  return <div className={s.setting} data-off={off}><span className="num">{label}</span>{children}</div>;
}

/** A few looks to choose from, each with a picture of itself. options: [{ value, label, picture }] */
export function Looks({ value, options, label, onChange }) {
  return (
    <div className={s.looks} role="radiogroup" aria-label={label}>
      {options.map((o) => (
        <button key={o.label} type="button" role="radio" aria-checked={o.value === value} className={s.look} onClick={() => onChange(o.value)}>{o.picture}<b>{o.label}</b></button>
      ))}
    </div>
  );
}

/** Such a picture: the page as it is set, very small, so that it follows the handle while that is moved. boxes: [{ x, y, w, h }] in a space of `width` × `height` · kind: what is written beside them */
export function Miniature({ boxes, width, height, kind }) {
  const of = (n, whole) => `${(n / whole) * 100}%`;
  return <span className={s.miniature} data-kind={kind} style={{ aspectRatio: width / height }} aria-hidden="true">{boxes.map((b, i) => <i key={i} style={{ left: of(b.x, width), top: of(b.y, height), width: of(b.w, width), height: of(b.h, height) }} />)}</span>;
}
