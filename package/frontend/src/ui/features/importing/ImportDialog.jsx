// Posts out of Markdown files. The files lie on the computer PostPock runs on, together with the pictures and attachments
// they refer to, so that is where they are looked for, whatever device this is.
import { memo, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { importActions } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { useNarrow } from '../../lib/useNarrow.js';
import { useRowPicking } from '../../lib/useRowPicking.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, Checkbox, Tick } from '../../components/controls.jsx';
import { Dialog } from '../../components/overlay.jsx';
import { Spinner, toast } from '../../components/feedback.jsx';
import { FolderBrowser } from '../folders/FolderBrowser.jsx';
import { useFolders } from '../folders/useFolders.js';
import { AddOptionsButton } from '../indexing/AddOptions.jsx';
import folders from '../folders/FolderPicker.module.css';
import s from './ImportDialog.module.css';

const inside = (folder) => (folder.endsWith('\\') ? folder : `${folder}\\`);
/** How many of some files there are in each of the folders in a folder, however deep: folder → n */
function spread(paths, folder) {
  const from = inside(folder), n = new Map();
  for (const path of paths) {
    const end = path.startsWith(from) ? path.indexOf('\\', from.length) : -1;
    if (end > 0) n.set(path.slice(0, end), (n.get(path.slice(0, end)) ?? 0) + 1);
  }
  return n;
}
const NOTHING = { path: '', files: [], entries: [] };
let last = null;                 // the folder that was open when something was imported: the rest is probably there as well

/** author: { id, platformId, name }: whose posts they become */
export default function ImportDialog({ open, onClose, author, nonce }) {
  const t = useT();
  const fmt = useFormat();
  const narrow = useNarrow();
  const browser = useFolders(open, { accept: ['md'], start: (found) => [last, found?.places.find((p) => p.id === 'downloads')?.path] });
  const { dir, visit } = browser, here = dir ?? NOTHING;
  const [chosen, setChosen] = useState(() => new Map());          // path → file, from as many folders as somebody likes
  const [searched, setSearched] = useState(() => new Map());      // folder → the paths of all files in it and below it
  const [searching, setSearching] = useState(() => new Set());
  const [starting, setStarting] = useState(false);
  const life = useRef(null);
  useEffect(() => {
    if (!open) return undefined;
    setChosen(new Map()); setSearched(new Map()); setSearching(new Set());
    life.current = new AbortController();           // what is still searched when it is closed is not chosen the next time
    return () => life.current.abort();
  }, [open, nonce]);

  const put = useCallback((files, on) => setChosen((cur) => { const next = new Map(cur); for (const f of files) (on ? next.set(f.path, f) : next.delete(f.path)); return next; }), []);
  const pick = useRowPicking({ order: here.files.map((f) => f.path), isOn: (path) => chosen.has(path), set: (list, on) => { const those = new Set(list); put(here.files.filter((f) => those.has(f.path)), on); } });
  const picked = here.files.filter((f) => chosen.has(f.path)).length;

  // how many are chosen in every folder here, and how many there are, as far as that is known from searching it or one it is in
  const some = useMemo(() => spread(chosen.keys(), here.path), [chosen, here]);
  const total = useMemo(() => {
    const around = [...searched.keys()].filter((of) => inside(here.path).startsWith(inside(of))).sort((a, b) => b.length - a.length)[0];
    return spread(searched.get(around) ?? [], here.path);
  }, [searched, here]);
  const pickFolder = async ({ path, name }, all) => {
    if (all) { put([...chosen.values()].filter((f) => f.path.startsWith(inside(path))), false); return; }
    setSearching((cur) => new Set(cur).add(path));
    try {
      const { files, truncated } = await importActions.find(path, life.current.signal);
      setSearched((cur) => new Map(cur).set(path, files.map((f) => f.path)));
      put(files, true);
      if (truncated) toast(t('import.tooMany', { name, n: fmt.number(files.length) }), { tone: 'warn' });
      else if (!files.length) toast(t('import.noneIn', { name }));
    } catch { /* The request client reports it. */ }
    finally { setSearching((cur) => new Set([...cur].filter((x) => x !== path))); }
  };

  const start = async () => {
    setStarting(true);
    try {
      await importActions.start(author, [...chosen.values()]);
      last = dir?.path ?? last;
      onClose();
    } catch { /* The request client reports submission errors. */ }
    finally { setStarting(false); }
  };

  return (
    <Dialog open={open} onClose={onClose} size="lg" className={`${folders.dialog} ${s.dialog}`} title={<>{t('import.title')}<span className={s.for}>{author?.name}</span></>}
      footer={<>
        <div className={s.chosen}>
          <Pouch n={chosen.size} />
          <span className="num" role="status">{chosen.size ? t('sync.selected', { n: fmt.number(chosen.size) }) : t('import.choose')}</span>
          {chosen.size > 0 && <button type="button" onClick={() => setChosen(new Map())}>{t('common.clear')}</button>}
        </div>
        <span><AddOptionsButton where="onCreate" placement="top-end" short={narrow} /></span>
        <Button variant="ghost" onClick={onClose}>{t('common.cancel')}</Button>
        <Button variant="primary" icon="import" loading={starting} disabled={starting || !chosen.size} onClick={start}>{t('import.action')}</Button>
      </>}>
      <FolderBrowser folders={browser} className={s.browser} aria-label={t('import.title')}>
        {here.entries.map((e) => {
          const busy = searching.has(e.path), n = some.get(e.path) ?? 0, all = n > 0 && n === (searched.get(e.path)?.length ?? total.get(e.path));
          return (
            <li key={e.path} className={`${folders.row} ${s.folder}`}>
              {/* a library is no place to import from: its files belong to its posts */}
              {e.library ? <span className={s.tick} /> : (
                <button type="button" role="checkbox" aria-checked={all || (n > 0 && 'mixed')} aria-label={t('import.wholeFolder', { name: e.name })} className={s.tick} disabled={busy} onClick={() => pickFolder(e, all)}>
                  {busy ? <Spinner size={16} /> : <Tick state={all ? 'on' : n ? 'mixed' : 'off'} size={16} />}
                </button>
              )}
              <button type="button" className={s.into} onClick={() => visit(e.path)}>
                <Icon name={e.library ? 'database' : 'folder'} size={18} className={e.library ? folders.libIcon : folders.folderIcon} />
                <span className={folders.name}>{e.name}</span>
                {e.library && <span className={folders.tag}>{t('folders.library')}</span>}
                {n > 0 && <span className={`${s.count} num`}>{t('sync.selected', { n: fmt.number(n) })}</span>}
                <Icon name="chevron-right" size={16} className={s.go} />
              </button>
            </li>
          );
        })}
        {here.files.length > 0 && (
          <li className={s.all}>
            <Checkbox checked={picked === here.files.length} indeterminate={picked > 0 && picked < here.files.length} size={16} onChange={(on) => put(here.files, on)} label={<span className="num">{t('import.files', { n: fmt.number(here.files.length) })}</span>} />
          </li>
        )}
        {here.files.map((f) => <FileRow key={f.path} file={f} on={chosen.has(f.path)} pick={pick} />)}
        {dir && !here.files.length && <li className={s.none} data-alone={!here.entries.length}>{t('import.none')}</li>}
      </FolderBrowser>
    </Dialog>
  );
}

/** There can be thousands in a folder, and only those that are chosen or left out are drawn again. */
const FileRow = memo(function FileRow({ file, on, pick }) {
  const fmt = useFormat();
  return (
    <li className={s.item}>
      <div role="checkbox" aria-checked={on} aria-label={file.name} tabIndex={0} className={`${folders.row} ${s.file}`} {...pick(file.path)}>
        <Tick state={on ? 'on' : 'off'} size={16} />
        <Icon name="page" size={18} className={folders.fileIcon} />
        <span className={folders.name}>{file.name}</span>
        <span className={`${s.about} num`}><span>{fmt.dateSmart(file.modifiedAt)}</span><span>{fmt.bytes(file.size)}</span></span>
      </div>
    </li>
  );
});

/** The pocket of the mark: the pages that are going to be imported look out of it. */
const Pouch = ({ n }) => (
  <svg viewBox="0 0 40 40" className={s.pouch} data-n={Math.min(3, n)} aria-hidden="true">
    {/* nothing of a page is seen below the edge of the pocket */}
    <svg width="40" height="25">{[1, 2, 3].map((i) => <g key={i} className={s.sheet} data-i={i}><rect x="12" y="7" width="16" height="22" rx="1.8" /><path d="M15.5 11.5h9M15.5 15h6" /></g>)}</svg>
    <path className={s.cloth} d="M5 20a2 2 0 0 1 2-2h26a2 2 0 0 1 2 2v3.5A13.5 13.5 0 0 1 21.5 37h-3A13.5 13.5 0 0 1 5 23.5Z" />
    <path className={s.stitch} d="M9 21.8h22" />
  </svg>
);
