import { useMemo, useRef, useState } from 'react';
import { useSpace } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { isTouch } from '../../lib/useNarrow.js';
import { Icon } from '../../icons/Icon.jsx';
import { DatabaseMark } from '../../components/database.jsx';
import { Avatar } from '../../components/media.jsx';
import { Button } from '../../components/controls.jsx';
import { Spinner } from '../../components/feedback.jsx';
import { PlatformMark } from '../../components/platform.jsx';
import s from './ScopePicker.module.css';

const norm = (x) => (x || '').normalize('NFKC').toLowerCase();
const MOST = 60;

/** Straight to any platform or author: the platforms, and with a few letters the authors as well. onPick(scope) */
export function ScopePicker({ current, onPick }) {
  const t = useT();
  const fmt = useFormat();
  const { data: library, loading, refetch } = useSpace({});
  const [query, setQuery] = useState('');
  const [at, setAt] = useState(0);
  const list = useRef(null);
  const q = norm(query.trim());
  const found = useMemo(() => {
    if (!library) return [];
    const platforms = library.parts, hit = (p) => norm(p.name).includes(q);
    if (!q) return [{ id: null, type: 'whole', bytes: library.sum.bytes }, ...platforms];
    const authors = platforms.flatMap((p) => p.parts.filter((a) => hit(a) || hit(p)).map((a) => ({ ...a, platform: p })));
    return [...platforms.filter(hit), ...authors.sort((a, b) => hit(b) - hit(a) || b.bytes - a.bytes)].slice(0, MOST);
  }, [library, q]);
  const pick = (x) => onPick(x.type === 'platform' ? { platformId: x.id } : x.type === 'author' ? { authorId: x.id } : {});
  const move = (to) => { const next = Math.max(0, Math.min(found.length - 1, to)); setAt(next); list.current.children[next]?.scrollIntoView({ block: 'nearest' }); };
  const keys = { ArrowDown: () => move(at + 1), ArrowUp: () => move(at - 1), Enter: () => found[at] && pick(found[at]) };
  return (
    <div className={s.picker}>
      <label className={s.search}>
        <Icon name="search" size={15} />
        <input autoFocus={!isTouch()} enterKeyHint="search" value={query} onChange={(e) => { setQuery(e.target.value); setAt(0); }} placeholder={t('stats.findScope')} spellCheck={false}
          onKeyDown={(e) => { if (keys[e.key] && !e.nativeEvent.isComposing) { e.preventDefault(); keys[e.key](); } }} />
      </label>
      {!library && <div className={s.none}>{loading ? <Spinner /> : <Button size="sm" onClick={refetch}>{t('common.retry')}</Button>}</div>}
      <ul ref={list} className={s.list} role="listbox" aria-label={t('stats.scope')} aria-busy={loading}>
        {found.map((x, i) => (
          <li key={x.id ?? 'whole'} role="option" aria-selected={x.id === current} data-at={i === at} className={s.option} onPointerEnter={() => setAt(i)} onClick={() => pick(x)}>
            {x.type === 'whole' ? <span className={s.whole}><Icon name="layers" size={13} /></span> : x.type === 'platform' ? <PlatformMark platform={x} size={22} /> : <Avatar src={x.avatar} name={x.name} size={24} />}
            <span className={s.name}>{x.type === 'whole' ? t('stats.whole') : x.name}{x.type === 'author' && <DatabaseMark id={x.databaseId} size={12} className={s.inDatabase} />}{x.platform && <span>{x.platform.name}</span>}</span>
            <span className={`${s.size} num`}>{fmt.bytes(x.bytes)}</span>
          </li>
        ))}
        {library && !found.length && <li className={s.none}>{t('picker.none')}</li>}
      </ul>
    </div>
  );
}
