import { useRef, useState } from 'react';
import { redo, undo } from 'prosemirror-history';
import { useT } from '../../../../i18n/index.jsx';
import { shortcut } from '../../../lib/keys.js';
import { Icon } from '../../../icons/Icon.jsx';
import { IconButton, Select } from '../../../components/controls.jsx';
import { Drawer, Popover } from '../../../components/overlay.jsx';
import { clearFormat, indent, outdent, setHeading, setSize, setText, toggle } from './commands.js';
import { BLOCK_ITEMS, INSERT_ITEMS } from './items.js';
import s from './RichEditor.module.css';

const MARKS = [['bold', 'B'], ['italic', 'I'], ['underline', 'U'], ['strike', 'Shift X'], ['code', 'E']];
const SIZES = [12, 14, 16, 18, 20, 24, 28, 34, 42];
const STYLES = { text: setText, h1: setHeading(1), h2: setHeading(2), h3: setHeading(3) };
const STYLE_NAMES = [['text', 'text'], ['h1', 'heading1'], ['h2', 'heading2'], ['h3', 'heading3']];

/** Text formatting, and everything that can be put in. It never takes the focus (or the selection) from the text. */
export function Toolbar({ session, status, onItem, onLink }) {
  const t = useT();
  const { active, can } = status;
  const tool = (id, icon, label, keys, onClick, disabled) => (
    <IconButton key={id} icon={icon} size="sm" className={s.tool} label={keys ? `${label} · ${shortcut(keys)}` : label} active={active[id]} disabled={disabled} onClick={onClick} />
  );
  return (
    <div className={s.toolbar} role="toolbar" aria-label={t('editor.format')} onMouseDown={(e) => { if (e.target.closest('button, li')) e.preventDefault(); }}>
      <Select size="sm" className={s.style} label={t('editor.style')} value={status.style} placeholder={active.codeBlock ? t('editor.items.codeBlock') : '–'}
        options={STYLE_NAMES.map(([value, id]) => ({ value, label: t(`editor.items.${id}`) }))}
        onChange={(v) => session.run(STYLES[v])} />
      <Select size="sm" className={s.size} icon="text-size" label={t('editor.size')} value={status.size === null ? 'auto' : status.size} placeholder="–"
        options={[{ value: 'auto', label: t('editor.sizeDefault') }, ...SIZES.map((n) => ({ value: n, label: String(n) }))]}
        onChange={(v) => session.run(setSize(v === 'auto' ? null : v))} />
      <span className={s.sep} />
      {MARKS.map(([id, keys]) => tool(id, id, t(`editor.marks.${id}`), keys, () => session.run(toggle(id)), !can.format))}
      {tool('link', 'link', t('editor.link'), 'K', onLink, !can.link)}
      {tool('clear', 'clear-format', t('editor.clearFormat'), null, () => session.run(clearFormat), !can.format)}
      <span className={s.sep} />
      {BLOCK_ITEMS.map((x) => tool(x.id, x.icon, t(`editor.items.${x.id}`), x.keys, () => onItem(x), can[x.id] === false))}
      <span className={s.sep} />
      {INSERT_ITEMS.map((x) => tool(x.id, x.icon, t(`editor.items.${x.id}`), null, () => onItem(x)))}
      <span className={s.sep} />
      {tool('undo', 'undo', t('common.undo'), 'Z', () => session.run(undo), !can.undo)}
      {tool('redo', 'redo', t('editor.redo'), 'Shift Z', () => session.run(redo), !can.redo)}
      {status.headings.length > 1 && <Outline session={session} headings={status.headings} />}
    </div>
  );
}

/**
 * The same on a phone, on top of the keyboard while the text is written in: what can be put in and the styles in drawers of
 * their own, the rest in a row that goes on to the side. There is no Tab key, so lists have two buttons more.
 */
