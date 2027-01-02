import { useEffect, useId, useLayoutEffect, useRef, useState } from 'react';
import { Icon } from '../icons/Icon.jsx';
import { Popover, Tooltip } from './overlay.jsx';
import { Spinner } from './feedback.jsx';
import s from './controls.module.css';

const cx = (...a) => a.filter(Boolean).join(' ');

export function Button({ variant = 'secondary', size = 'md', tone, icon, iconRight, loading, children, className, ref, type = 'button', ...rest }) {
  return (
    <button ref={ref} type={type} className={cx(s.btn, s[variant], s[size], tone === 'art' && s.onArt, loading && s.loading, className)} aria-busy={loading || undefined} {...rest}>
      {loading ? <Spinner size={size === 'sm' ? 13 : 15} /> : icon && <Icon name={icon} size={size === 'sm' ? 15 : size === 'lg' ? 19 : 17} />}
      {children != null && <span className={s.label}>{children}</span>}
      {iconRight && <Icon name={iconRight} size={size === 'sm' ? 14 : 16} className={s.iconRight} />}
    </button>
  );
}

export function IconButton({ icon, label, size = 'md', tone, active, badge, className, tip = true, children, ref, placement, ...rest }) {
  const btn = (
    <button ref={ref} type="button" aria-label={label} aria-pressed={active ?? undefined} className={cx(s.iconBtn, s[`ib_${size}`], tone === 'art' && s.ibArt, active && s.ibActive, className)} {...rest}>
      {children ?? <Icon name={icon} size={size === 'sm' ? 17 : size === 'lg' ? 21 : 19} />}
      {badge != null && badge !== 0 && <span className={s.badge}>{badge}</span>}
    </button>
  );
  return tip ? <Tooltip label={label} placement={placement}>{btn}</Tooltip> : btn;
}

export function Checkbox({ checked, indeterminate, onChange, label, disabled, className, size = 17, ...rest }) {
  const state = indeterminate ? 'mixed' : checked ? 'on' : 'off';
  return (
    <label className={cx(s.check, disabled && s.disabled, className)} data-state={state}>
      <input type="checkbox" className="sr-only" checked={!!checked} disabled={disabled} onChange={(e) => onChange?.(e.target.checked, e)} ref={(el) => { if (el) el.indeterminate = !!indeterminate; }} {...rest} />
      <span className={s.box} style={{ width: size, height: size }} aria-hidden="true">
        <svg viewBox="0 0 16 16"><path className={s.tick} d="m3.6 8.4 2.9 2.8 5.9-6.2" /><path className={s.dash} d="M4.2 8h7.6" /></svg>
      </span>
      {label != null && <span className={s.checkLabel}>{label}</span>}
    </label>
  );
}

/** An on/off switch. The knob stretches while pressed and settles with a small overshoot. */
export function Switch({ checked, onChange, label, disabled, size = 'md', className, ref, ...rest }) {
  return (
    <button ref={ref} type="button" role="switch" aria-checked={!!checked} aria-label={label} disabled={disabled}
      className={cx(s.switch, s[`sw_${size}`], checked && s.swOn, className)} onClick={() => onChange?.(!checked)} {...rest}>
      <span className={s.swKnob} />
    </button>
  );
}

/** A number with − and + beside it. Typing works too, and counts on leaving the field or with Enter. */
export function Stepper({ value, onChange, min = 1, max = 9999, label, className }) {
  const [typed, setTyped] = useState(null);
  const put = (n) => { const next = Math.min(max, Math.max(min, n)); if (next !== value) onChange(next); };
  const done = () => { if (typed) put(Number(typed)); setTyped(null); };
  const keys = { Enter: done, Escape: () => setTyped(null), ArrowUp: () => put(value + 1), ArrowDown: () => put(value - 1) };
  return (
    <span className={cx(s.stepper, className)}>
      <button type="button" tabIndex={-1} aria-label="−" disabled={value <= min} onClick={() => put(value - 1)}><Icon name="minus" size={14} /></button>
      <input inputMode="numeric" role="spinbutton" aria-label={label} aria-valuenow={value} aria-valuemin={min} aria-valuemax={max}
        value={typed ?? value} style={{ width: `${Math.max(2, String(typed ?? value).length) + 0.6}ch` }}
        onChange={(e) => setTyped(e.target.value.normalize('NFKC').replace(/\D/g, '').slice(0, String(max).length))} onFocus={(e) => e.target.select()} onBlur={done}
        onKeyDown={(e) => { if (!keys[e.key] || (e.key === 'Escape' && typed == null)) return; e.preventDefault(); e.stopPropagation(); keys[e.key](); }} />
      <button type="button" tabIndex={-1} aria-label="+" disabled={value >= max} onClick={() => put(value + 1)}><Icon name="plus" size={14} /></button>
    </span>
  );
}

