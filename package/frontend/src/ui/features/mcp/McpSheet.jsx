import { useEffect, useMemo, useRef, useState } from 'react';
import { accessActions, mcpActions, mcpKey, useAccess, useAuthorDirectory, useDataEvent, useMcpKeys } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { isTouch, useNarrow, useSlim } from '../../lib/useNarrow.js';
import { useOptimisticToggle } from '../../lib/useOptimisticToggle.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, IconButton, Switch } from '../../components/controls.jsx';
import { Dialog, Sheet, useEscape } from '../../components/overlay.jsx';
import { Empty, toast } from '../../components/feedback.jsx';
import { CopyButton } from '../../components/share.jsx';
import { useFontReady } from '../../pages/home/HomeHero.jsx';
import { KeyShape } from './KeyShape.jsx';
import { SecretDialog } from './KeyReveal.jsx';
import { Levels } from './Levels.jsx';
import { Presets } from './Presets.jsx';
import { Streams } from './Streams.jsx';
import s from './McpSheet.module.css';

const { PRESETS, allowsAnything, applyEdit, holds, noScope, presetOf, reached, samePermissions, sameScope, scopeEdit, settled } = mcpKey;
const NEW = 'new', MANY = 7;         // keys, from which on there is a field to find one
/** A new key may look, and nowhere yet. */
const blank = { name: '', permissions: PRESETS.read(), scope: noScope() };
const NOTHING = { platforms: [], authors: [] };

const withDraft = (base, draft) => ({ name: draft?.name ?? base.name, permissions: draft?.permissions ?? base.permissions, scope: applyEdit(base.scope, draft?.scope) });
/** What of a key has been changed, as it is saved. Nothing else is sent: another page, or an assistant that creates something, may have changed the rest. */
function editsOf(base, draft, directory) {
  const edit = {}, name = draft.name.trim();
  if (name !== base.name) edit.name = name;
  if (!samePermissions(draft.permissions, base.permissions)) edit.permissions = draft.permissions;
  if (!sameScope(draft.scope, base.scope, directory)) edit.scope = settled(draft.scope, directory);
  return edit;
}

/**
 * The keys with which assistants reach the database: a list of them, and for the chosen one what it reaches, as a painting and
 * level by level, and what it may do there.
 */
