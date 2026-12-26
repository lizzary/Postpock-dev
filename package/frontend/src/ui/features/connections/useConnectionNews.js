import { useEffect, useRef } from 'react';
import { useConnections } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { toast } from '../../components/feedback.jsx';
import { isPanelShown } from './ConnectionsPanel.jsx';
import { isSigningIn } from './SignIn.jsx';

/**
 * Checking a sign-in goes on when nobody looks at it any more: what comes of it is told wherever somebody is by then.
 * onShow(platformId): they want to see it
 */
export function useConnectionNews(onShow) {
  const t = useT();
  const list = useConnections();
  const before = useRef(new Map());
  const show = useRef(onShow);
  show.current = onShow;
  useEffect(() => {
    for (const { platformId, name, status, error } of list) {
      const was = before.current.get(platformId);
      before.current.set(platformId, status);
      if (was === status || !isSigningIn(was) || isPanelShown()) continue;
      const say = (key, tone) => toast(t(`connections.${key}`, { platform: name }), tone ? { tone, duration: 9000, action: { label: t('connections.show'), onClick: () => show.current(platformId) } } : { tone: 'ok', icon: 'plug' });
      if (status === 'connected') say('connected');
      else if (status === 'blocked') say('closeWindow', 'warn');
      else if (error) say('failed', 'warn');
    }
  }, [list, t]);
}
