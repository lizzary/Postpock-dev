import { useOverlays } from '../../../app/shell.jsx';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { useNarrow } from '../../lib/useNarrow.js';
import { STACK_RATIO, stackOutline } from '../../art/land/stacks.js';
import { Icon } from '../../icons/Icon.jsx';
import { Painted } from '../../art/land/Painted.jsx';
import { kindColour, useColours } from './kinds.js';
import s from './Storage.module.css';

/** The parts of the database, and where each of them is looked after. */
const PARTS = [['files'], ['snapshots', 'backup'], ['index', 'index'], ['posts'], ['other']];

/** In words: `total`, what is `free` on the disk, and how long that `lasts`; `tight` when it is not for long. */
export function useStorageWords() {
  const t = useT();
  const fmt = useFormat();
  return ({ totalBytes, disk, growth }) => {
    // databases on several drives each fill up their own: how long that lasts can only be said of one
    const { drives, databases } = disk;
    const months = growth > 0 && drives.length < 2 ? disk.free / growth / 30.4 : Infinity;
    const time = months < 1 ? t('stats.storage.weeks', { n: Math.max(1, Math.floor(months * 4.3)) }) : months < 24 ? t('stats.storage.months', { n: Math.floor(months) }) : t('stats.storage.years', { n: Math.floor(months / 12) });
    const place = { disk: drives.join(t('common.and')), size: fmt.bytes(disk.free) }, free = t('stats.storage.free', place);
    // further away than a few years nobody can say
    return { total: t(databases > 1 ? 'stats.storage.totalOf' : 'stats.storage.total', { n: databases, size: fmt.bytes(totalBytes) }), free, lasts: months < 60 ? t('stats.storage.lasts', { ...place, time }) : free, tight: months < 2 };
  };
}

/** What the database takes up in all: a sentence, and a stack of straw for each of its parts. */
export function Storage({ stats }) {
  const t = useT();
  const words = useStorageWords()(stats);
  return (
    <section className={s.storage}>
      <div className={s.words}>
        <h2 className={s.title}>{t('stats.storage.title')}</h2>
        <p className="num">{words.total}</p>
        <p className="num" data-tight={words.tight}>{words.lasts}</p>
      </div>
      <Stacks storage={stats.storage} />
    </section>
  );
}

function Stacks({ storage }) {
  const t = useT();
  const fmt = useFormat();
  const { open } = useOverlays();
  const largest = Math.max(1, ...Object.values(storage));
  // the yield of a database that has only just been started is no large stack
  const most = (useNarrow() ? 78 : 128) * Math.min(1, Math.max(0.2, Math.sqrt(largest / 1024 ** 3)));
  return (
    <ul className={s.stacks}>
      {PARTS.map(([part, manager]) => {
        const label = <><span className={s.name}>{t(`stats.storage.${part}`)}{manager && <Icon name="arrow-right" size={13} />}</span><span className={`${s.size} num`}>{fmt.bytes(storage[part])}</span></>;
        return (
          <li key={part} className={s.part}>
            <Stack share={storage[part] / largest} seed={part.length * 7} most={most} />
            {manager ? <button type="button" className={s.label} onClick={() => open(manager)}>{label}</button> : <div className={s.label}>{label}</div>}
          </li>
        );
      })}
    </ul>
  );
}

/** A stack as large (in area) as its share of the largest one, which is `most` px wide. */
function Stack({ share, seed, most }) {
  const colours = useColours();
  const w = Math.round(share > 0 ? Math.max(5, most * Math.sqrt(share)) : 0), room = Math.round(w * 1.86 + 8), h = Math.ceil(w * STACK_RATIO + 10 + w * 0.12);
  if (!w) return <span className={s.stack} />;
  return (
    <span className={s.stack}>
      <Painted rank={1} w={room} h={h} job={{ type: 'stack', w, room, seed, colour: colours.archive, shade: colours.shade, dusk: colours.dusk }} style={{ marginLeft: -(room - w) / 2, marginRight: -(room - w) / 2 }}>
        <svg viewBox={`${-room / 2} ${-w * STACK_RATIO - 6} ${room} ${h}`} width={room} height={h}><polygon points={stackOutline(w).join(' ')} fill={kindColour('archive')} opacity="0.6" /></svg>
      </Painted>
    </span>
  );
}

/** The two largest parts in little, for the way to the page from the settings. */
export function StackMark({ storage }) {
  const parts = Object.values(storage).sort((a, b) => b - a).slice(0, 2);
  return <span className={s.mark} aria-hidden="true">{parts.map((n, i) => <Stack key={i} share={n / (parts[0] || 1)} seed={14 + i * 7} most={54} />)}</span>;
}
