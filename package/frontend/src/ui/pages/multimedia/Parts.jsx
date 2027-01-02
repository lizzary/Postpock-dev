import { useLayoutEffect, useRef, useState } from 'react';
import { Link, paths } from '../../../app/router.jsx';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { Icon } from '../../icons/Icon.jsx';
import { DatabaseMark } from '../../components/database.jsx';
import { Avatar, Picture } from '../../components/media.jsx';
import { PlatformMark } from '../../components/platform.jsx';
import s from './Parts.module.css';

/** One step further into the library: its platforms, or the authors of the one that is open. named: they are those with the words in their names, and can be both */
export function Parts({ parts, named }) {
  const t = useT();
  const fmt = useFormat();
  const strip = useRef(null);
  const [more, setMore] = useState({ left: false, right: false });
  const measure = () => { const el = strip.current; setMore({ left: el.scrollLeft > 4, right: el.scrollLeft + el.clientWidth < el.scrollWidth - 4 }); };
  useLayoutEffect(() => {
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(strip.current);
    return () => ro.disconnect();
  }, [parts.length]);
  const nudge = (d) => strip.current.scrollBy({ left: d * strip.current.clientWidth * 0.8, behavior: 'smooth' });
  return (
    <nav className={s.parts} aria-label={t(named ? 'search.scopes' : `multimedia.parts.${parts[0].type}`)} data-left={more.left} data-right={more.right}>
      {more.left && <button type="button" className={`${s.edge} ${s.left}`} onClick={() => nudge(-1)} aria-label={t('common.prev')}><Icon name="chevron-left" size={16} /></button>}
      <div ref={strip} className={s.strip} onScroll={measure}>
        {parts.map((p, i) => (
          <Link key={p.id} to={paths.multimedia(p.type === 'author' ? { authorId: p.id } : { platformId: p.id })} className={s.part} style={{ '--i': Math.min(i, 14) }} draggable={false}>
            {named ? (p.type === 'author' ? <Avatar src={p.avatar} name={p.name} size={36} /> : <PlatformMark platform={p} size={32} />) : (
              <span className={s.look}>
                <Picture src={p.preview} className={s.pic} />
                <span className={s.mark}>{p.type === 'author' ? <Avatar src={p.avatar} name={p.name} size={22} /> : <PlatformMark platform={p} size={20} />}</span>
              </span>
            )}
            <span className={s.text}><span className={s.name}>{p.name}</span>{p.type === 'author' && <DatabaseMark id={p.databaseId} size={12} />}<span className={`${s.count} num`}>{fmt.number(p.count)}</span></span>
          </Link>
        ))}
      </div>
      {more.right && <button type="button" className={`${s.edge} ${s.right}`} onClick={() => nudge(1)} aria-label={t('common.next')}><Icon name="chevron-right" size={16} /></button>}
    </nav>
  );
}
