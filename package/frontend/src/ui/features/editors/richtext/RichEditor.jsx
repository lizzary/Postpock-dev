// The rich text editor for the body of a post: formatting, Markdown, and the app's own blocks (pictures, players, files,
// link cards) in one continuous text that looks the way it will be read.
import { useContext, useEffect, useImperativeHandle, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react';
import { createPortal } from 'react-dom';
import { libraryActions } from '../../../../bridge/index.js';
import { useT } from '../../../../i18n/index.jsx';
import { addressOf } from '../../../lib/address.js';
import { chooseFiles } from '../../../lib/files.js';
import { BringFile } from '../useUploads.js';
import { useNarrow } from '../../../lib/useNarrow.js';
import { Button, IconButton } from '../../../components/controls.jsx';
import { Popover } from '../../../components/overlay.jsx';
import { toDoc } from './blocks.js';
import { canLink, insertBlocks, linkAt, linkToCard, removeLink, setLink } from './commands.js';
import { InsertMenu } from './InsertMenu.jsx';
import { LinkPicker } from './LinkPicker.jsx';
import { schema } from './schema.js';
import { Session } from './session.js';
import { PhoneTools, Toolbar } from './Toolbar.jsx';
import { Unit } from './units.jsx';
import s from './RichEditor.module.css';

/**
 * saved: the blocks of the body as it was · body: what to show, `saved` or a document from onChange (unsaved work)
 * onChange(body): after every change. It is `saved` itself again once everything has been undone; otherwise a document,
 *   which toBlocks() turns into blocks.
 * ref: { focus(index?) } — puts the caret at the start, or into the block with that index.
 */
export function RichEditor({ ref, saved, body, onChange, label, lang }) {
  const t = useT();
  const [start] = useState(() => toDoc(saved));
  const [session] = useState(() => new Session(body === saved ? start : body, {}));
  const status = useSyncExternalStore(session.subscribe, session.getSnapshot);
  const narrow = useNarrow();
  const place = useRef(null);
  const [linking, setLinking] = useState(null);        // the link window: { target } (null for a new link)

  // ---------------------------------------------------------------- putting things in
  const bring = useContext(BringFile);
  const addFiles = async (files, at, kind) => {
    if (!session.view) return;
    const { doc } = session.view.state;
    const units = [];
    for (const chosen of files) {
      const file = await bring(chosen);
      if (!session.view) return;
      if (file) units.push(schema.node(kind === 'file' || file.kind === 'attachment' ? 'file' : file.kind, { file }));
    }
    if (!units.length || !session.view) return;
    // a position is only good for the text it was taken from
    session.run(insertBlocks(units, session.view.state.doc === doc ? at : undefined));
  };
  const put = async (item) => {
    session.closeMenu({ erase: true });
    if (item.file) addFiles(await chooseFiles(item.file, { multiple: true }), undefined, item.file);
    else session.run(item.command);
  };

  // ---------------------------------------------------------------- links
  const openLink = () => {
    const { state } = session.view;
    if (canLink(state)) setLinking({ target: linkAt(state)?.target ?? null });
  };
  const toCard = async () => {
    const { target, from, to } = linkAt(session.view.state), text = session.view.state.doc.textBetween(from, to);
    setLinking(null);
    let post;
    try { post = target.postId && await libraryActions.findPost(target.postId); }
    catch { return; }
    if (session.view) session.run(linkToCard(target.postId
      ? { postId: target.postId, title: post?.title, description: post?.summary, image: post?.cover?.url, missing: !post }
      : { href: target.href, title: text === target.href ? '' : text }));
  };
  const atSelection = useMemo(() => ({
    getBoundingClientRect: () => { const c = session.view.coordsAtPos(session.view.state.selection.from); return new DOMRect(c.left, c.top, 0, c.bottom - c.top); },
  }), [session]);

  // ---------------------------------------------------------------- the view
  useLayoutEffect(() => {
    Object.assign(session.host, { onDoc: (doc) => onChange(doc.eq(start) ? saved : doc), openLink, addFiles, languageLabel: t('editor.language') });
  });
  useLayoutEffect(() => {
    session.mount(place.current, { 'aria-label': label, lang });
    return () => session.unmount();
  }, [session]); // eslint-disable-line react-hooks/exhaustive-deps
  // a file dropped beside the text must not make the browser leave the page for it
  useEffect(() => {
    const refuse = (e) => { if (e.dataTransfer?.types.includes('Files')) e.preventDefault(); };
    window.addEventListener('dragover', refuse);
    window.addEventListener('drop', refuse);
    return () => { window.removeEventListener('dragover', refuse); window.removeEventListener('drop', refuse); };
  }, []);
  useImperativeHandle(ref, () => ({ focus: (index) => session.focusBlock(index) }), [session]);

  const shown = useRef(linking);
  if (linking) shown.current = linking;                // the window keeps its content while it closes
  return (
    <div className={s.editor} style={{ '--hint-empty': JSON.stringify(t('editor.hintEmpty')), '--hint-line': JSON.stringify(t('editor.hintLine')) }}>
      {!narrow && <Toolbar session={session} status={status} onItem={put} onLink={openLink} />}
      <div className={s.page}>
        <div ref={place} />
        <AddButton session={session} status={status} />
      </div>
      {narrow && <PhoneTools session={session} status={status} onItem={put} onLink={openLink} />}
      {status.units.map((u) => createPortal(<Unit unit={u} node={u.node} />, u.dom, u.key))}
      <InsertMenu session={session} menu={status.menu} onChoose={put} />
      <Popover open={!!linking} onClose={() => setLinking(null)} anchor={atSelection} placement="bottom-start" label={t('editor.link')}>
        <div className={s.linkWindow}>
          <LinkPicker initial={shown.current?.target ? addressOf(shown.current.target) : ''}
            onPick={(target, post) => { setLinking(null); session.run(setLink(target, post?.title ?? addressOf(target))); }} />
          {shown.current?.target && (
            <div className={s.linkActions}>
              <Button variant="ghost" size="sm" icon="link-card" onClick={toCard}>{t('editor.toCard')}</Button>
              <Button variant="ghost" size="sm" icon="unlink" onClick={() => { setLinking(null); session.run(removeLink); }}>{t('editor.removeLink')}</Button>
            </div>
          )}
        </div>
      </Popover>
    </div>
  );
}

/** Beside an empty line: the insert menu for the pointer. */
function AddButton({ session, status }) {
  const t = useT();
  const [top, setTop] = useState(null);
  useLayoutEffect(() => {
    const line = status.emptyLine == null ? null : session.view?.nodeDOM(status.emptyLine);
    setTop(line ? line.offsetTop : null);
  }, [session, status]);
  if (top == null) return null;
  return (
    <span className={s.add} style={{ top }} onMouseDown={(e) => e.preventDefault()}>
      <IconButton icon="plus" size="sm" label={t('editor.insert')} placement="left" onClick={() => session.openMenu()} />
    </span>
  );
}
