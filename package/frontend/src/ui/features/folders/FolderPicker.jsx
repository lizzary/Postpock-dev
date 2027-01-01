import { useEffect, useLayoutEffect, useState } from 'react';
import { useDatabases } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { Icon } from '../../icons/Icon.jsx';
import { Button, IconButton } from '../../components/controls.jsx';
import { Dialog } from '../../components/overlay.jsx';
import { DatabaseLabel, FolderBrowser, FolderIcon } from './FolderBrowser.jsx';
import { useFolders } from './useFolders.js';
import s from './FolderPicker.module.css';

const same = (a, b) => a?.toLowerCase() === b?.toLowerCase();
const parentOf = (path) => { const parent = path.replace(/\\[^\\]+\\?$/, '') || path; return parent.length === 2 ? `${parent}\\` : parent; };

/**
 * Browse folders and pick one. onPick(path, found) runs only after the user confirms; found: the file, or the folder as { database }:
 * is there one in it already?
 * kind: 'mount' | 'database' (a folder with a database, or an empty one where it is started) | 'models' (where the index models are kept) | 'export' | 'archive' (picks a file)
 * accept: file extensions; when given, those files are listed and one of them is what gets picked.
 */
export function FolderPicker({ open, onClose, onPick, initialPath, kind = 'export', accept }) {
  const t = useT();
  const files = !!accept, forDatabase = kind === 'mount' || kind === 'database', forModels = kind === 'models';
  const { list: databases } = useDatabases();
  // one that is open already says so, and cannot be added again
  const opened = (path) => forDatabase && databases.some((d) => d.available && same(d.path, path));
  // open where the current choice lives, with it selected (a file picker opens inside its folder)
  const folders = useFolders(open, { accept, models: forModels, start: () => [initialPath && (files ? initialPath : parentOf(initialPath))] });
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
  // a database is only started in an empty folder. What is in the others is not known before they are opened
  const taken = opened(selected), full = forDatabase && !!dir && sel === dir && !dir.database && dir.entries.length > 0;
  const inUse = (path) => forModels && same(path, initialPath);
  const ready = !busy && !missing && (files ? !!selFile : !!sel && !full && !(kind === 'mount' && taken) && !(forModels && (sel.database || inUse(selected))));
  const pick = (path) => { onPick(path, files ? dir.files.find((f) => f.path === path) : { database: !!sel.database }); onClose(); };
  return (
    <Dialog open={open} onClose={onClose} size="lg" className={s.dialog} title={t(`folders.title.${kind}`)}
      footer={<>
        <div className={s.choice}>
          {files ? <Icon name="snapshot" size={16} className={s.fileIcon} /> : <FolderIcon database={sel?.database} />}
          <span className={s.choicePath} title={selected ?? ''}>{files ? selFile?.path ?? '' : selected ?? ''}</span>
          {forDatabase && sel && (full ? <span className={s.pick}>{t('folders.pickEmpty')}</span>
            : sel.database ? <DatabaseLabel opened={taken} /> : <span className={s.tag} data-new="true">{t('folders.newDatabase')}</span>)}
          {forModels && sel && (sel.database ? <span className={s.pick}>{t('folders.notDatabase')}</span> : <ModelsLabel n={sel.models} inUse={inUse(selected)} />)}
        </div>
        <Button variant="ghost" onClick={onClose}>{t('common.cancel')}</Button>
        <Button variant="primary" icon="check" disabled={!ready} onClick={() => pick(selected)}>{files ? t('folders.chooseFile') : t('folders.choose')}</Button>
      </>}>
      <FolderBrowser folders={folders} role="listbox" aria-label={t(`folders.title.${kind}`)}
        tools={<IconButton icon="plus" size="sm" label={t('folders.newFolder')} disabled={!dir || busy} onClick={() => setNaming(t('folders.newFolderName'))} />}>
        {naming != null && (
          <li className={s.row} data-on="true">
            <FolderIcon />
            <input className={s.nameInput} value={naming} autoFocus onFocus={(e) => e.target.select()}
              onChange={(e) => setNaming(e.target.value)} onBlur={createFolder}
              onKeyDown={(e) => { if (e.key === 'Enter') e.currentTarget.blur(); if (e.key === 'Escape') { e.stopPropagation(); setNaming(null); } }} />
          </li>
        )}
        {dir?.entries.map((e) => (
          <li key={e.path} role="option" aria-selected={selected === e.path} className={s.row} data-on={selected === e.path}
            onClick={() => select(e.path)} onDoubleClick={() => visit(e.path)}>
            <FolderIcon database={e.database} />
            <span className={s.name}>{e.name}</span>
            {e.database && <DatabaseLabel opened={opened(e.path)} />}
            {(e.models > 0 || inUse(e.path)) && <ModelsLabel n={e.models} inUse={inUse(e.path)} />}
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

/** How many index models there are in a folder. inUse: it is the one they are used from */
function ModelsLabel({ n, inUse }) {
  const t = useT();
  return (
    <>
      {inUse && <span className={s.opened}>{t('indexing.models.inUse')}</span>}
      {n ? <span className={s.tag}>{t('indexing.models.folder.count', { n })}</span> : <span className={s.opened}>{t('indexing.models.folder.none')}</span>}
    </>
  );
}
