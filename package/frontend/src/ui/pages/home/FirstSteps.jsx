import { useSyncScope } from '../../../bridge/index.js';
import { useOverlays } from '../../../app/shell.jsx';
import { useT } from '../../../i18n/index.jsx';
import { Icon } from '../../icons/Icon.jsx';
import { Button } from '../../components/controls.jsx';
import s from './FirstSteps.module.css';

const STEPS = [['connect', 'plug'], ['choose', 'users'], ['sync', 'sync']];
/** From one step to the next, as wide as it is made. */
const THREAD = 'M0 12C22 1 34 1 50 9S78 23 100 12 128 1 150 9 178 23 200 12';

/**
 * What stands in place of the library while there is nothing in it: the way there in three steps, sewn together as far as somebody has come.
 * The first is taken on the painting above (see ConnectBoard); the others lead to the sync page.
 */
export function FirstSteps({ home }) {
  const t = useT();
  const { open } = useOverlays();
  const { data: scope } = useSyncScope();
  const at = !home.platforms.some((p) => p.connection === 'connected') ? 0 : scope?.authors.some((a) => a.checkedAt) ? 2 : 1;
  return (
    <div className={s.first}>
      <h2>{t('home.first.title')}</h2>
      <div className={s.path} style={{ '--at': at }}>
        <svg className={s.thread} viewBox="0 0 200 24" preserveAspectRatio="none" aria-hidden="true"><path d={THREAD} /><path d={THREAD} className={s.sewn} /></svg>
        <ol>
          {STEPS.map(([id, icon], i) => (
            <li key={id} data-state={i < at ? 'done' : i === at ? 'now' : 'later'} aria-current={i === at ? 'step' : undefined}>
              <span className={s.stop}><Icon name={i < at ? 'check' : icon} size={i < at ? 24 : 25} label={i < at ? t('home.first.done') : undefined} /></span>
              <b>{t(`home.first.${id}.title`)}</b>
              <span>{t(`home.first.${id}.body`)}</span>
              {i === at && i > 0 && <Button variant="primary" iconRight="arrow-right" onClick={() => open('sync', { scope: 'home' })}>{t(`home.first.${id}.go`)}</Button>}
            </li>
          ))}
        </ol>
      </div>
      <p className={s.byHand}>
        {t('home.first.byHand')}
        <span>
          <Button variant="ghost" size="sm" icon="user-plus" onClick={() => open('newAuthor')}>{t('home.addAuthor')}</Button>
          <Button variant="ghost" size="sm" icon="plus" onClick={() => open('newPlatform')}>{t('home.addPlatform')}</Button>
        </span>
      </p>
    </div>
  );
}
