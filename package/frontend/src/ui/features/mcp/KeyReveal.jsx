import { useEffect, useRef } from 'react';
import { mcpClientConfig } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { Icon } from '../../icons/Icon.jsx';
import { CopyButton } from '../../components/share.jsx';
import { Dialog, useEscape } from '../../components/overlay.jsx';
import { Button } from '../../components/controls.jsx';
import s from './KeyReveal.module.css';

/** A key's secret, which is shown once: copy it, or the whole configuration for a client. */
export function KeyReveal({ secret, endpoint, regenerated, config: withConfig }) {
  const t = useT();
  const config = withConfig && mcpClientConfig(endpoint, secret);
  return (
    <div className={s.reveal}>
      <div className={s.head}>
        <span className={s.mark}><Icon name="key" size={18} /></span>
        <div>
          <div className={s.title}>{t(regenerated ? 'mcp.reveal.regenerated' : 'mcp.reveal.created')}</div>
          <p className={s.body}>{t('mcp.reveal.body')}</p>
        </div>
      </div>
      <div className={s.secret}>
        <code className={`${s.code} num`}>{secret}</code>
        <CopyButton text={secret} variant="secondary" />
      </div>
      {config && (
        <div className={s.config}>
          <div className={s.configHead}><span>{t('mcp.reveal.config')}</span><CopyButton text={config} label={t('mcp.reveal.copyConfig')} /></div>
          <pre className="num">{config}</pre>
        </div>
      )}
    </div>
  );
}

/** The same in a window of its own. Only its button closes it: a press beside it must not take away what cannot be shown again. */
export function SecretDialog({ shown, endpoint, serviceOn, onService, onDone }) {
  const t = useT(), kept = useRef(null);
  if (shown) kept.current = shown;                           // it stays as it is while the window fades, and is gone after that
  useEffect(() => { if (shown) return undefined; const id = setTimeout(() => { kept.current = null; }, 400); return () => clearTimeout(id); }, [shown]);
  useEscape(!!shown, () => {});
  const now = kept.current;
  return (
    <Dialog open={!!shown} onClose={onDone} dismissible={false} bare label={t(now?.regenerated ? 'mcp.reveal.regenerated' : 'mcp.reveal.created')} className={s.dialog}>
      {now && <KeyReveal key={now.secret} secret={now.secret} regenerated={now.regenerated} endpoint={endpoint} config />}
      {!serviceOn && <p className={s.off}><Icon name="info" size={15} /><span>{t('mcp.off')}</span><button type="button" onClick={onService}>{t('mcp.turnOn')}</button></p>}
      <footer className={s.foot}><Button variant="primary" icon="check" onClick={onDone}>{t('mcp.reveal.done')}</Button></footer>
    </Dialog>
  );
}
