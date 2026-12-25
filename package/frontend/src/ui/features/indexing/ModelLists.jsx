import { useEffect, useRef, useState } from 'react';
import { indexActions, useIndexing } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, IconButton } from '../../components/controls.jsx';
import { Dialog } from '../../components/overlay.jsx';
import { ProgressBar, ProgressRing, toast } from '../../components/feedback.jsx';
import s from './ModelLists.module.css';

const KINDS = [['text', 'fuzzy'], ['image', 'image-search']];

/** The index models, one list per kind: getting them, choosing one, starting one over. Shown here and in the settings. */
export function ModelLists() {
  const t = useT();
  const fmt = useFormat();
  const { models } = useIndexing();
  const [ask, setAsk] = useState({ open: false });          // { open, what: 'again' | 'delete', model }
  const use = async (m) => {
    const { ok, outdated } = await indexActions.chooseModel(m.id);
    if (ok) toast(outdated ? t('indexing.models.nowUsedOld', { name: m.name, n: fmt.number(outdated) }) : t('indexing.models.nowUsed', { name: m.name }), { tone: 'ok', icon: 'chip' });
  };

  // say so when a model that was on its way has arrived
  const before = useRef(new Map());
  useEffect(() => {
    for (const m of models) {
      if (before.current.get(m.id) === 'downloading' && m.state === 'ready') toast(t(m.inUse ? 'indexing.models.nowUsed' : 'indexing.models.arrived', { name: m.name }), { tone: 'ok', icon: 'chip', action: m.inUse ? undefined : { label: t('indexing.models.use'), onClick: () => use(m) } });
      before.current.set(m.id, m.state);
    }
  }, [models]); // eslint-disable-line react-hooks/exhaustive-deps

  const { model } = ask, again = ask.what === 'again';
  const close = () => setAsk((a) => ({ ...a, open: false }));
  return (
    <div className={s.frame}>
      <div className={s.lists}>
        {KINDS.map(([kind, icon]) => (
          <section key={kind} className={s.kind}>
            <header className={s.head}>
              <span className={s.headIcon}><Icon name={icon} size={17} /></span>
              <div>
                <h3 className={s.title}>{t(`indexing.models.${kind}.title`)}</h3>
                <p className={s.desc}>{t(`indexing.models.${kind}.desc`)}</p>
              </div>
            </header>
            <ul className={s.list}>
              {models.filter((m) => m.kind === kind).map((m) => <Model key={m.id} m={m} onUse={() => use(m)} onAsk={(what) => setAsk({ open: true, what, model: m })} />)}
            </ul>
          </section>
        ))}
      </div>

      <Dialog open={ask.open} onClose={close} size="sm" title={t(again ? 'indexing.models.againTitle' : 'indexing.models.deleteTitle')}
        footer={<>
          <Button variant="ghost" onClick={close}>{t('common.cancel')}</Button>
          <Button variant={again ? 'primary' : 'danger'} icon={again ? 'refresh' : 'trash'} data-autofocus
            onClick={() => { close(); if (again) indexActions.redownloadModel(model.id); else indexActions.deleteModel(model.id); }}>{t(again ? 'indexing.models.againConfirm' : 'common.delete')}</Button>
        </>}>
        {model && (
          <div className={s.ask}>
            <p>{t(again ? 'indexing.models.againBody' : 'indexing.models.deleteBody', { name: model.name, size: fmt.bytes(model.size) })}</p>
            {model.inUse && <p>{t(`indexing.models.${model.kind}.${again ? 'offWhile' : 'offUntil'}`)}</p>}
          </div>
        )}
      </Dialog>
    </div>
  );
}

function Model({ m, onUse, onAsk }) {
  const t = useT();
  const fmt = useFormat();
  const p = m.progress, share = p?.total ? p.done / p.total : 0;
  const waiting = p?.stage === 'queued';
  const about = [fmt.bytes(m.size), t(`indexing.models.pace.${m.pace}`), m.gpu && t('indexing.models.gpu')].filter(Boolean).join(' · ');
  return (
    <li className={s.model} data-state={m.inUse ? 'inUse' : m.state}>
      <span className={s.lamp} aria-hidden="true">
        {p ? <ProgressRing value={share} size={34} stroke={2}><Icon name={p.stage === 'verifying' ? 'check' : 'download'} size={14} /></ProgressRing>
          : <Icon name={m.inUse ? 'sparkle' : m.state === 'failed' ? 'alert' : m.state === 'ready' ? 'check' : 'chip'} size={16} />}
      </span>
      <div className={s.text}>
        <div className={s.name}>
          <span>{m.name}</span>
          {m.inUse ? <i className={s.tag} data-tone="ok">{t('indexing.models.inUse')}</i> : m.state === 'ready' && <i className={s.tag}>{t('indexing.models.downloaded')}</i>}
        </div>
        {p ? (
          <div className={`${s.meta} num`} role="status">{p.stage === 'downloading' ? t('indexing.models.progress', { done: fmt.bytes(p.done), total: fmt.bytes(p.total) }) : t(`tasks.stages.${p.stage}`)}</div>
        ) : m.state === 'failed' ? (
          <div className={s.meta} data-tone="danger">{t(`tasks.errors.${m.error}`)}</div>
        ) : (
          <div className={`${s.meta} num`}>{about}</div>
        )}
        {!m.inUse && !p && m.indexed > 0 && <div className={`${s.meta} num`} data-tone="accent">{t('indexing.models.already', { n: fmt.number(m.indexed) })}</div>}
      </div>
      <div className={s.actions}>
        {p && <Button variant="ghost" size="sm" onClick={() => indexActions.cancelDownload(m.id)}>{t('common.cancel')}</Button>}
        {(m.state === 'none' || m.state === 'failed') && (
          <Button size="sm" icon={m.state === 'failed' ? 'refresh' : 'download'} onClick={() => indexActions.downloadModel(m.id)}>{t(m.state === 'failed' ? 'common.retry' : 'indexing.models.download')}</Button>
        )}
        {m.state === 'ready' && (
          <>
            {!m.inUse && <Button size="sm" onClick={onUse}>{t('indexing.models.use')}</Button>}
            <IconButton icon="refresh" size="sm" label={t('indexing.models.again')} onClick={() => onAsk('again')} />
            <IconButton icon="trash" size="sm" label={t('indexing.models.deleteTitle')} className={s.delete} onClick={() => onAsk('delete')} />
          </>
        )}
      </div>
      {p && <ProgressBar value={p.done} max={p.total} indeterminate={waiting || p.stage !== 'downloading'} className={s.bar} />}
    </li>
  );
}