/** A handle on a line, for how much there is of something. says: the value in words */
export function Slider({ value, min, max, onChange, label, says, disabled, className }) {
  return (
    <input type="range" className={cx(s.slider, className)} min={min} max={max} value={value} disabled={disabled} aria-label={label} aria-valuetext={says}
      style={{ '--p': (value - min) / Math.max(1, max - min) }} onChange={(e) => onChange(Number(e.target.value))} />
  );
}

/** The look of a checkbox without its input, for rows that handle selection themselves. */
export function Tick({ state = 'off', size = 17 }) {
  return (
    <span className={s.check} data-state={state} aria-hidden="true">
      <span className={s.box} style={{ width: size, height: size }}>
        <svg viewBox="0 0 16 16"><path className={s.tick} d="m3.6 8.4 2.9 2.8 5.9-6.2" /><path className={s.dash} d="M4.2 8h7.6" /></svg>
      </span>
    </span>
  );
}

/** Segmented choice with a sliding indicator. options: [{ value, label, icon }] · tone 'art': on a painting */
export function Segmented({ value, onChange, options, size = 'md', tone, className, label, iconOnly }) {
  const wrap = useRef(null);
  const [ind, setInd] = useState(null);
  useLayoutEffect(() => {
    const el = wrap.current?.querySelector('[data-selected="true"]');
    if (!el) return;
    setInd({ left: el.offsetLeft, width: el.offsetWidth });
    // where there is no room for all of them, what is chosen is in view
    if (wrap.current.scrollWidth > wrap.current.clientWidth) wrap.current.scrollLeft = el.offsetLeft - (wrap.current.clientWidth - el.offsetWidth) / 2;
  }, [value, options]);
  return (
    <div ref={wrap} className={cx(s.seg, s[`seg_${size}`], tone === 'art' && s.segArt, className)} role="radiogroup" aria-label={label}>
      {ind && <span className={s.segInd} style={{ transform: `translateX(${ind.left}px)`, width: ind.width }} />}
      {options.map((o) => {
        const btn = (
          <button key={o.value} type="button" role="radio" aria-checked={o.value === value} aria-label={iconOnly ? o.label : undefined}
            data-selected={o.value === value} className={s.segOpt} onClick={() => onChange(o.value)}>
            {o.icon && <Icon name={o.icon} size={16} />}
            {!iconOnly && <span>{o.label}</span>}
          </button>
        );
        return iconOnly ? <Tooltip key={o.value} label={o.label}>{btn}</Tooltip> : btn;
      })}
    </div>
  );
}

export function Field({ label, hint, error, children, className, htmlFor, aside }) {
  return (
    <div className={cx(s.field, className)}>
      {(label || aside) && (
        <div className={s.fieldHead}>
          {label && <label className={s.fieldLabel} htmlFor={htmlFor}>{label}</label>}
          {aside}
        </div>
      )}
      {children}
      {error ? <div className={s.fieldError} role="alert">{error}</div> : hint ? <div className={s.fieldHint}>{hint}</div> : null}
    </div>
  );
}

export function TextInput({ className, invalid, icon, ref, ...rest }) {
  return (
    <div className={cx(s.inputWrap, invalid && s.invalid, className)}>
      {icon && <Icon name={icon} size={16} className={s.inputIcon} />}
      <input ref={ref} className={cx(s.input, icon && s.withIcon)} {...rest} />
    </div>
  );
}

