import { useEffect, useRef, useState } from 'react';
import { useFoundPost, useSearch } from '../../../../bridge/index.js';
import { useT } from '../../../../i18n/index.jsx';
import { addressOf, linkTarget } from '../../../lib/address.js';
import { useFormat } from '../../../lib/format.js';
import { Icon } from '../../../icons/Icon.jsx';
import { Picture } from '../../../components/media.jsx';
import s from './LinkPicker.module.css';

const BY_TITLE = { platforms: [], authors: [], title: true, body: false, image: false, files: false };

/**
 * Where a link leads: an address, or a post of the library found by its title (or pasted as an address too).
 * onPick({ href }) | onPick({ postId }, post)
 * Inside the text (a link card) it is plain <div>s: lists and paragraphs there are the post's own.
 */
export function LinkPicker({ initial = '', onPick, autoFocus }) {
  const t = useT();
  const fmt = useFormat();
  const [text, setText] = useState(initial);
  const [at, setAt] = useState(0);
  const list = useRef(null);
  const target = linkTarget(text);
  const { data: pasted, loading: looking } = useFoundPost(target?.postId ?? null);
  const { data: found, loading: searching, settledText } = useSearch(target ? '' : text, BY_TITLE);
  const posts = target?.postId ? (pasted ? [pasted] : []) : found.posts.map((h) => ({ ...h.post, author: h.author }));
  const rows = target?.href ? [{ href: target.href }] : posts;
  const pick = (row) => { if (row) onPick(row.href ? { href: row.href } : { postId: row.id }, row.href ? undefined : row); };
  useEffect(() => { setAt(0); }, [settledText, text]);
  useEffect(() => { list.current?.querySelector('[data-on="true"]')?.scrollIntoView({ block: 'nearest' }); }, [at]);

  const onKeyDown = (e) => {
    if (e.nativeEvent.isComposing) return;
    if (e.key === 'ArrowDown') { e.preventDefault(); setAt((i) => Math.min(rows.length - 1, i + 1)); }
    else if (e.key === 'ArrowUp') { e.preventDefault(); setAt((i) => Math.max(0, i - 1)); }
    else if (e.key === 'Enter') { e.preventDefault(); pick(rows[at]); }
  };
  const none = text.trim() && !rows.length && !looking && !searching && (target || settledText === text.trim());
  return (
    <div className={s.picker} data-own="">
      <label className={s.field}>
        <Icon name="link" size={16} />
        <input value={text} onChange={(e) => setText(e.target.value)} onKeyDown={onKeyDown} placeholder={t('editor.linkHint')} spellCheck={false}
          autoFocus={autoFocus} data-autofocus="" onFocus={(e) => e.currentTarget.select()} />
      </label>
      {rows.length > 0 && (
        <div ref={list} className={s.rows}>
          {rows.map((row, i) => (
            <button key={row.id ?? 'address'} type="button" className={s.row} data-on={i === at} onPointerEnter={() => setAt(i)} onClick={() => pick(row)}>
              {row.href
                ? <><span className={s.mark}><Icon name="globe" size={16} /></span><span className={s.title}>{addressOf(row)}</span></>
                : (
                  <>
                    <Picture src={row.cover?.url} className={s.cover} />
                    <span className={s.title}>{row.title}</span>
                    <span className={s.meta}>{row.author.name} · {fmt.dateSmart(row.publishedAt)}</span>
                  </>
                )}
            </button>
          ))}
        </div>
      )}
      {none && <div className={s.none}>{target ? t('post.missing') : t('search.none')}</div>}
    </div>
  );
}
