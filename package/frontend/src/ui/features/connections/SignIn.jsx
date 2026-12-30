import { useLayoutEffect, useRef } from 'react';
import { connectionActions, useAccess } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { calm } from '../../lib/motion.js';
import { Button } from '../../components/controls.jsx';
import { SignInArt } from './SignInArt.jsx';
import s from './SignIn.module.css';

const UNDER_WAY = new Set(['preparing', 'awaiting', 'verifying', 'blocked']);
/** Is somebody being signed in, from the opening of the window to the end of the check? */
export const isSigningIn = (status) => UNDER_WAY.has(status);

const TELLING = ['blocked', 'awaiting', 'verifying', 'preparing', 'expired', 'connected'];
/** One connection for each platform: of those that several libraries have to it, the one that matters most right now. */
export const mostTelling = (connections) => [...Map.groupBy(connections, (c) => c.platformId).values()]
  .map((same) => same.find((c) => c.status === TELLING.find((status) => same.some((x) => x.status === status))) ?? same[0]);

// Canceling a sign-in can also return to "connected" with the previous account.
export const justConnected = (was, now) => now.status === 'connected' && !now.error &&
  (was.state !== 'connected' || was.accountId !== now.accountId);

/**
 * Signing in to a platform, from the window that opens for it to the moment it is connected: how far it is, and what there
 * is to do. connection: see api.connections. While it leaves (it was canceled, or failed) it stays as it was last.
 * wide: the picture and what it says side by side · children: what there is to do once it is connected
 */
export function SignIn({ connection, wide, children }) {
  const t = useT();
  const fmt = useFormat();
  const { local } = useAccess();
  const last = useRef(connection);
  if (isSigningIn(connection.status) || connection.status === 'connected') last.current = connection;
  const { name, color, status, step, found, again, opened, closed, driver } = last.current;
  const phase = status === 'verifying' ? step : status === 'connected' ? 'done' : status;
  const box = useSmoothHeight(driver ? 'driver' : closed ? 'closed' : phase);
  const message = () => {
    if (driver) {
      const size = driver.total ? `${fmt.bytes(driver.done)} / ${fmt.bytes(driver.total)}` : fmt.bytes(driver.done);
      return t('connections.driver', { size });
    }
    if (status === 'preparing' || status === 'verifying') return t(`connections.steps.${step}`);
    if (closed) return t('connections.closed');
    if (again) return t('connections.stillOpen');
    return t(`connections.${status}${local ? '' : 'There'}`, { platform: name });
  };
  const button = (variant, label, action, icon) => <Button variant={variant} size="sm" icon={icon} data-autofocus={variant === 'primary' || undefined} onClick={() => action(connection)}>{t(label)}</Button>;
  return (
    <div className={s.signIn} data-wide={wide}>
      <SignInArt phase={phase} color={color} found={found} opened={opened} />
      <div ref={box} className={s.now} data-status={status === 'preparing' ? 'verifying' : status}>
        <p className={s.text} role="status">
          {status !== 'connected' && (
            <span key={phase} className={s.fresh} data-again={again}>
              {message()}
            </span>
          )}
        </p>
        {status !== 'connected' ? (
          <div key={status} className={`${s.actions} ${s.fresh}`}>
            {status === 'awaiting' && <>{button('primary', 'connections.iSignedIn', connectionActions.confirmLogin, 'check')}{button('ghost', 'connections.reopen', connectionActions.startLogin)}</>}
            {status === 'blocked' && button('primary', 'connections.iClosed', connectionActions.confirmLogin, 'check')}
            {button('quiet', 'common.cancel', connectionActions.cancelLogin)}
          </div>
        ) : children && <div className={s.fresh}>{children}</div>}
      </div>
    </div>
  );
}

/** For a box that takes the height of what is in it: when that is something else, it grows or shrinks to it instead of jumping. */
function useSmoothHeight(content) {
  const ref = useRef(null), before = useRef(null);
  useLayoutEffect(() => {
    const el = ref.current, running = el.getAnimations(), seen = running.length ? el.offsetHeight : before.current;
    for (const a of running) a.cancel();
    before.current = el.offsetHeight;
    if (seen != null && seen !== before.current && !calm()) el.animate({ height: [`${seen}px`, `${before.current}px`] }, { duration: 340, easing: 'cubic-bezier(0.22, 1, 0.36, 1)' });
  }, [content]);
  return ref;
}
