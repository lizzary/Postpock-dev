import { useCallback, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { previewUrl, useMediaItems } from '../../../bridge/index.js';
import { useFormat } from '../../lib/format.js';
import { useNarrow } from '../../lib/useNarrow.js';
import { calm } from '../../lib/motion.js';
import { Icon } from '../../icons/Icon.jsx';
import { postAt } from '../../pages/multimedia/plan.js';
import s from './Strip.module.css';

const SLOT = 62, SMALL = 52;     // px from one picture to the next
const BLOCK = 8;                 // pictures are put in and taken out so many at a time
const ENDS = 72, SMALL_ENDS = 20; // px before the first and after the last, which are clear of the top bar that way

/** The files before and after this one, to run along and pick from. Only those that can be seen are there, however long the list is. moments: see Lightbox · hidden: put away */
export function Strip({ ids, starts, i, moments, hidden, onPick }) {
  const fmt = useFormat();
  const flat = useNarrow(), slot = flat ? SMALL : SLOT, ends = flat ? SMALL_ENDS : ENDS;   // along the bottom, or down the side
  const box = useRef(null);
  const [from, setFrom] = useState(() => Math.max(0, Math.floor(i / BLOCK) * BLOCK - BLOCK));
  const [count, setCount] = useState(24);
  const shown = useMemo(() => ids.slice(from, from + count), [ids, from, count]);
  const get = useMediaItems(shown);
  const look = useCallback(() => {
    const el = box.current, at = (flat ? el.scrollLeft : el.scrollTop) - ends, length = flat ? el.clientWidth : el.clientHeight;
    setFrom(Math.max(0, Math.floor(at / slot / BLOCK - 0.5) * BLOCK));
    setCount(Math.ceil(length / slot / BLOCK + 2) * BLOCK);
  }, [flat, slot, ends]);
  const before = useRef(null);
  useLayoutEffect(() => {
    const el = box.current, to = ends + (i + 0.5) * slot - (flat ? el.clientWidth : el.clientHeight) / 2;
    // next door it glides; further away it is simply there
    const near = before.current != null && Math.abs(before.current - i) < 12 && !calm();
    before.current = i;
    el.scrollTo({ [flat ? 'left' : 'top']: to, behavior: near ? 'smooth' : 'auto' });
    look();
  }, [i, slot, ends, flat, look]);
  return (
    <nav className={s.strip} data-flat={flat} data-hidden={hidden} inert={hidden || undefined}>
      <div ref={box} className={s.run} style={{ '--ends': `${ends}px` }} onScroll={look} data-scrolls="">
        <div className={s.track} style={{ [flat ? 'width' : 'height']: ids.length * slot }}>
          {shown.map((id, k) => {
            const n = from + k, item = get(id);
            return (
              <button key={id} type="button" tabIndex={-1} className={s.one} data-on={n === i} data-new={n > 0 && postAt({ ids, starts }, n).from === n} style={{ [flat ? 'left' : 'top']: n * slot }} onClick={() => onPick(n)} aria-label={fmt.number(n + 1)} title={item?.post.title}>
                <span>{item?.preview ? <img src={moments?.[id]?.frame ?? previewUrl(item.previewSource, slot * window.devicePixelRatio)} alt="" draggable={false} decoding="async" /> : item && <Icon name={item.kind} size={18} />}{item && item.kind !== 'image' && <Icon name={item.kind === 'video' ? 'play' : 'music'} size={11} className={s.kind} />}</span>
              </button>
            );
          })}
        </div>
      </div>
    </nav>
  );
}
