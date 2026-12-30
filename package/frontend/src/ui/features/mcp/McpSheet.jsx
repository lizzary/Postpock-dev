import { useEffect, useMemo, useRef, useState } from 'react';
import { accessActions, mcpActions, useAccess, useAuthorDirectory, useMcpKeys } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { isTouch, useNarrow } from '../../lib/useNarrow.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, IconButton, Switch } from '../../components/controls.jsx';
import { Dialog, Sheet, useEscape } from '../../components/overlay.jsx';
import { Empty, toast } from '../../components/feedback.jsx';
import { CopyButton } from '../../components/share.jsx';
import { PermissionMatrix, permissionLabel } from './PermissionMatrix.jsx';
import { ScopeField, scopeText } from './ScopeField.jsx';
import { KeyReveal } from './KeyReveal.jsx';
import { emptyPermissions, presetOf } from './permissions.js';
import { useOptimisticToggle } from '../../lib/useOptimisticToggle.js';
import s from './McpSheet.module.css';

const NEW = 'new';
const blank = () => ({ name: '', scope: { authorIds: [], future: false }, permissions: emptyPermissions() });
// Keep only edited fields. Renaming a key must not replace grants changed in
// another tab or lose authors automatically added while the form was open.
function edits(base, draft) {
  const patch = {}, scope = {};
  if (draft.name !== base.name) patch.name = draft.name;
  if (draft.scope.future !== base.scope.future) scope.future = draft.scope.future;
  const ids = (s) => [...s.authorIds].sort().join(',');
  if (ids(draft.scope) !== ids(base.scope)) scope.authorIds = draft.scope.authorIds;
  if (Object.keys(scope).length) patch.scope = scope;
  if (JSON.stringify(draft.permissions) !== JSON.stringify(base.permissions)) patch.permissions = draft.permissions;
  return patch;
}
const anyPermission = (p) => p.export || Object.values(p).some((v) => typeof v === 'object' && Object.values(v).some(Boolean));

