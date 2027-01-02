import { useOverlays } from '../../../app/shell.jsx';
import { Link, paths } from '../../../app/router.jsx';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { useNarrow } from '../../lib/useNarrow.js';
import { Icon } from '../../icons/Icon.jsx';
import { Arrangement, Looks, Miniature, Setting } from '../../components/arrangement.jsx';
import { Button, IconButton, Segmented, Select, Slider } from '../../components/controls.jsx';
import { Menu } from '../../components/Menu.jsx';
import { Pages } from '../../components/paging.jsx';
import { LEAST, cropFor, hangRows } from './arrange.js';
import s from './Tools.module.css';

const SORTS = ['published-desc', 'published-asc', 'archived-desc', 'title'];

/**
 * What stays in view above the posts: on the left what there is of this author; on the right which of the posts are shown, in
 * what order and how, each behind a button that says what it is set to; and at the end what can be done.
 * paging: see Pages · view: see useAuthorView, set(patch) · perRow: how many cards stand beside each other now, of `most` ·
 * stuck: the page is scrolled under it
 */
export function Tools({ author, paging, view, set, perRow, most, stuck, selecting, onSelect }) {
  const t = useT();
  const fmt = useFormat();
  const narrow = useNarrow();
  const { total } = paging;
  const sort = <Select size="sm" icon="sort" className={s.sort} value={view.sort} label={t('author.sort.label')} options={SORTS.map((value) => ({ value, label: t(`author.sort.${value}`) }))} onChange={(next) => set({ sort: next })} />;
  const arrangement = <PostArrangement view={view} set={set} perRow={perRow} most={most}>{narrow && sort}</PostArrangement>;
  return (
    <header className={s.toolbar} data-stuck={stuck}>
      <div className={s.views}>
        <h2 className={s.title}>{t('author.posts')}<span className={`${s.count} num`}>{fmt.number(total)}</span></h2>
        {author.stats.media > 0 && <Link to={paths.multimedia({ authorId: author.id })} className={s.toMultimedia}><Icon name="multimedia" size={20} />{t('multimedia.title')}<span className={`${s.count} num`}>{fmt.number(author.stats.media)}</span></Link>}
      </div>
      {total > 0 && (
        <div className={s.tools}>
          <Pages {...paging} />
          {!narrow && <>{sort}{arrangement}</>}
          <span className={s.gap} />
          {narrow && arrangement}
          <IconButton icon="select" size="sm" label={t('author.select')} active={selecting} onClick={onSelect} />
          <AddPost author={author} narrow={narrow} />
        </div>
      )}
    </header>
  );
}

/** A post is written at a press, and one that is written already brought in by the part beside it. On a phone both are behind the plus. */
function AddPost({ author, narrow }) {
  const t = useT();
  const { open } = useOverlays();
  const add = () => open('addPost', { authorId: author.id }), bringIn = () => open('import', { author });
  if (narrow) return <Menu icon="plus" size="sm" headed label={t('author.addPost')} className={s.plus} items={[{ icon: 'edit', label: t('author.addPost'), onClick: add }, { icon: 'import', label: t('import.title'), onClick: bringIn }]} />;
  return (
    <span className={s.add}>
      <Button variant="primary" size="sm" icon="plus" onClick={add}>{t('author.addPost')}</Button>
      <IconButton icon="import" size="sm" label={t('import.title')} onClick={bringIn} />
    </span>
  );
}

// ------------------------------------------------------------------ how they are shown
/** Side by side or one under the other, how many to a row, and what becomes of their covers. children: on a phone, what else can be set */
function PostArrangement({ view: { layout, crop }, set, perRow, most, children }) {
  const t = useT();
  const narrow = useNarrow();
  const grid = layout === 'grid', says = t('author.layout.nPerRow', { n: perRow });
  return (
    <Arrangement icon={grid ? 'tiles' : 'cols-1'} label={t('author.layout.label')} says={grid ? says : t('author.layout.single')}>
      {children}
      <Looks label={t('author.layout.label')} value={layout} onChange={(next) => set({ layout: next })}
        options={['grid', 'single'].map((x) => ({ value: x, label: t(`author.layout.${x}`), picture: <Miniature kind={x} width={WIDE} height={HIGH} boxes={cardsOf(x, perRow, crop, narrow)} /> }))} />
      <Setting label={says} off={!grid}>
        <Slider min={LEAST} max={most} value={perRow} disabled={!grid} label={t('author.layout.perRow')} says={says} onChange={(n) => set({ perRow: n })} />
      </Setting>
      <Setting label={t('author.layout.covers')}>
        <Segmented size="sm" label={t('author.layout.covers')} value={crop} onChange={(next) => set({ crop: next })} options={[{ value: true, label: t('author.layout.crop') }, { value: false, label: t('author.layout.whole') }]} />
      </Setting>
    </Arrangement>
  );
}

const WIDE = 116, HIGH = 62;     // the page very small, in px at its usual size
const COVERS = [0.75, 1.6, 1, 0.7, 1.4, 1.8, 0.8, 1.1, 0.72, 1.5];     // such as they come
/** Where its cards are. */
function cardsOf(layout, n, crop, phone) {
  const cards = [], single = layout === 'single', apart = single ? 5 : n > 5 ? 2.5 : 4, under = single ? 0 : 4.5;
  const shapes = Array.from({ length: single ? 3 : 32 }, (_, i) => COVERS[i % COVERS.length]);
  const hung = single ? shapes.map(() => ({ share: 0.32, ratio: 1.78 })) : crop ? shapes.map(() => ({ share: 1 / n, ratio: cropFor(n, phone) })) : hangRows(shapes, n, phone);
  let x = 0, y = 0;
  hung.forEach(({ share, ratio }, i) => {
    const w = (WIDE - (single ? 0 : (n - 1) * apart)) * share;
    if (i && (single || i % n === 0)) { y += cards[i - 1].h + under + apart; x = 0; }
    cards.push({ x, y, w, h: w / ratio });
    x += w + apart;
  });
  return cards;
}