export default function McpSheet({ open, onClose, nonce }) {
  const t = useT();
  const { mcp } = useAccess();
  const [serviceOn, setServiceOn] = useOptimisticToggle(mcp.enabled, accessActions.setMcp);
  const { data: keys } = useMcpKeys(open), { data: read } = useAuthorDirectory(open), directory = read ?? NOTHING;
  const [selected, setSelected] = useState(null);
  const [drafts, setDrafts] = useState(() => new Map());      // what has not been saved yet, for each key: { name, permissions, scope (see scopeEdit) }
  const [fresh, setFresh] = useState(null);                   // a key that has just been created, until the list has it
  const [secret, setSecret] = useState(null);                 // { secret, regenerated }
  const [asking, setAsking] = useState(null);                 // { what: 'delete' | 'regenerate' | 'leave', key }
  const [inside, setInside] = useState(false);                // where there is no room for both, a key that is opened takes the place of the list
  const slim = useSlim(), narrow = useNarrow(), streams = useRef(null), started = useRef(null);

  useEffect(() => {
    if (!open) { started.current = null; return; }
    if (!keys || started.current === nonce) return;
    started.current = nonce;
    setSelected((cur) => (keys.some((k) => k.id === cur) ? cur : keys[0]?.id ?? null));
    setDrafts(new Map()); setFresh(null); setInside(false);
  }, [open, keys, nonce]);
  // deleted in another window
  const gone = !!keys && !!selected && selected !== NEW && !keys.some((k) => k.id === selected) && fresh?.id !== selected;
  useEffect(() => { if (gone) { setSelected(keys[0]?.id ?? null); setInside(false); } }, [gone, keys]);
  useDataEvent('reset', () => { setDrafts(new Map()); setSelected(null); setSecret(null); setAsking(null); });
  useEscape(open && slim && inside, () => setInside(false));

  const key = keys?.find((k) => k.id === selected) ?? (fresh?.id === selected ? fresh : null);
  const baseOf = (id) => (id === NEW ? blank : keys?.find((k) => k.id === id));
  const base = selected === NEW ? blank : key;
  const draft = useMemo(() => base && withDraft(base, drafts.get(selected)), [base, drafts, selected]);
  const isUnsaved = (id) => { const from = drafts.has(id) && baseOf(id); return !!from && Object.keys(editsOf(from, withDraft(from, drafts.get(id)), directory)).length > 0; };
  const unsaved = [...drafts.keys()].filter(isUnsaved);

  const change = (patch) => setDrafts((cur) => new Map(cur).set(selected, { ...cur.get(selected), ...patch, ...(patch.scope && { scope: scopeEdit(base.scope, patch.scope) }) }));
  const forget = (id) => setDrafts((cur) => { const next = new Map(cur); next.delete(id); return next; });
  const choose = (id) => { setSelected(id); setInside(true); };
  const leave = () => { if (unsaved.length) setAsking({ what: 'leave' }); else onClose(); };

  const remove = async (k) => {
    if (!(await mcpActions.remove(k.id)).ok) return;
    forget(k.id);
    setSelected(keys.find((x) => x.id !== k.id)?.id ?? null);
    setInside(false);
    toast(t('mcp.deleted'), { tone: 'ok', icon: 'trash' });
  };
  const regenerate = async (k) => {
    const done = await mcpActions.regenerate(k.id);
    if (done.ok) setSecret({ secret: done.secret, regenerated: true });
  };
  const answers = {
    delete: { title: t('mcp.deleteKey'), body: t('mcp.deleteBody', { name: asking?.key?.name }), yes: t('common.delete'), icon: 'trash', danger: true, act: remove },
    regenerate: { title: t('mcp.regenerateTitle'), body: t('mcp.regenerateBody'), yes: t('mcp.regenerate'), icon: 'refresh', act: regenerate },
    leave: { title: t('mcp.leaveTitle'), body: t('mcp.leaveBody', { n: unsaved.length }), yes: t('mcp.discard'), no: t('mcp.stay'), icon: 'close', danger: true, act: onClose },
  };
  const last = useRef(null);                                  // the question stays as it is while it fades
  if (asking) last.current = answers[asking.what];
  const ask = last.current;

  const title = t('mcp.sheet'), titleReady = useFontReady('PP WenKai', title), none = keys && !keys.length && selected !== NEW;
  return (
    <Sheet open={open} onClose={leave} label={title}>
      <div className={s.sheet} data-inside={inside && !none} data-off={!serviceOn}>
        <header className={s.night}>
          <Streams ref={streams} directory={directory} scope={draft?.scope ?? blank.scope} permissions={draft?.permissions ?? blank.permissions}>
            <span className={s.gates}><i data-start="" /><i data-gate="" /><i data-gate="" /><i data-gate="" /></span>
          </Streams>
          <h2 className={`${s.title} kai`} data-ready={titleReady}>{title}</h2>
          {slim && inside && !none && <IconButton tone="art" icon="arrow-left" label={title} className={s.back} onClick={() => setInside(false)} />}
          <div className={s.top}>
            {draft && <Identity key={selected} k={selected === NEW ? null : key} draft={draft} onName={(name) => change({ name })} onRegenerate={() => setAsking({ what: 'regenerate', key })} />}
            <div className={s.tools}>
              {draft && !narrow && <Presets tone="art" className={s.presets} value={draft.permissions} onChange={(permissions) => change({ permissions })} />}
              <IconButton tone="art" icon="close" label={t('common.close')} onClick={leave} />
            </div>
          </div>
        </header>

        <aside className={s.side}>
          <KeyList keys={keys} directory={directory} selected={selected} isUnsaved={isUnsaved} onChoose={choose} draftName={drafts.get(NEW)?.name} />
          <Service on={serviceOn} onChange={setServiceOn} endpoint={mcp.endpoint} />
        </aside>

        <section className={s.main}>
          {!serviceOn && <p className={s.off}><Icon name="info" size={15} /><span>{t('mcp.off')}</span><button type="button" onClick={() => setServiceOn(true)}>{t('mcp.turnOn')}</button></p>}
          {none && <div className={s.none}><Empty title={t('mcp.noKeys')} action={<Button variant="primary" icon="plus" onClick={() => choose(NEW)}>{t('mcp.newKey')}</Button>}>{t('mcp.noKeysBody')}</Empty></div>}
          {draft && read && (
            <div key={selected} className={s.editor}>
              <div className={s.scroll}>
                {narrow && <Presets className={s.presets} value={draft.permissions} onChange={(permissions) => change({ permissions })} />}
                <Levels draft={draft} directory={directory} onChange={change} watch={(ids) => streams.current?.watch(ids)} />
              </div>
              <Foot id={selected} base={base} draft={draft} directory={directory} isNew={selected === NEW}
                onDiscard={() => { forget(selected); if (selected === NEW) { setSelected(keys[0]?.id ?? null); setInside(false); } }}
                onDelete={() => setAsking({ what: 'delete', key })}
                onSaved={(saved, value) => { forget(selected); if (value) { setFresh(saved); setSelected(saved.id); setSecret({ secret: value }); } }} />
            </div>
          )}
        </section>
      </div>

      <SecretDialog shown={secret} endpoint={mcp.endpoint} serviceOn={serviceOn} onService={() => setServiceOn(true)} onDone={() => setSecret(null)} />
      <Dialog open={!!asking} onClose={() => setAsking(null)} size="sm" title={ask?.title}
        footer={<>
          <Button variant="ghost" data-autofocus={ask?.no ? '' : undefined} onClick={() => setAsking(null)}>{ask?.no ?? t('common.cancel')}</Button>
          <Button variant={ask?.danger ? 'danger' : 'primary'} icon={ask?.icon} data-autofocus={ask?.no ? undefined : ''} onClick={() => { const { what, key: about } = asking; setAsking(null); answers[what].act(about); }}>{ask?.yes}</Button>
        </>}>
        <p className={s.ask}>{ask?.body}</p>
      </Dialog>
    </Sheet>
  );
}