export function TextArea({ className, invalid, autoGrow = true, ref, ...rest }) {
  const local = useRef(null);
  const el = ref ?? local;
  useLayoutEffect(() => {
    if (!autoGrow || !el.current) return;
    el.current.style.height = 'auto';
    el.current.style.height = `${el.current.scrollHeight + 2}px`;
  }, [rest.value, autoGrow, el]);
  return <textarea ref={el} className={cx(s.input, s.textarea, invalid && s.invalid, className)} {...rest} />;
}

/** What a select looks like while it is closed: a button that says what something is set to (children), and opens what there is to choose from. mark: an element in place of the icon */
export function Opener({ open, icon, mark, size = 'md', className, children, ref, ...rest }) {
  return (
    <button ref={ref} type="button" className={cx(s.select, s[`sel_${size}`], open && s.selOpen, className)} aria-haspopup="dialog" aria-expanded={open} {...rest}>
      {mark ?? (icon && <Icon name={icon} size={15} className={s.selIcon} />)}
      <span className={s.selValue}>{children}</span>
      <Icon name="chevron-down" size={15} className={s.selChevron} />
    </button>
  );
}

/** A select built on a popover listbox. options: [{ value, label, icon, mark }]; mark: an element in place of the icon */
export function Select({ value, onChange, options, label, className, placeholder, size = 'md', icon }) {
  const [open, setOpen] = useState(false);
  const [hi, setHi] = useState(0);
  const anchor = useRef(null);
  const listId = useId();
  const cur = options.find((o) => o.value === value);
  useEffect(() => { if (open) setHi(Math.max(0, options.findIndex((o) => o.value === value))); }, [open, options, value]);
  const choose = (o) => { setOpen(false); anchor.current?.focus(); onChange(o.value); };
  const onKey = (e) => {
    if (!open && (e.key === 'ArrowDown' || e.key === 'Enter' || e.key === ' ')) { e.preventDefault(); setOpen(true); return; }
    if (!open) return;
    if (e.key === 'ArrowDown') { e.preventDefault(); setHi((h) => Math.min(options.length - 1, h + 1)); }
    else if (e.key === 'ArrowUp') { e.preventDefault(); setHi((h) => Math.max(0, h - 1)); }
    else if (e.key === 'Enter') { e.preventDefault(); choose(options[hi]); }
  };
  return (
    <>
      <Opener ref={anchor} open={open} icon={icon || cur?.icon} mark={cur?.mark} size={size} className={className} aria-haspopup="listbox" aria-controls={listId} aria-label={label}
        onClick={() => setOpen((o) => !o)} onKeyDown={onKey}>{cur?.label ?? placeholder}</Opener>
      <Popover open={open} onClose={() => setOpen(false)} anchor={anchor} placement="bottom-start" offset={6} matchWidth trapFocus={false} label={label}>
        <ul id={listId} role="listbox" className={s.listbox} onKeyDown={onKey}>
          {options.map((o, i) => (
            <li key={o.value} role="option" aria-selected={o.value === value} data-hi={i === hi} className={s.option}
              onPointerEnter={() => setHi(i)} onClick={() => choose(o)}>
              {o.mark ?? (o.icon && <Icon name={o.icon} size={16} />)}
              <span>{o.label}</span>
              {o.value === value && <Icon name="check" size={15} className={s.optCheck} />}
            </li>
          ))}
        </ul>
      </Popover>
    </>
  );
}

/** A toggle chip (search domains, file types). */
export function Chip({ selected, onClick, children, icon, count, disabled, className, color, ref, ...rest }) {
  return (
    <button ref={ref} type="button" aria-pressed={!!selected} disabled={disabled} className={cx(s.chip, selected && s.chipOn, className)} onClick={onClick}
      style={color ? { '--chip-dot': color } : undefined} {...rest}>
      {color && <span className={s.chipDot} />}
      {icon && <Icon name={icon} size={14} />}
      <span>{children}</span>
      {count != null && <span className={cx(s.chipCount, 'num')}>{count}</span>}
    </button>
  );
}