export default function McpSheet({ open, onClose, nonce }) {
  const t = useT();
  const { mcp } = useAccess();
  const [serviceOn, setServiceOn] = useOptimisticToggle(mcp.enabled, accessActions.setMcp);
  const { data: keys } = useMcpKeys(open);
  const { data: directory } = useAuthorDirectory(open);
  const [selected, setSelected] = useState(null);
  const [drafts, setDrafts] = useState(() => new Map());   // unsaved edits, per key, while the sheet is open
  const [query, setQuery] = useState('');
  const [reveal, setReveal] = useState(null);              // { id, secret, regenerated }
  const [confirm, setConfirm] = useState(null);            // { kind: 'delete' | 'regenerate', key }
  const narrow = useNarrow();
  const [inside, setInside] = useState(false);             // on a phone a key is opened from the list, and takes its place
  const inited = useRef(null);

  useEffect(() => {
    if (!open) { inited.current = null; setReveal(null); }
    if (!open || !keys || inited.current === nonce) return;
    inited.current = nonce;
    setSelected(keys[0]?.id ?? null); setDrafts(new Map()); setQuery(''); setReveal(null); setInside(false);
  }, [open, keys, nonce]);
  useEscape(open && narrow && inside, () => setInside(false));

  const total = directory?.authors.length ?? 0;
  const nameOf = useMemo(() => new Map((directory?.authors ?? []).map((a) => [a.id, a.name])), [directory]);
  const q = query.trim().toLowerCase();
  const shown = (keys ?? []).filter((k) => !q || k.name.toLowerCase().includes(q) || k.last4.toLowerCase().includes(q)
    || k.scope.authorIds.some((id) => nameOf.get(id)?.toLowerCase().includes(q)));
  // Creation returns the only copy of the secret. Reveal it from the response
  // even if the subsequent list refresh is delayed or fails.
  const key = keys?.find((k) => k.id === selected) ?? (reveal?.id === selected ? reveal.key : null);
  const base = selected === NEW ? blank() : key;
  const patch = drafts.get(selected);
  const draft = base && { ...base, ...patch, scope: { ...base.scope, ...patch?.scope } };
  const setDraft = (next) => setDrafts((m) => {
    const change = edits(base, next), updated = new Map(m);
    if (Object.keys(change).length) updated.set(selected, change);
    else updated.delete(selected);
    return updated;
  });
  const dropDraft = (id) => setDrafts((m) => { const n = new Map(m); n.delete(id); return n; });
  const startNew = () => { setSelected(NEW); setReveal(null); setInside(true); };

  const removeKey = async (k) => {
    const result = await mcpActions.remove(k.id);
    if (!result.ok) return;
    setReveal(null);
    dropDraft(k.id);
    const rest = (keys ?? []).filter((x) => x.id !== k.id);
    setSelected(rest[0]?.id ?? null);
    setInside(false);
    toast(t('mcp.deleted'), { tone: 'ok', icon: 'trash' });
  };
  const regenerate = async (k) => {
    const res = await mcpActions.regenerate(k.id);
    if (res.ok && inited.current === nonce) setReveal({ id: k.id, secret: res.secret, regenerated: true });
  };

  return (
    <Sheet open={open} onClose={onClose} label={t('mcp.sheet')} className={s.sheetFrame}>
      <div className={s.sheet}>
        <header className={s.head}>
          {narrow && inside ? <IconButton icon="arrow-left" label={t('mcp.sheet')} className={s.toList} onClick={() => setInside(false)} /> : <span className={s.mark}><Icon name="mcp" size={19} /></span>}
          <h2 className={s.title}>{t('mcp.sheet')}</h2>
          <label className={s.service}>
            <span>{t(narrow ? 'mcp.title' : 'mcp.service')}</span>
            <Switch checked={serviceOn} label={t('mcp.service')} onChange={setServiceOn} />
          </label>
          <IconButton icon="close" label={t('common.close')} onClick={onClose} />
        </header>
        {!mcp.enabled && (
          <div className={s.offBar}>
            <Icon name="info" size={15} />
            <span>{t('mcp.off')}</span>
            <button type="button" onClick={() => setServiceOn(true)}>{t('mcp.turnOn')}</button>
          </div>
        )}
        <div className={s.main} data-inside={inside}>
          <aside className={s.list}>
            <div className={s.listTop}>
              <label className={s.find}>
                <Icon name="search" size={15} />
                <input value={query} onChange={(e) => setQuery(e.target.value)} placeholder={t('mcp.search')} spellCheck={false} />
                {query && <button type="button" onClick={() => setQuery('')} aria-label={t('common.clear')}><Icon name="close" size={12} /></button>}
              </label>
              <Button size="sm" icon="plus" onClick={startNew} disabled={!keys || selected === NEW}>{t('mcp.newKey')}</Button>
            </div>
            <ul className={s.keys}>
              {selected === NEW && (
                <li><button type="button" className={s.keyItem} data-on="true" data-new="true">
                  <span className={s.keyMark}><Icon name="plus" size={15} /></span>
                  <span className={s.keyText}><span className={s.keyName}>{draft?.name.trim() || t('mcp.newKey')}</span></span>
                </button></li>
              )}
              {shown.map((k, i) => (
                <li key={k.id} style={{ '--i': i }}>
                  <KeyItem k={k} on={selected === k.id} unsaved={drafts.has(k.id)} total={total}
                    onClick={() => { setSelected(k.id); setReveal(null); setInside(true); }} />
                </li>
              ))}
              {keys && !shown.length && q && <li className={s.noMatch}>{t('mcp.noMatch')}</li>}
            </ul>
            <div className={s.endpoint}>
              <span>{t('mcp.endpoint')}</span>
              <code className="num">{mcp.endpoint}</code>
              <CopyButton text={mcp.endpoint} iconOnly size="sm" />
            </div>
          </aside>

          <section className={s.detail} data-empty={keys && !keys.length && !draft}>
            {keys && !keys.length && !draft ? (
              <div className={s.emptyWrap}>
                <Empty title={t('mcp.noKeys')} action={<Button variant="primary" icon="plus" onClick={startNew}>{t('mcp.newKey')}</Button>}>{t('mcp.noKeysBody')}</Empty>
              </div>
            ) : draft && (
              <KeyEditor key={selected} isNew={selected === NEW} k={key} draft={draft} patch={patch} directory={directory} total={total}
                endpoint={mcp.endpoint} reveal={reveal?.id === selected ? reveal : null} onRevealDone={() => setReveal(null)}
                onChange={setDraft} onDiscard={() => dropDraft(selected)}
                onSaved={(saved, secret) => {
                  if (inited.current !== nonce) return;
                  dropDraft(selected);
                  if (secret) { setSelected(saved.id); setReveal({ id: saved.id, key: saved, secret }); }
                }}
                onCancelNew={() => { dropDraft(NEW); setSelected(keys?.[0]?.id ?? null); setInside(false); }}
                onDelete={() => setConfirm({ kind: 'delete', key })} onRegenerate={() => setConfirm({ kind: 'regenerate', key })} />
            )}
          </section>
        </div>
      </div>

      <Dialog open={!!confirm} onClose={() => setConfirm(null)} size="sm"
        title={confirm?.kind === 'delete' ? t('mcp.deleteKey') : t('mcp.regenerateTitle')}
        footer={<>
          <Button variant="ghost" onClick={() => setConfirm(null)}>{t('common.cancel')}</Button>
          <Button variant={confirm?.kind === 'delete' ? 'danger' : 'primary'} icon={confirm?.kind === 'delete' ? 'trash' : 'refresh'} data-autofocus
            onClick={() => { const c = confirm; setConfirm(null); if (c.kind === 'delete') removeKey(c.key); else regenerate(c.key); }}>
            {confirm?.kind === 'delete' ? t('common.delete') : t('mcp.regenerate')}
          </Button>
        </>}>
        <p className={s.confirmText}>{confirm?.kind === 'delete' ? t('mcp.deleteBody', { name: confirm?.key?.name }) : t('mcp.regenerateBody')}</p>
      </Dialog>
    </Sheet>
  );
}