// ------------------------------------------------------------------ on the painting
/** What the key is called, and how to tell it from others. k: null for a new one */
function Identity({ k, draft, onName, onRegenerate }) {
  const t = useT(), fmt = useFormat(), field = useRef(null);
  useEffect(() => { if (!k && !isTouch()) field.current?.focus(); }, [k]);
  return (
    <div className={s.identity}>
      <input ref={field} className={s.name} value={draft.name} placeholder={t('mcp.namePlaceholder')} aria-label={t('mcp.name')} maxLength={128} spellCheck={false} autoComplete="off" onChange={(e) => onName(e.target.value)} />
      {k && (
        <p className={`${s.facts} num`}>
          <span>ppk_••••{k.last4}</span><span>{t('mcp.created', { date: fmt.date(k.createdAt) })}</span><span>{k.lastUsedAt ? t('mcp.lastUsed', { date: fmt.relative(k.lastUsedAt) }) : t('mcp.neverUsed')}</span>
          <button type="button" onClick={onRegenerate}><Icon name="refresh" size={13} />{t('mcp.regenerate')}</button>
        </p>
      )}
    </div>
  );
}

// ------------------------------------------------------------------ the list of keys
function KeyList({ keys, directory, selected, isUnsaved, onChoose, draftName }) {
  const t = useT();
  const [query, setQuery] = useState('');
  const q = query.trim().toLowerCase(), shown = (keys ?? []).filter((k) => !q || k.name.toLowerCase().includes(q) || k.last4.toLowerCase().includes(q));
  return (
    <>
      <div className={s.listTop}>
        {keys?.length > MANY && (
          <label className={s.find}>
            <Icon name="search" size={15} />
            <input value={query} onChange={(e) => setQuery(e.target.value)} placeholder={t('mcp.search')} spellCheck={false} />
            {query && <button type="button" onClick={() => setQuery('')} aria-label={t('common.clear')}><Icon name="close" size={12} /></button>}
          </label>
        )}
        <Button size="sm" icon="plus" onClick={() => onChoose(NEW)} disabled={!keys || selected === NEW}>{t('mcp.newKey')}</Button>
      </div>
      <ul className={s.keys}>
        {(selected === NEW || isUnsaved(NEW)) && (
          <li>
            <button type="button" className={s.key} data-on={selected === NEW} data-new="" aria-current={selected === NEW || undefined} onClick={() => onChoose(NEW)}>
              <span className={s.shape}><Icon name="plus" size={16} /></span><span className={s.text}><span className={s.keyName}><span>{draftName?.trim() || t('mcp.newKey')}</span>{isUnsaved(NEW) && <i className={s.unsaved} />}</span></span>
            </button>
          </li>
        )}
        {shown.map((k, i) => <li key={k.id} style={{ '--i': i }}><KeyItem k={k} directory={directory} on={selected === k.id} unsaved={isUnsaved(k.id)} onClick={() => onChoose(k.id)} /></li>)}
        {keys && !shown.length && q && <li className={s.noMatch}>{t('mcp.noMatch')}</li>}
      </ul>
    </>
  );
}

