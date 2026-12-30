import { useEffect, useRef, useState } from 'react';
import { useConnections, connectionActions, useLibraries } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { connectionError } from '../../../i18n/errors.js';
import { useFormat } from '../../lib/format.js';
import { calm } from '../../lib/motion.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button } from '../../components/controls.jsx';
import { StatusDot } from '../../components/feedback.jsx';
import { LibraryTag } from '../../components/library.jsx';
import { usePresence } from '../../components/overlay.jsx';
import { PlatformMark } from '../../components/platform.jsx';
import { SignIn, isSigningIn, justConnected } from './SignIn.jsx';
import s from './ConnectionsPanel.module.css';

let shown = 0;
/** Are the connections on the screen somewhere? Then everybody sees what becomes of them. */
export const isPanelShown = () => shown > 0;
/** For whatever has them on the screen. */
export const useShown = () => useEffect(() => { shown++; return () => { shown--; }; }, []);

/** Every supported platform with its connection, and signing in to it. Each library has accounts of its own. focus: the key of the connection it is about */
export function ConnectionsPanel({ focus }) {
  const t = useT();
  const list = useConnections();
  const { several } = useLibraries();
  useShown();
  const platforms = (some) => <ul>{some.map((c) => <Platform key={c.key} connection={c} focus={focus === c.key} />)}</ul>;
  return (
    <div className={s.panel}>
      <header className={s.head}>
        <h3 className={s.title}>{t('connections.title')}</h3>
        {several && <p className={s.each}>{t('connections.each')}</p>}
      </header>
      <div className={s.list}>
        {several ? [...Map.groupBy(list, (c) => c.databaseId)].map(([id, some]) => <section key={id}><LibraryTag id={id} className={s.library} />{platforms(some)}</section>) : platforms(list)}
      </div>
    </div>
  );
}

function Platform({ connection: c, focus }) {
  const t = useT();
  const fmt = useFormat();
  const item = useRef(null);
  const underWay = isSigningIn(c.status);
  // that it went well stays to be seen for a moment
  const [was, setWas] = useState(c), [through, setThrough] = useState(false);
  if (was.status !== c.status) {
    setWas(c);
    setThrough(isSigningIn(was.status) && justConnected(was, c));
  }
  useEffect(() => { if (!through) return undefined; const id = setTimeout(() => setThrough(false), 2100); return () => clearTimeout(id); }, [through]);
  const { mounted, state } = usePresence(underWay || through, 340);

  const reveal = () => item.current.scrollIntoView({ block: 'nearest', behavior: calm() ? 'auto' : 'smooth' });
  useEffect(() => { if (focus) reveal(); }, [focus]);
  // the button that was pressed goes with the step it belonged to: the keyboard stays with the platform
  const step = useRef(c.status);
  useEffect(() => {
    if (step.current === c.status) return;
    step.current = c.status;
    if (document.activeElement === document.body) item.current.focus({ preventScroll: true });
  }, [c.status]);

  const signIn = (variant, label) => <Button variant={variant} size="sm" onClick={() => connectionActions.startLogin(c)}>{label}</Button>;
  return (
    <li ref={item} tabIndex={-1} className={`${s.item} ${focus ? s.focus : ''} ${underWay ? s.underWay : ''}`} data-status={c.status}>
      <div className={s.row}>
        <PlatformMark platform={{ name: c.name, color: c.color, icon: c.icon }} size={34} />
        <div className={s.info}>
          <div className={s.name}>{c.name}</div>
          <div className={s.status}>
            <StatusDot status={c.status} />
            <span>{t(`status.${c.status}`)}</span>
            {c.status === 'connected' && c.account && <span className={s.account}>· {c.account}</span>}
          </div>
        </div>
        {c.status === 'connected' && <Button variant="ghost" size="sm" onClick={() => connectionActions.disconnect(c)}>{t('connections.disconnect')}</Button>}
        {c.status === 'disconnected' && signIn('secondary', t('connections.signIn', { platform: c.name }))}
        {c.status === 'expired' && signIn('primary', t('connections.signInAgain'))}
      </div>

      {c.error ? <p className={`${s.note} ${s.failed}`} role="status"><Icon name="alert" size={15} />{connectionError(t, c.error, c.name)}</p>
        : c.status === 'expired' && <p className={s.note}>{t('connections.expiredBody')}</p>}
      {c.status === 'connected' && <p className={`${s.note} num`}>{c.authors ? t('connections.authors', { n: fmt.number(c.authors) }) : t('connections.noAuthors')}</p>}

      {mounted && (
        <div className={s.fold} data-state={state} inert={!underWay} onTransitionEnd={(e) => { if (e.target === e.currentTarget && underWay) reveal(); }}>
          <div><SignIn connection={c} /></div>
        </div>
      )}
    </li>
  );
}
