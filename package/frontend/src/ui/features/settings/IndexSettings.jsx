import { useIndexing } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { useHoursAgo } from '../indexing/hoursAgo.js';
import { Icon } from '../../icons/Icon.jsx';
import { ProgressRing } from '../../components/feedback.jsx';
import { ModelLists } from '../indexing/ModelLists.jsx';
import s from './SettingsDialog.module.css';

/** The way to the index page, with how much is indexed, and the index models (the same lists as there). */
export function IndexSetting({ onOpen }) {
  const t = useT();
  const fmt = useFormat();
  const { coverage: { posts }, lastIndexedAt } = useIndexing();
  const ago = useHoursAgo(lastIndexedAt);
  return (
    <>
      <button type="button" className={s.keysCard} onClick={onOpen}>
        <ProgressRing value={posts.total ? posts.indexed / posts.total : 0} size={44} stroke={2.4} className={s.indexRing}><Icon name="index" size={19} /></ProgressRing>
        <span className={s.backupText}>
          <span className={s.backupTitle}>{t('indexing.settings.card')}</span>
          <span className={`${s.backupMeta} num`}>{t('indexing.settings.meta', { n: fmt.number(posts.indexed), total: fmt.number(posts.total) })}</span>
          <span className={`${s.backupMeta} num`}>{lastIndexedAt ? t('indexing.lastIndexed', { time: ago }) : t('indexing.never')}</span>
        </span>
        <span className={s.backupGo}>{t('settings.open')}<Icon name="arrow-right" size={15} /></span>
      </button>
      <div className={s.modelLists}><ModelLists /></div>
    </>
  );
}
