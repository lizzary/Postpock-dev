import { useEffect, useLayoutEffect, useState } from 'react';
import { useLibraries } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { Icon } from '../../icons/Icon.jsx';
import { Button, IconButton } from '../../components/controls.jsx';
import { Pocket } from '../../components/library.jsx';
import { Dialog } from '../../components/overlay.jsx';
import { FolderBrowser } from './FolderBrowser.jsx';
import { useFolders } from './useFolders.js';
import s from './FolderPicker.module.css';

const parentOf = (path) => { const parent = path.replace(/\\[^\\]+\\?$/, '') || path; return parent.length === 2 ? `${parent}\\` : parent; };

/**
 * Browse folders and pick one. onPick(path, found) runs only after the user confirms; found: the file, or the folder as { library }:
 * is there one in it already?
 * kind: 'mount' | 'database' (a library, or an empty folder where one is started) | 'export' | 'archive' (picks a file)
 * accept: file extensions; when given, those files are listed and one of them is what gets picked.
 */
export function FolderPicker({ open, onClose, onPick, initialPath, kind = 'export', accept }) {
  const t = useT();
  const files = !!accept, forLibrary = kind === 'mount' || kind === 'database';
  const { list: libraries } = useLibraries();
  // one that is open already is known by its pocket, and cannot be added again
  const opened = (path) => (forLibrary ? libraries.find((l) => l.path.toLowerCase() === path?.toLowerCase()) : undefined);
  // open where the current choice lives, with it selected (a file picker opens inside its folder)
  const folders = useFolders(open, { accept, start: () => [initialPath && (files ? initialPath : parentOf(initialPath))] });
  const { dir, busy, missing, dismiss, visit, create } = folders;
  const [wanted, setWanted] = useState(null);       // selected in the folder that is shown next, and only there
  const [picked, setPicked] = useState(null);       // { dir, path }
  const [naming, setNaming] = useState(null);
  useEffect(() => { if (open) { setWanted(initialPath); setPicked(null); setNaming(null); } }, [open]); // eslint-disable-line react-hooks/exhaustive-deps
  useLayoutEffect(() => {
    if (!dir) return;
    if (dir.entries.some((e) => e.path === wanted)) setPicked({ dir, path: wanted });
    setWanted(null);
  }, [dir]); // eslint-disable-line react-hooks/exhaustive-deps
  const selected = !dir ? null : picked?.dir === dir ? picked.path : files ? dir.files[0]?.path ?? null : dir.path;
  const select = (path) => { setPicked({ dir, path }); dismiss(); };

  const createFolder = async () => {
    const name = naming?.trim();
    setNaming(null);
    const path = name && await create(name);
    if (path) { setWanted(path); visit(dir.path); }
  };

  const sel = selected === dir?.path ? dir : dir?.entries.find((e) => e.path === selected);
  const selFile = dir?.files?.find((f) => f.path === selected);
  // a library is only started in an empty folder. What is in the others is not known before they are opened
  const taken = opened(selected), full = forLibrary && !!dir && sel === dir && !dir.library && dir.entries.length > 0;
  const ready = !busy && !missing && (files ? !!selFile : !!sel && !full && !(kind === 'mount' && taken?.available));
  const pick = (path) => { onPick(path, files ? dir.files.find((f) => f.path === path) : { library: !!sel.library }); onClose(); };
  return (
    <Dialog open={open} onClose={onClose} size="lg" className={s.dialog} title={t(`folders.title.${kind}`)}
      footer={<>
        <div className={s.choice}>
          {taken ? <Pocket library={taken} size={16} /> : <Icon name={files ? 'snapshot' : sel?.library ? 'database' : 'folder'} size={16} />}
          <span className={s.choicePath} title={selected ?? ''}>{files ? selFile?.path ?? '' : selected ?? ''}</span>
          {forLibrary && sel && (full ? <span className={s.pick}>{t('folders.pickEmpty')}</span>
            : <span className={s.tag} data-new={!sel.library}>{t(taken?.available ? 'folders.opened' : sel.library ? 'folders.library' : 'folders.newLibrary')}</span>)}
        </div>
        <Button variant="ghost" onClick={onClose}>{t('common.cancel')}</Button>
        <Button variant="primary" icon="check" disabled={!ready} onClick={() => pick(selected)}>{files ? t('folders.chooseFile') : t('folders.choose')}</Button>
      </>}>
      <FolderBrowser folders={folders} role="listbox" aria-label={t(`folders.title.${kind}`)}
        tools={<IconButton icon="plus" size="sm" label={t('folders.newFolder')} disabled={!dir || busy} onClick={() => setNaming(t('folders.newFolderName'))} />}>
        {naming != null && (
          <li className={s.row} data-on="true">
            <Icon name="folder" size={18} className={s.folderIcon} />
            <input className={s.nameInput} value={naming} autoFocus onFocus={(e) => e.target.select()}
              onChange={(e) => setNaming(e.target.value)} onBlur={createFolder}
              onKeyDown={(e) => { if (e.key === 'Enter') e.currentTarget.blur(); if (e.key === 'Escape') { e.stopPropagation(); setNaming(null); } }} />
          </li>
        )}
        {dir?.entries.map((e) => (
          <li key={e.path} role="option" aria-selected={selected === e.path} className={s.row} data-on={selected === e.path}
            onClick={() => select(e.path)} onDoubleClick={() => visit(e.path)}>
            {opened(e.path) ? <Pocket library={opened(e.path)} size={18} /> : <Icon name={e.library ? 'database' : 'folder'} size={18} className={e.library ? s.libIcon : s.folderIcon} />}
            <span className={s.name}>{e.name}</span>
            {e.library && <span className={s.tag}>{t(opened(e.path)?.available ? 'folders.opened' : 'folders.library')}</span>}
            <button type="button" className={s.enter} onClick={(ev) => { ev.stopPropagation(); visit(e.path); }} aria-label={t('common.open')} tabIndex={-1}>
              <Icon name="chevron-right" size={16} />
            </button>
          </li>
        ))}
        {dir?.files?.map((f) => (
          <li key={f.path} role="option" aria-selected={selected === f.path} className={`${s.row} ${s.fileRow}`} data-on={selected === f.path}
            onClick={() => select(f.path)} onDoubleClick={() => pick(f.path)}>
            <Icon name="snapshot" size={18} className={s.fileIcon} />
            <span className={s.name}>{f.name}</span>
          </li>
        ))}
        {dir && !dir.entries.length && !dir.files?.length && naming == null && <li className={s.state}>{t('folders.empty')}</li>}
      </FolderBrowser>
    </Dialog>
  );
}
