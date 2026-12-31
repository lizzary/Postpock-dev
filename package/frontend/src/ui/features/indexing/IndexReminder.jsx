import { useEffect, useRef, useState } from 'react';
import { indexActions, useIndexing } from '../../../bridge/index.js';
import { useOverlays } from '../../../app/shell.jsx';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { useHoursSince } from './hoursAgo.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button } from '../../components/controls.jsx';
import { Portal, useAnchored, usePresence } from '../../components/overlay.jsx';
import { toast } from '../../components/feedback.jsx';
import s from './IndexReminder.module.css';

/**
 * What the automatic rules have to say: a card hanging from the index button (anchor), which is also where it leads. On a
 * phone it is `docked`: it stands on the bottom bar, over "More", where indexing is found. It takes no focus and stays until
 * it is answered; while a window is open it waits behind the scenes.
 */
export function IndexReminder({ anchor, docked }) {
  const t = useT();
  const fmt = useFormat();
  const { reminder } = useIndexing();
  const { stack, open } = useOverlays();
  const [shown, setShown] = useState(reminder);              // what it says stays readable while it leaves
  const { waiting = 0, unindexed = 0, lastIndexedAt } = shown ?? {}, hours = useHoursSince(lastIndexedAt);
  useEffect(() => { if (reminder) setShown(reminder); }, [reminder]);
  const card = useRef(null);
  const { mounted, state } = usePresence(!!reminder && !Object.values(stack).some((x) => x.open), 260);
  useAnchored(anchor, card, { placement: 'bottom-end', offset: 12, active: mounted && !docked });
  if (!mounted || !shown) return null;

  const byCount = shown.rules.includes('count') && waiting > 0;
  const age = hours < Infinity ? t('indexing.reminder.age', { n: fmt.number(Math.floor(hours)) }) : t('indexing.never');
  const go = () => {
    indexActions.dismissReminder();
    // the list with just those posts, if they are all of one kind
    open('index', shown.started ? { filter: 'queued' } : { filter: unindexed === waiting ? 'none' : unindexed ? 'all' : 'stale', pick: true });
  };
  const mute = async () => {
    if (!(await indexActions.muteReminders()).ok) return;
    toast(t('indexing.auto.muted'), { icon: 'bell-off', action: { label: t('common.undo'), onClick: () => indexActions.updateSettings({ remindersOff: false }) } });
  };
  return (
    <Portal>
      <aside ref={card} className={s.card} data-state={state} data-docked={docked} role="dialog" aria-label={t('indexing.title')}>
        <button type="button" className={s.close} onClick={indexActions.dismissReminder} aria-label={t('common.close')}><Icon name="close" size={15} /></button>
        <div className={s.main} role="status">
          {shown.covers.length > 0 && <span className={s.covers} aria-hidden="true">{shown.covers.map((url, i) => <span key={url} style={{ '--k': i }}><img src={url} alt="" draggable={false} /></span>)}</span>}
          <div className={s.text}>
            <h4 className="num">{byCount ? t('indexing.reminder.waiting', { n: fmt.number(waiting) }) : age}</h4>
            <p>{shown.started ? t('indexing.reminder.started') : !byCount ? t('indexing.reminder.ageWhy') : shown.rules.includes('age') ? age : t('indexing.reminder.why')}</p>
          </div>
        </div>
        <div className={s.actions}>
          <button type="button" className={s.mute} onClick={mute}>{t('indexing.reminder.never')}</button>
          <Button variant="primary" size="sm" onClick={go}>{t(shown.started ? 'indexing.reminder.progress' : 'indexing.reminder.open')}</Button>
        </div>
      </aside>
    </Portal>
  );
}