function KeyItem({ k, directory, on, unsaved, onClick }) {
  const t = useT(), fmt = useFormat(), preset = presetOf(k.permissions);
  const platforms = directory.platforms.filter((p) => holds(k.scope, p) !== 'off').length, authors = reached(k.scope, directory.authors).length;
  return (
    <button type="button" className={s.key} data-on={on} aria-current={on || undefined} onClick={onClick}>
      <span className={s.shape} data-preset={preset}><KeyShape permissions={k.permissions} /></span>
      <span className={s.text}>
        <span className={s.keyName}><span>{k.name}</span>{unsaved && <i className={s.unsaved} />}</span>
        <span className={`${s.meta} num`}>{[t(`mcp.presets.${preset}`), platforms > 0 && t('picker.platformsCount', { n: platforms }), authors > 0 && t('picker.authorsCount', { n: authors })].filter(Boolean).join(' · ')}</span>
        <span className={s.used}>{k.lastUsedAt ? t('mcp.lastUsed', { date: fmt.relative(k.lastUsedAt) }) : t('mcp.neverUsed')}</span>
      </span>
    </button>
  );
}

/** Whether all of them work right now, and where. */
function Service({ on, onChange, endpoint }) {
  const t = useT();
  return (
    <div className={s.service}>
      <label><span>{t('mcp.service')}</span><Switch size="sm" checked={on} label={t('mcp.service')} onChange={onChange} /></label>
      <p><code className="num" title={t('mcp.endpoint')}>{endpoint}</code><CopyButton text={endpoint} iconOnly size="sm" /></p>
    </div>
  );
}

// ------------------------------------------------------------------ saving
function Foot({ base, draft, directory, isNew, onDiscard, onDelete, onSaved, id }) {
  const t = useT();
  const [tried, setTried] = useState(false), [saving, setSaving] = useState(false);
  const edit = editsOf(base, draft, directory), dirty = Object.keys(edit).length > 0;
  // A new key that can do nothing is a mistake. One that is there already may be closed on purpose, or wait for its database.
  const problem = !draft.name.trim() ? t('mcp.nameRequired') : !isNew ? null
    : !allowsAnything(draft.permissions) ? t('mcp.needPermission') : !settled(draft.scope, directory).platforms.size && !draft.permissions.platform.create ? t('mcp.needScope') : null;
  const save = async () => {
    setTried(true);
    if (saving || problem) return;
    setSaving(true);
    const done = isNew ? await mcpActions.create({ name: draft.name.trim(), permissions: draft.permissions, scope: settled(draft.scope, directory) }) : await mcpActions.update(id, edit);
    setSaving(false);
    if (!done.ok) return;
    if (!isNew) toast(t('mcp.saved'), { tone: 'ok', icon: 'key' });
    onSaved(done.key, done.secret);
  };
  return (
    <footer className={s.foot}>
      {!isNew && <Button variant="ghost" size="sm" icon="trash" className={s.delete} onClick={onDelete}>{t('mcp.deleteKey')}</Button>}
      <span className={s.problem} role="status">{tried && problem && <><Icon name="alert" size={14} />{problem}</>}</span>
      {(isNew || dirty) && <Button variant="ghost" disabled={saving} onClick={onDiscard}>{t(isNew ? 'common.cancel' : 'mcp.discard')}</Button>}
      <Button variant="primary" icon={isNew ? 'plus' : 'check'} loading={saving} disabled={!isNew && !dirty} onClick={save}>{t(isNew ? 'welcome.createKey' : 'common.save')}</Button>
    </footer>
  );
}
