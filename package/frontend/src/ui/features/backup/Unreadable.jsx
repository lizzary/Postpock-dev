import { useLayoutEffect, useRef, useState } from 'react';
import { useAccess, useSettings } from '../../../bridge/index.js';
import { errorText, troubleText } from '../../../i18n/errors.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { Painted } from '../../art/land/Painted.jsx';
import { cornersOf, labelOf, layStudio } from '../../art/land/turned.js';
import { Button } from '../../components/controls.jsx';
import { CopyButton } from '../../components/share.jsx';
import { snapshotTitle } from './Timeline.jsx';
import s from './Unreadable.module.css';

/**
 * In place of the timeline while the snapshots of a database cannot be read: why that is, what can be done about it, and that nothing else is affected.
 * trouble: see snapshotTrouble; null when they could not be read for another reason, error · folder: of the database · checking: they are being read again · onCheck()
 */
export function Unreadable({ trouble, error, folder, checking, onCheck }) {
  const t = useT();
  const fmt = useFormat();
  const { version } = useSettings(), { local } = useAccess();
  const { kind, found, snapshot, report } = trouble ?? {}, newer = kind === 'newer' && !!snapshot;
  const hint = ['damaged', 'access'].includes(kind) && t(`backup.unread.${kind}`);
  const details = report ?? error?.explanation;
  return (
    <div className={s.body}>
      <Studio paper={newer && [snapshotTitle(t, fmt, snapshot), fmt.date(snapshot.createdAt), t('backup.unread.madeWith', { version: found })]} />
      <section className={s.words}>
        <h3>{t(newer ? 'backup.unread.update' : 'backup.unread.title')}</h3>
        <p role="alert">{newer ? t('backup.unread.newer', { name: snapshotTitle(t, fmt, snapshot), found, version }) : trouble ? troubleText(t, trouble) : errorText(t, error)}</p>
        {newer && !local && <p>{t('backup.unread.there')}</p>}
        {hint && <p>{hint}</p>}
        {hint && folder && <p className={s.folder}><span>{folder}</span><CopyButton text={folder} iconOnly /></p>}
        <p>{t(newer ? 'backup.unread.safe' : 'backup.unread.fine')}</p>
        {!newer && (
          <div className={s.actions}>
            <Button variant="primary" icon="refresh" loading={checking} disabled={checking} onClick={onCheck}>{t('backup.unread.again')}</Button>
            {details && <CopyButton text={details} label={t('backup.unread.copy')} size="md" />}
          </div>
        )}
      </section>
    </div>
  );
}

const SETTLED = 160;             // ms: it is painted anew once another size has settled
/** Canvases that are turned to the wall, at night. paper: the lines on the piece of paper on the one in front, or false when that one has lost its cloth */
function Studio({ paper }) {
  const box = useRef(null);
  const [room, setRoom] = useState(null);
  useLayoutEffect(() => {
    let timer = 0;
    const measure = () => { const { clientWidth: w, clientHeight: h } = box.current; setRoom((cur) => (cur?.w === w && cur.h === h ? cur : { w, h })); };
    measure();
    const ro = new ResizeObserver(() => { clearTimeout(timer); timer = setTimeout(measure, SETTLED); });
    ro.observe(box.current);
    return () => { ro.disconnect(); clearTimeout(timer); };
  }, []);
  return <div ref={box} className={s.studio} aria-hidden="true">{room?.w > 0 && room.h > 0 && <Picture {...room} paper={paper} />}</div>;
}
function Picture({ w, h, paper }) {
  // it is laid out for a room of a certain size. In a smaller one everything is smaller, the brush as well
  const scale = w > h ? Math.min(1, h / 410, w / 560) : Math.min(1.1, w / 470, h / 560), W = Math.round(w / scale), H = Math.round(h / scale), bare = !paper;
  const { canvases } = layStudio(W, H, bare), front = canvases.at(-1), label = paper && labelOf(front);
  return (
    <>
      <Painted w={w} h={h} rank={0} job={{ type: 'studio', w: W, h: H, bare }}>
        <svg className={s.plain} viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none">{canvases.map((c, i) => <polygon key={i} points={cornersOf(c).join(' ')} data-bare={!!c.bare} />)}</svg>
      </Painted>
      {label && (
        <span className={s.paper} style={{ left: label.x * scale, top: label.y * scale, width: label.w * scale, height: label.h * scale, rotate: `${label.turn}rad`, fontSize: 15 * scale }}>
          <b className="kai">{paper[0]}</b><span className="num">{paper[1]}</span><span className="num">{paper[2]}</span>
        </span>
      )}
    </>
  );
}