function KeyItem({ k, on, unsaved, total, onClick }) {
  const t = useT();
  const fmt = useFormat();
  const preset = presetOf(k.permissions);
  return (
    <button type="button" className={s.keyItem} data-on={on} onClick={onClick}>
      <span className={s.keyMark} data-preset={preset}><Icon name="key" size={16} /></span>
      <span className={s.keyText}>
        <span className={s.keyName}>{k.name}{unsaved && <i className={s.unsaved} />}</span>
        <span className={s.keyMeta}>{permissionLabel(t, k.permissions)} · {scopeText(t, k.scope, total)}</span>
        <span className={s.keyUsed}>
          <span className="num">ppk_••••{k.last4}</span>
          <span>{k.lastUsedAt ? t('mcp.lastUsed', { date: fmt.relative(k.lastUsedAt) }) : t('mcp.neverUsed')}</span>
        </span>
      </span>
    </button>
  );
}

function KeyEditor({ isNew, k, draft, patch, directory, total, endpoint, reveal, onRevealDone, onChange, onDiscard, onSaved, onCancelNew, onDelete, onRegenerate }) {
  const t = useT();
  const fmt = useFormat();
  const [tried, setTried] = useState(false);
  const [saving, setSaving] = useState(false);
  const nameRef = useRef(null);
  useEffect(() => { if (isNew && !isTouch()) nameRef.current?.focus(); }, [isNew]);
  const dirty = isNew || !!patch;
  const problems = [
    !draft.name.trim() && t('mcp.nameRequired'),
    !draft.scope.authorIds.length && !draft.scope.future && t('mcp.needScope'),
    !anyPermission(draft.permissions) && t('mcp.needPermission'),
  ].filter(Boolean);

  const save = async () => {
    setTried(true);
    if (saving || problems.length) return;
    setSaving(true);
    const res = isNew ? await mcpActions.create(draft) : await mcpActions.update(k.id, patch, k);
    setSaving(false);
    if (!res.ok) return;
    toast(isNew ? t('mcp.createdToast', { name: res.key.name }) : t('mcp.saved'), { tone: 'ok', icon: 'key' });
    onSaved(res.key, res.secret);
  };

  return (
    <div className={s.editor}>
      <div className={s.editorBody}>
        {reveal && <KeyReveal secret={reveal.secret} endpoint={endpoint} regenerated={reveal.regenerated} onDone={onRevealDone} />}
        <div className={s.identity}>
          <input ref={nameRef} className={s.nameInput} value={draft.name} placeholder={t('mcp.namePlaceholder')} aria-label={t('mcp.name')} spellCheck={false}
            data-invalid={tried && !draft.name.trim()} onChange={(e) => onChange({ ...draft, name: e.target.value })} />
          {!isNew && k && (
            <div className={s.fingerprint}>
              <span className={`${s.keyCode} num`}><Icon name="key" size={13} />ppk_••••••••{k.last4}</span>
              <span>{t('mcp.created', { date: fmt.date(k.createdAt) })}</span>
              <span>{k.lastUsedAt ? t('mcp.lastUsed', { date: fmt.relative(k.lastUsedAt) }) : t('mcp.neverUsed')}</span>
              <button type="button" className={s.regen} onClick={onRegenerate}><Icon name="refresh" size={13} />{t('mcp.regenerate')}</button>
            </div>
          )}
        </div>

        <section className={s.part}>
          <h3 className={s.partTitle}><Icon name="users" size={16} />{t('mcp.scope')}</h3>
          <ScopeField value={draft.scope} directory={directory} onChange={(scope) => onChange({ ...draft, scope })} />
          <p className={s.scopeSentence}>{scopeText(t, draft.scope, total)}</p>
        </section>

        <section className={s.part}>
          <h3 className={s.partTitle}><Icon name="shield" size={16} />{t('mcp.permissions')}</h3>
          <PermissionMatrix value={draft.permissions} onChange={(permissions) => onChange({ ...draft, permissions })} />
        </section>
      </div>

      <footer className={s.foot}>
        {!isNew && <Button variant="ghost" size="sm" icon="trash" className={s.deleteBtn} onClick={onDelete}>{t('mcp.deleteKey')}</Button>}
        <span className={s.footNote}>{tried && problems[0] && <><Icon name="alert" size={14} />{problems[0]}</>}</span>
        {isNew
          ? <Button variant="ghost" onClick={onCancelNew}>{t('common.cancel')}</Button>
          : dirty && <Button variant="ghost" onClick={onDiscard}>{t('mcp.discard')}</Button>}
        <Button variant="primary" icon={isNew ? 'plus' : 'check'} loading={saving} disabled={!dirty} onClick={save}>
          {isNew ? t('welcome.createKey') : t('common.save')}
        </Button>
      </footer>
    </div>
  );
}
