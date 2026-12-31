import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import s from './Reach.module.css';

/**
 * What the indexes are good for right now: how much of the library fuzzy search and searching by image can find, or
 * what they are waiting for. A drawing for each, dashed while that way to search does not work.
 */
export function Reach({ coverage, ready, onModels }) {
  const t = useT();
  const fmt = useFormat();
  /** "all 7 posts, 2 of 3 documents and …": how much of each kind there is can be found */
  const finds = (kinds) => {
    const what = kinds.filter((k) => coverage[k].total).map((k) => { const { indexed: n, total } = coverage[k]; return t(`indexing.reach.${n === total && total > 1 ? 'all' : 'some'}.${k}`, { n: fmt.number(n), total: fmt.number(total) }); });
    return t('indexing.reach.finds', { what: [what.slice(0, -1).join(t('indexing.reach.comma')), what.at(-1)].filter(Boolean).join(t('indexing.reach.and')) });
  };
  const text = ['posts', 'documents', 'notes'], image = ['images', 'videos'], { indexed } = coverage.images;
  const busy = (kinds) => kinds.some((k) => coverage[k].queued > 0);
  const ways = [
    { id: 'text', Art: Words, name: t('indexing.reach.text'), says: ready.text ? finds(text) : t('indexing.needsTextModel'), busy: busy(text) },
    { id: 'image', Art: Pictures, name: t('indexing.reach.image'), busy: busy(image),
      says: !ready.image ? t(indexed ? 'indexing.reach.imagesWait' : 'indexing.reach.noImageModel', { n: fmt.number(indexed) }) : image.some((k) => coverage[k].total) ? finds(image) : t('indexing.reach.noImages') },
  ];
  return (
    <ul className={s.reach}>
      {ways.map(({ id, Art, name, says, busy }) => (
        <li key={id} className={s.way} data-on={!!ready[id]} data-busy={busy && !!ready[id]}>
          <Art />
          <div className={s.text}>
            <h3>{name}</h3>
            <p className="num">{says}{!ready[id] && <> <button type="button" onClick={onModels}>{t('indexing.chooseModel')}</button></>}</p>
          </div>
        </li>
      ))}
    </ul>
  );
}

/** A page of writing in which the words that belong together have found each other. */
const Words = () => (
  <svg className={s.art} viewBox="0 0 96 60" aria-hidden="true">
    <path className={s.ink} d="M8 12h17M33 12h9M66 12h20M8 24h8M42 24h22M72 24h12M8 36h22M38 36h7M71 36h15M8 48h11M46 48h16M70 48h9" />
    <path className={s.thread} d="M54 12C50 21 33 17 28 24S52 30 58 36 42 47 32 48" />
    <path className={s.word} d="M49 12h10M23 24h11M52 36h12M26 48h13" />
  </svg>
);
/** Pictures laid over one another, and the one that was looked for. */
const Pictures = () => (
  <svg className={s.art} viewBox="0 0 96 60" aria-hidden="true">
    <path className={s.ink} d="M30 11 9 15.5a2 2 0 0 0-1.5 2.4l5.5 26a2 2 0 0 0 2.4 1.5l12.600-2.700M66 13l19 3.200a2 2 0 0 1 1.7 2.300l-4.300 26a2 2 0 0 1-2.300 1.7L66 44M13 34l7-9 6 6" />
    <rect className={s.word} x="30" y="7" width="36" height="46" rx="2.5" />
    <path className={s.thread} d="M31 43l10-13 8 10 5-6 11 12" />
    <circle className={s.moon} cx="54" cy="19" r="4.5" />
  </svg>
);
