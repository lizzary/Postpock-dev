import { useEffect, useRef, useState } from 'react';
import { accessActions, useAccess } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { isTouch } from '../../lib/useNarrow.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, Field, Switch } from '../../components/controls.jsx';
import { PasswordInput } from '../../components/password.jsx';
import { toast } from '../../components/feedback.jsx';
import { ServerAddresses } from '../server/ServerAddresses.jsx';
import { useOptimisticToggle } from '../../lib/useOptimisticToggle.js';
import s from './SettingsDialog.module.css';

/** A setting with a title, a line about what it does, its switch, and whatever it needs underneath. */
export function Block({ icon, title, desc, control, status, children, highlight, id }) {
  return (
    <section className={s.block} data-highlight={!!highlight} id={id}>
      <div className={s.blockHead}>
        <span className={s.blockIcon}><Icon name={icon} size={18} /></span>
        <div className={s.blockText}>
          <div className={s.blockTitle}>{title}{status}</div>
          {desc && <p className={s.blockDesc}>{desc}</p>}
        </div>
        {control}
      </div>
      {children && <div className={s.blockBody}>{children}</div>}
    </section>
  );
}

// ------------------------------------------------------------------ password login
/**
 * Off → turning the switch on asks for a new password; it takes effect when saved.
 * On  → change it (current + new) or turn it off (current), each in place.
 */
export function PasswordSetting({ highlight }) {
  const t = useT();
  const fmt = useFormat();
  const { password } = useAccess();
  const [mode, setMode] = useState(null);          // null | 'set' | 'change' | 'off'
  const [form, setForm] = useState({ current: '', next: '', confirm: '' });
  const [tried, setTried] = useState(false);
  const [wrong, setWrong] = useState(false);
  const [saving, setSaving] = useState(false);
  const first = useRef(null);
  const ref = useRef(null);
  const begin = (m) => { setMode(m); setForm({ current: '', next: '', confirm: '' }); setTried(false); setWrong(false); };
  // brought forward from elsewhere (e.g. the server-mode suggestion): start setting a password right away
  useEffect(() => {
    if (!highlight) return;
    ref.current?.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
    if (!password.enabled) begin('set');
  }, [highlight]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { if (mode && !isTouch()) requestAnimationFrame(() => first.current?.focus()); }, [mode]);
  const set = (patch) => { setForm((f) => ({ ...f, ...patch })); if ('current' in patch) setWrong(false); };
  const { minLength: min, maxLength: max } = password;
  const length = [...form.next].length;
  const needsNew = mode === 'set' || mode === 'change';
  const errors = {
    current: mode !== 'set' && wrong ? t('password.wrong') : null,
    next: needsNew && tried && (length < min ? t('password.tooShort', { n: min }) : length > max ? t('password.tooLong', { n: max }) : null),
    confirm: needsNew && tried && length >= min && form.confirm !== form.next ? t('password.mismatch') : null,
  };

  const submit = async (e) => {
    e.preventDefault();
    setTried(true);
    if (saving || (needsNew && (length < min || length > max || form.confirm !== form.next))) return;
    if (mode !== 'set' && !form.current) { setWrong(true); return; }
    setSaving(true);
    const res = mode === 'off' ? await accessActions.disablePassword(form.current) : await accessActions.setPassword({ current: form.current, next: form.next });
    setSaving(false);
    if (!res.ok) { if (res.error === 'wrong') setWrong(true); return; }
    toast(t(mode === 'off' ? 'password.disabled' : mode === 'change' ? 'password.changed' : 'password.enabled'), { tone: 'ok', icon: mode === 'off' ? 'unlock' : 'lock' });
    begin(null);
  };

  const checked = mode === 'set' || (password.enabled && mode !== 'off');
  return (
    <div ref={ref}>
      <Block icon="lock" title={t('password.title')} desc={t('password.desc')} highlight={!!highlight}
        control={<Switch checked={checked} label={t('password.title')} disabled={saving}
          onChange={(on) => { if (on) begin(password.enabled ? null : 'set'); else begin(password.enabled ? 'off' : null); }} />}>
        {mode ? (
          <form className={s.inlineForm} onSubmit={submit} data-mode={mode}>
            {mode !== 'set' && (
              <Field label={t('password.current')} error={errors.current}>
                <PasswordInput ref={first} autoComplete="current-password" value={form.current} invalid={!!errors.current} onChange={(e) => set({ current: e.target.value })} />
              </Field>
            )}
            {needsNew && (
              <div className={s.formPair}>
                <Field label={t('password.next')} error={errors.next}>
                  <PasswordInput ref={mode === 'set' ? first : undefined} value={form.next} invalid={!!errors.next} placeholder={t('password.placeholder', { n: min })} onChange={(e) => set({ next: e.target.value })} />
                </Field>
                <Field label={t('password.confirm')} error={errors.confirm}>
                  <PasswordInput value={form.confirm} invalid={!!errors.confirm} onChange={(e) => set({ confirm: e.target.value })} />
                </Field>
              </div>
            )}
            <div className={s.formActions}>
              <Button variant="ghost" size="sm" onClick={() => begin(null)} disabled={saving}>{t('common.cancel')}</Button>
              <Button type="submit" size="sm" variant={mode === 'off' ? 'danger' : 'primary'} loading={saving}>
                {t(mode === 'off' ? 'password.turnOff' : mode === 'change' ? 'password.saveChange' : 'password.save')}
              </Button>
            </div>
          </form>
        ) : password.enabled && (
          <div className={s.metaRow}>
            <span className={s.metaText}><Icon name="check-circle" size={14} className={s.okIcon} />{password.changedAt ? t('password.since', { date: fmt.date(password.changedAt.slice(0, 10)) }) : t('password.enabled')}</span>
            <Button variant="ghost" size="sm" icon="key" onClick={() => begin('change')}>{t('password.change')}</Button>
            <Button variant="ghost" size="sm" icon="lock" onClick={() => accessActions.lock()}>{t('password.lockNow')}</Button>
          </div>
        )}
      </Block>
    </div>
  );
}

// ------------------------------------------------------------------ server mode
/** The saved choice applies from the next start; until then both the address and the restart note are shown. */
export function ServerSetting({ onSuggestPassword }) {
  const t = useT();
  const { server, password } = useAccess();
  const [enabled, setEnabled] = useOptimisticToggle(server.enabled, accessActions.setServer);
  const pending = enabled !== server.running;
  const state = enabled ? (server.running ? 'running' : 'pendingOn') : server.running ? 'pendingOff' : null;
  return (
    <Block icon="broadcast" title={t('server.title')} desc={t('server.desc')}
      status={state && <span className={s.pill} data-state={state}><i />{t(`server.${state}`)}</span>}
      control={<Switch checked={enabled} label={t('server.title')} onChange={setEnabled} />}>
      {(enabled || server.running) && (
        <div className={s.serverBody}>
          {pending && (
            <p className={s.notice} data-tone="warn"><Icon name="refresh" size={15} />{t(enabled ? 'server.restartOn' : 'server.restartOff')}</p>
          )}
          {enabled && <ServerAddresses addresses={server.addresses} dim={!server.running} />}
          {enabled && !password.enabled && (
            <p className={s.notice} data-tone="info">
              <Icon name="info" size={15} />
              <span>{t('server.suggestPassword')}</span>
              <button type="button" className={s.noticeAction} onClick={onSuggestPassword}>{t('server.enablePassword')}</button>
            </p>
          )}
        </div>
      )}
    </Block>
  );
}