export function PhoneTools({ session, status, onItem, onLink }) {
  const t = useT();
  const [shown, setShown] = useState(null);               // the drawer that is open: 'insert' | 'style'
  const { active, can } = status;
  const close = () => setShown(null);
  const then = (act) => () => { close(); act(); };
  const tool = (id, icon, label, onClick, disabled) => <IconButton key={id} icon={icon} className={s.tool} label={label} active={active[id]} disabled={disabled} onClick={onClick} />;
  return (
    <div className={s.phoneTools} role="toolbar" aria-label={t('editor.format')} onMouseDown={(e) => e.preventDefault()}>
      {tool('insert', 'plus', t('editor.insert'), () => setShown('insert'))}
      {tool('style', 'text-size', t('editor.style'), () => setShown('style'))}
      <div className={s.row}>
        {tool('undo', 'undo', t('common.undo'), () => session.run(undo), !can.undo)}
        {tool('redo', 'redo', t('editor.redo'), () => session.run(redo), !can.redo)}
        <span className={s.sep} />
        {MARKS.map(([id]) => tool(id, id, t(`editor.marks.${id}`), () => session.run(toggle(id)), !can.format))}
        {tool('link', 'link', t('editor.link'), onLink, !can.link)}
        {tool('clear', 'clear-format', t('editor.clearFormat'), () => session.run(clearFormat), !can.format)}
        <span className={s.sep} />
        {BLOCK_ITEMS.filter((x) => x.id in active).map((x) => tool(x.id, x.icon, t(`editor.items.${x.id}`), () => onItem(x), !can[x.id]))}
        {(active.bulletList || active.orderedList) && (
          <>
            {tool('outdent', 'outdent', t('editor.outdent'), () => session.run(outdent))}
            {tool('indent', 'indent', t('editor.indent'), () => session.run(indent), !can.indent)}
          </>
        )}
        {status.headings.length > 1 && <Outline session={session} headings={status.headings} />}
      </div>
      {tool('away', 'keyboard-down', t('editor.hideKeyboard'), () => session.view.dom.blur())}

      <Drawer open={shown === 'insert'} onClose={close} label={t('editor.insert')} trapFocus={false}>
        <div className={s.things}>
          {[...INSERT_ITEMS, ...BLOCK_ITEMS.filter((x) => !(x.id in active))].map((x) => (
            <button key={x.id} type="button" className={s.thing} onClick={then(() => onItem(x))}><Icon name={x.icon} size={24} />{t(`editor.items.${x.id}`)}</button>
          ))}
        </div>
      </Drawer>
      <Drawer open={shown === 'style'} onClose={close} label={t('editor.style')} trapFocus={false}>
        <div className={s.styles}>
          {STYLE_NAMES.map(([value, id]) => <button key={value} type="button" data-look={value} aria-pressed={status.style === value} onClick={then(() => session.run(STYLES[value]))}>{t(`editor.items.${id}`)}</button>)}
        </div>
        <h3 className={s.sizesTitle}>{t('editor.size')}</h3>
        <div className={s.sizes}>
          {[null, ...SIZES].map((n) => <button key={n ?? 'auto'} type="button" className="num" aria-pressed={status.size === n} disabled={!can.format} onClick={then(() => session.run(setSize(n)))}>{n ?? t('editor.sizeDefault')}</button>)}
        </div>
      </Drawer>
    </div>
  );
}

/** The headings of the text, for getting around a long post. It shows up once there is more than one. */
function Outline({ session, headings }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const button = useRef(null);
  const top = Math.min(...headings.map((h) => h.level));
  return (
    <>
      <IconButton ref={button} icon="outline" size="sm" className={s.tool} label={t('editor.outline')} active={open} onClick={() => setOpen((v) => !v)} />
      <Popover open={open} onClose={() => setOpen(false)} anchor={button} placement="bottom-end" trapFocus={false} label={t('editor.outline')}>
        <ul className={s.outline}>
          {headings.map((h) => (
            <li key={h.pos}>
              <button type="button" className={s.outlineItem} style={{ '--depth': h.level - top }} onClick={() => { setOpen(false); session.goTo(h.pos); }}>{h.text}</button>
            </li>
          ))}
        </ul>
      </Popover>
    </>
  );
}
