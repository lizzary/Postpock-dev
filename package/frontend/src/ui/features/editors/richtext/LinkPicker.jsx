import { useEffect, useRef, useState } from 'react';
import { findTitles, useFoundPost } from '../../../../bridge/index.js';
import { useT } from '../../../../i18n/index.jsx';
import { addressOf, linkTarget } from '../../../lib/address.js';
import { useFormat } from '../../../lib/format.js';
import { Icon } from '../../../icons/Icon.jsx';
import { DatabaseMark } from '../../../components/database.jsx';
import { Picture } from '../../../components/media.jsx';
import s from './LinkPicker.module.css';

function useTitles(text) {
  const [result, setResult] = useState(null);
  useEffect(() => {
    if (!text) { setResult(null); return; }
    const request = new AbortController();
    const timer = setTimeout(async () => {
      const posts = await findTitles(text, request.signal).catch(() => []);
      if (!request.signal.aborted) setResult({ text, posts });
    }, 180);
    return () => { clearTimeout(timer); request.abort(); };
  }, [text]);
  return result?.text === text ? result.posts : null;
}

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
  const { data: pasted, settled } = useFoundPost(target?.postId ?? null);
  const matches = useTitles(target ? '' : text.trim());
  const posts = target?.postId ? (settled && pasted ? [pasted] : []) : (matches ?? []);
  const rows = target?.href ? [{ href: target.href }] : posts;
  const pick = (row) => { if (row) onPick(row.href ? { href: row.href } : { postId: row.id }, row.href ? undefined : row); };
  useEffect(() => { setAt(0); }, [matches, text]);
  useEffect(() => { list.current?.querySelector('[data-on="true"]')?.scrollIntoView({ block: 'nearest' }); }, [at]);

  const onKeyDown = (e) => {
    if (e.nativeEvent.isComposing) return;
    if (e.key === 'ArrowDown') { e.preventDefault(); setAt((i) => Math.min(rows.length - 1, i + 1)); }
    else if (e.key === 'ArrowUp') { e.preventDefault(); setAt((i) => Math.max(0, i - 1)); }
    else if (e.key === 'Enter') { e.preventDefault(); pick(rows[at]); }
  };
  const none = text.trim() && !rows.length && (target ? settled : matches != null);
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
                    <span className={s.meta}>{row.author.name}<DatabaseMark id={row.author.databaseId} size={12} className={s.inDatabase} /> · {fmt.dateSmart(row.publishedAt)}</span>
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
