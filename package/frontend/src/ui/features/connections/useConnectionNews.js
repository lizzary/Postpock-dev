import { useEffect, useRef } from 'react';
import { useConnections } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { toast } from '../../components/feedback.jsx';
import { useWithLibrary } from '../../components/library.jsx';
import { isPanelShown } from './ConnectionsPanel.jsx';
import { justConnected } from './SignIn.jsx';

/**
 * Checking a sign-in goes on when nobody looks at it any more: what comes of it is told wherever somebody is by then.
 * onShow(key): they want to see that connection
 */
export function useConnectionNews(onShow) {
  const t = useT();
  const list = useConnections();
  const withLibrary = useWithLibrary();
  const before = useRef(new Map());
  const show = useRef(onShow);
  show.current = onShow;
  useEffect(() => {
    for (const connection of list) {
      const { key, databaseId, name, status, error } = connection;
      const was = before.current.get(key);
      before.current.set(key, connection);
      if (!was || isPanelShown()) continue;
      const say = (what, tone) => toast(t(`connections.${what}`, { platform: withLibrary(name, databaseId) }), tone ? { tone, duration: 9000, action: { label: t('connections.show'), onClick: () => show.current(key) } } : { tone: 'ok', icon: 'plug' });
      // A fast failure may precede the first progress event.
      if (error && error !== was.error && was.progress?.kind !== 'refresh') say('failed', 'warn');
      else if (justConnected(was, connection)) say('connected');
      else if (status === 'blocked' && was.status !== 'blocked') say('closeWindow', 'warn');
    }
  }, [list, t]); // eslint-disable-line react-hooks/exhaustive-deps
}
