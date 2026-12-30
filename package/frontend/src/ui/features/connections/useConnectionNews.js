import { useEffect, useRef } from 'react';
import { useConnections } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { toast } from '../../components/feedback.jsx';
import { isPanelShown } from './ConnectionsPanel.jsx';
import { isSigningIn, justConnected } from './SignIn.jsx';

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
    for (const connection of list) {
      const { platformId, name, status, error } = connection;
      const was = before.current.get(platformId);
      before.current.set(platformId, connection);
      if (!was || isPanelShown()) continue;
      const say = (key, tone) => toast(t(`connections.${key}`, { platform: name }), tone ? { tone, duration: 9000, action: { label: t('connections.show'), onClick: () => show.current(platformId) } } : { tone: 'ok', icon: 'plug' });
      // A fast failure may precede the first progress event.
      if (error && error !== was.error && was.progress?.kind !== 'refresh') say('failed', 'warn');
      // with another primary database there are other accounts, although nobody has signed in
      else if (isSigningIn(was.status) && justConnected(was, connection)) say('connected');
      else if (status === 'blocked' && was.status !== 'blocked') say('closeWindow', 'warn');
    }
  }, [list, t]);
}
