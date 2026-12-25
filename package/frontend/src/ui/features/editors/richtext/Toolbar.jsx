import { useRef, useState } from 'react';
import { redo, undo } from 'prosemirror-history';
import { useT } from '../../../../i18n/index.jsx';
import { shortcut } from '../../../lib/keys.js';
import { IconButton, Select } from '../../../components/controls.jsx';
import { Popover } from '../../../components/overlay.jsx';
import { clearFormat, setHeading, setSize, setText, toggle } from './commands.js';
import { BLOCK_ITEMS, INSERT_ITEMS } from './items.js';
import s from './RichEditor.module.css';

const MARKS = [['bold', 'B'], ['italic', 'I'], ['underline', 'U'], ['strike', 'Shift X'], ['code', 'E']];
const SIZES = [12, 14, 16, 18, 20, 24, 28, 34, 42];
const STYLES = { text: setText, h1: setHeading(1), h2: setHeading(2), h3: setHeading(3) };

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
        options={[['text', 'text'], ['h1', 'heading1'], ['h2', 'heading2'], ['h3', 'heading3']].map(([value, id]) => ({ value, label: t(`editor.items.${id}`) }))}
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
