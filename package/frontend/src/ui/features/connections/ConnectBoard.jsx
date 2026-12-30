import { useEffect, useRef, useState } from 'react';
import { connectionActions, useConnections, useLibraries } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { connectionError } from '../../../i18n/errors.js';
import { useFormat } from '../../lib/format.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button } from '../../components/controls.jsx';
import { StatusDot } from '../../components/feedback.jsx';
import { usePresence } from '../../components/overlay.jsx';
import { PlatformMark } from '../../components/platform.jsx';
import { useShown } from './ConnectionsPanel.jsx';
import { SignIn, isSigningIn } from './SignIn.jsx';
import s from './ConnectBoard.module.css';

// A failed list refresh does not prevent using a connected account.
const failedLogin = (c) => !!c?.error && c.state !== 'connected';

/**
 * To begin with: the platforms there are, for somebody who has nothing in the library yet, and that is the primary one. Each is signed in to right here, and once one
 * is connected it says how many authors were found, and leads on to them.
 * tone 'art': it lies on a painting · onGo(): on to choosing authors; left out where that comes by itself
 */
export function ConnectBoard({ tone, onGo, className }) {
  const t = useT();
  const fmt = useFormat();
  const { primary } = useLibraries(), all = useConnections(), list = all.filter((c) => !c.databaseId || c.databaseId === primary?.id);
  useShown();
  const [pressed, setPressed] = useState(null);           // the platform that was chosen last
  const [asked, setAsked] = useState(null);               // …and the one whose window is about to open. What is shown below stays until then
  const connected = list.filter((c) => c.status === 'connected'), found = connected.reduce((n, c) => n + c.authors, 0);
  // what the lower part is about: the platform that was chosen, or whichever is being signed in to, or else that there are some now
  const at = list.find((c) => c.platformId === pressed && (isSigningIn(c.status) || failedLogin(c)))
    ?? list.find((c) => isSigningIn(c.status)) ?? connected.find((c) => c.platformId === pressed)
    ?? list.find(failedLogin) ?? connected.at(-1);
  const failed = failedLogin(at);
  const { mounted, state } = usePresence(!!at, 340);
  const last = useRef(at);                                // still there while it folds up
  if (at) last.current = at;
  const now = last.current;

  // the button that was pressed goes with the step it belonged to: the keyboard stays here
  const board = useRef(null), step = useRef(at?.status);
  useEffect(() => {
    if (step.current === at?.status) return;
    step.current = at?.status;
    if (document.activeElement === document.body) board.current.focus({ preventScroll: true });
  }, [at?.status]);

  const press = async (c) => {
    if (c.status === 'connected') { onGo?.(); return; }
    if (!isSigningIn(c.status)) {
      setAsked(c.platformId);
      try { await connectionActions.startLogin(c); } finally { setAsked(null); }
    }
    setPressed(c.platformId);
  };
  const says = (c) => (c.status === 'connected' ? t('connections.authors', { n: fmt.number(c.authors) }) : t(isSigningIn(c.status) ? 'connections.signingIn' : c.status === 'expired' ? 'connections.signInAgain' : 'sync.connect'));
  const names = connected.map((c) => c.name), platforms = [names.slice(0, -1).join(t('multimedia.and.comma')), names.at(-1)].filter(Boolean).join(t('multimedia.and.last'));
  return (
    <div ref={board} tabIndex={-1} className={`${s.board} ${className ?? ''}`} data-tone={tone} role="group" aria-label={t('connections.title')}>
      <div className={s.cells}>
        {list.map((c) => (
          <button key={c.platformId} type="button" className={s.cell} data-status={c.status} data-on={asked === c.platformId || (!asked && at?.platformId === c.platformId && (failed || isSigningIn(c.status)))} disabled={c.status === 'connected' && !onGo} onClick={() => press(c)}>
            <span className={s.mark}>
              <PlatformMark platform={c} size={38} />
              {c.status === 'connected' && <svg viewBox="-9 -9 18 18" className={s.star} aria-hidden="true"><path d="M0-8C.9-2.8 2.8-.9 8 0 2.8.9.9 2.8 0 8-.9 2.8-2.8.9-8 0-2.8-.9-.9-2.8 0-8Z" /></svg>}
            </span>
            <span className={s.names}><b>{c.name}</b><small className="num">{isSigningIn(c.status) && <StatusDot status={c.status} />}{says(c)}</small></span>
            <Icon name="arrow-right" size={17} className={s.go} />
          </button>
        ))}
      </div>
      {mounted && (
        <div className={s.fold} data-state={state} inert={!at}>
          <div>
            <div className={s.below}>
              {failedLogin(now) ? (
                <div className={s.failed} role="status">
                  <p><Icon name="alert" size={17} />{connectionError(t, now.error, now.name)}</p>
                  <Button variant="primary" size="sm" onClick={() => press(now)}>{t('connections.signInAgain')}</Button>
                </div>
              ) : (
                <SignIn key={now.platformId} connection={now} wide>
                  <div className={s.next}>
                    <p className="num">{t(found ? 'connections.found' : 'connections.nobody', { n: fmt.number(found), platforms })}</p>
                    {found > 0 && onGo && <Button variant="primary" iconRight="arrow-right" onClick={onGo}>{t('home.first.choose.go')}</Button>}
                  </div>
                </SignIn>
              )}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
