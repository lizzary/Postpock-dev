import { useEffect, useState } from 'react';
import { libraryActions, useAuthorList, useWouldDelete } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { calm } from '../../lib/motion.js';
import { useKept } from '../../lib/useKept.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, Checkbox } from '../../components/controls.jsx';
import { Dialog } from '../../components/overlay.jsx';
import { toast } from '../../components/feedback.jsx';
import { Avatar, Picture } from '../../components/media.jsx';
import { PlatformMark } from '../../components/platform.jsx';
import { draftKey, putAway } from '../editors/useDraft.js';
import s from './DeleteDialog.module.css';

const FALL = 620;                // ms until the last picture is down

/**
 * Asks before an author or a platform is deleted, with a look at everything that goes along.
 * author | platform: which one · onBusy(is it being deleted right now): until that is over, the page it is on should not
 * change · onDeleted()
 */
export default function DeleteDialog({ open, onClose, author, platform, onBusy, onDeleted, nonce }) {
  const t = useT();
  const fmt = useFormat();
  const what = author ? 'author' : 'platform', subject = author ?? platform;
  const [snapshot, setSnapshot] = useState(false);    // create one first
  const [step, setStep] = useState('asking');         // asking → deleting → falling
  const [progress, setProgress] = useState(null);
  const [refused, setRefused] = useState(false);
  const [loose, setLoose] = useState(false);          // the button is about to be pressed
  const { data: authors } = useAuthorList();
  const { data, loading, error, settled } = useWouldDelete(open ? { [`${what}Id`]: subject.id } : null);
  const asking = step === 'asking', goes = useKept(settled ? data : null, !open || !asking);
  useEffect(() => { if (open) { setSnapshot(false); setStep('asking'); setRefused(false); setLoose(false); } }, [open, nonce]);

  const run = async () => {
    setStep('deleting');
    setProgress(null);
    setRefused(false);
    onBusy?.(true);
    const remove = author ? libraryActions.deleteAuthor : libraryActions.deletePlatform;
    try {
      await remove(subject.id, { snapshot, onProgress: ({ done, total }) => setProgress(total ? fmt.percent(done / total) : null) });
    } catch (err) {
      setStep('asking');
      onBusy?.(false);
      setRefused(err.code === 'busy');
      return;
    }
    putAway((author ? [author] : (authors ?? []).filter((a) => a.platformId === platform.id)).map((a) => draftKey(a.id, ''))).discard();
    setStep('falling');
    if (goes.looks.length && !calm()) await new Promise((done) => { setTimeout(done, FALL); });
    onClose();
    onDeleted?.();
    toast(t('deletion.done', { name: subject.name }), { icon: 'trash' });
  };

  const amounts = goes && [!author && ['authors', goes.authors], ['posts', goes.posts], ['files', goes.files]].filter((x) => x && x[1]).map(([k, n]) => t(`stats.count.${k}`, { n: fmt.number(n) }));
  const list = amounts?.length > 0 && [amounts.slice(0, -1).join(t('multimedia.and.comma')), amounts.at(-1)].filter(Boolean).join(t('multimedia.and.last'));
  return (
    <Dialog open={open} onClose={onClose} dismissible={asking} title={t(`deletion.${what}`)}
      footer={<>
        <Button variant="ghost" disabled={!asking} onClick={onClose} data-autofocus>{t('common.cancel')}</Button>
        <Button variant="danger" icon="trash" loading={!asking} disabled={!asking || !goes || loading || !!error} onClick={run}
          onPointerEnter={() => setLoose(true)} onPointerLeave={() => setLoose(false)} onFocus={(e) => setLoose(e.currentTarget.matches(':focus-visible'))} onBlur={() => setLoose(false)}>
          {snapshot && step === 'deleting' ? [t('deletion.snapshotFirst'), progress].filter(Boolean).join(' · ') : t(`deletion.${what}`)}
        </Button>
      </>}>
      <div className={s.body}>
        {goes?.looks.length > 0 && <Hung looks={goes.looks} loose={loose || !asking} falling={step === 'falling'} />}
        <div className={s.who}>
          {author ? <Avatar src={author.avatar} name={author.name} size={48} /> : <PlatformMark platform={platform} size={42} />}
          <div className={s.names}>
            <b>{subject.name}</b>
            {author && <span>{[author.platform.name, author.handle].filter(Boolean).join(' · ')}</span>}
          </div>
        </div>
        {goes && (
          <div className={s.says}>
            {list && <p className="num">{t('deletion.all', { what: goes.bytes ? t('deletion.size', { what: list, size: fmt.bytes(goes.bytes) }) : list })}</p>}
            {goes.hiddenCount > 0 && <p className={`${s.only} num`}><Icon name="cloud-off" size={16} />{t('deletion.only', { n: fmt.number(goes.hiddenCount) })}</p>}
            {goes.account && <p>{t('deletion.signedOut', { name: subject.name })}</p>}
            <WayBack goes={goes} />
          </div>
        )}
        {goes?.unsaved > 0 && <Checkbox checked={snapshot} disabled={!asking} onChange={setSnapshot} label={t('deletion.snapshotFirst')} className={s.first} />}
        {refused && <p className={s.refused} role="alert"><Icon name="alert" size={15} />{t('deletion.busy')}</p>}
      </div>
    </Dialog>
  );
}

/** Whether it could be brought back afterwards. */
function WayBack({ goes: { authors, snapshot, restorable, unsaved } }) {
  const t = useT();
  const fmt = useFormat();
  if (!authors) return null;                       // nothing but a name
  const safe = !!snapshot && restorable;
  return (
    <p className={`${s.back} num`} data-safe={safe}>
      <Icon name={safe ? 'snapshot' : 'alert'} size={16} />
      {safe ? t('deletion.safe', { name: snapshot.name || t('backup.untitled', { date: fmt.dateSmart(snapshot.createdAt) }) })
        : snapshot ? t('deletion.unsaved', { n: fmt.number(unsaved) }) : t('deletion.noSnapshot')}
    </p>
  );
}

/** Some of what is saved there, hanging on a rail. It comes loose when the button is pointed at, and falls once it is deleted. */
function Hung({ looks, loose, falling }) {
  return (
    <div className={s.rail} data-loose={loose} data-falling={falling} aria-hidden="true">
      {looks.map(({ id, cover, avatar }, i) => (
        <span key={id} className={s.hung} style={{ '--k': i }}>
          <svg viewBox="0 0 96 20"><path d="M48 3 16 20M48 3l32 17" /><circle cx="48" cy="3" r="2.4" /></svg>
          <Picture src={cover} className={s.frame} eager />
          {avatar && <Avatar src={avatar} size={24} className={s.avatar} />}
        </span>
      ))}
    </div>
  );
}
