import { useEffect, useRef, useState } from 'react';
import { useAccess } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { scrollsUnlessHeld } from '../../lib/hold.js';
import { Icon } from '../../icons/Icon.jsx';
import { IconButton } from '../../components/controls.jsx';
import { Spinner } from '../../components/feedback.jsx';
import s from './FolderPicker.module.css';

const PLACE_ICON = { home: 'user', desktop: 'home', documents: 'file', downloads: 'download', pictures: 'image', videos: 'video', music: 'music' };
const crumbsOf = (path) => {
  const parts = path.split('\\').filter(Boolean);
  return parts.map((name, i) => ({ name, path: i === 0 ? `${parts[0]}\\` : parts.slice(0, i + 1).join('\\') }));
};

/** A folder, or one that a database is stored in: the cylinder in three equal parts is that and nothing else. */
export const FolderIcon = ({ database }) => <Icon name={database ? 'database' : 'folder'} size={database ? 20 : 18} className={database ? s.databaseIcon : s.folderIcon} />;
/** What such a folder is, to the right of it. opened: it is one of those that are open */
export function DatabaseLabel({ opened }) {
  const t = useT();
  return <>{opened && <span className={s.opened}>{t('folders.opened')}</span>}<span className={s.tag}>{t('folders.database')}</span></>;
}

/**
 * The frame around what is in a folder: the usual places beside it, and over it the way there, which can also be written.
 * folders: see useFolders · tools: what stands at the end of the way · children: the rows · the rest goes to their list
 */
export function FolderBrowser({ folders, tools, className, children, ...list }) {
  const t = useT();
  const { places, dir, missing, dismiss, visit } = folders;
  const { local } = useAccess();
  const [typed, setTyped] = useState(null);         // the path, while it is written
  const box = useRef(null), way = useRef(null);
  useEffect(() => { box.current.scrollTo(0, 0); way.current?.scrollTo(way.current.scrollWidth, 0); }, [dir]);
  useEffect(() => scrollsUnlessHeld(box.current), []);
  const write = async () => { if (await visit(typed)) setTyped(null); };
  return (
    <div className={`${s.body} ${className ?? ''}`}>
      <nav className={s.side}>
        <div className={s.sideTitle}>{t('folders.places')}</div>
        {places?.places.map((p) => (
          <button key={p.id} type="button" className={s.place} data-on={dir?.path === p.path} onClick={() => visit(p.path)}>
            <Icon name={PLACE_ICON[p.id]} size={16} />{t(`folders.place.${p.id}`)}
          </button>
        ))}
        <div className={s.sideTitle}>{t(local ? 'folders.thisPc' : 'folders.hostPc')}</div>
        {places?.drives.map((d) => (
          <button key={d.path} type="button" className={s.place} data-on={dir?.path?.startsWith(d.path)} onClick={() => visit(d.path)}>
            <Icon name="drive" size={16} />{t('folders.drive', { name: d.name })}
          </button>
        ))}
      </nav>

      <div className={s.main}>
        <div className={s.bar}>
          <IconButton icon="arrow-left" size="sm" label={t('folders.up')} disabled={!dir?.parent} onClick={() => visit(dir.parent)} />
          {typed != null ? (
            <input className={`${s.address} ${missing ? s.addressBad : ''}`} value={typed} autoFocus spellCheck={false}
              onChange={(e) => { setTyped(e.target.value); dismiss(); }}
              onKeyDown={(e) => { if (e.key === 'Enter') { e.preventDefault(); write(); } if (e.key === 'Escape') { e.stopPropagation(); setTyped(null); } }}
              onBlur={() => setTyped(null)} />
          ) : (
            <div ref={way} className={s.crumbs} onClick={(e) => { if (e.target === e.currentTarget) setTyped(dir?.path ?? ''); }}>
              {dir && crumbsOf(dir.path).map((c, i, arr) => (
                <span key={c.path} className={s.crumb}>
                  <button type="button" onClick={() => visit(c.path)} data-last={i === arr.length - 1}>{c.name}</button>
                  {i < arr.length - 1 && <Icon name="chevron-right" size={13} className={s.crumbSep} />}
                </span>
              ))}
            </div>
          )}
          {tools}
        </div>
        {missing && <div className={s.missing}><Icon name="alert" size={14} />{t('folders.notFound')}</div>}
        <ul ref={box} className={s.list} {...list}>
          {!dir && !missing && <li className={s.state}><Spinner size={18} /></li>}
          {children}
        </ul>
      </div>
    </div>
  );
}
