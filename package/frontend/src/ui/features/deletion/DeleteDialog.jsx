import { useEffect, useState } from 'react';
import { libraryActions, useAuthorList, useDatabases, useWouldDelete } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { calm } from '../../lib/motion.js';
import { useKept } from '../../lib/useKept.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, Checkbox } from '../../components/controls.jsx';
import { DatabaseTag } from '../../components/database.jsx';
import { Dialog } from '../../components/overlay.jsx';
import { toast } from '../../components/feedback.jsx';
import { Avatar, Picture } from '../../components/media.jsx';
import { PlatformMark } from '../../components/platform.jsx';
import { draftKey, putAway } from '../editors/useDraft.js';
import s from './DeleteDialog.module.css';

const FALL = 620;                // ms until the last picture is down

const sum = (parts, key) => parts.reduce((n, p) => n + (p[key] ?? 0), 0);

/**
 * Asks before an author or a platform is deleted, with a look at everything that goes along. A platform can be in several
 * databases, and is only deleted in those that are chosen.
 * author | platform: which one · databaseId: the database that is looked at, so that only that one is chosen to begin with · onBusy(is it being deleted right now): until that is over, the page it is on should not
 * change · onDeleted()
 */
export default function DeleteDialog({ open, onClose, author, platform, databaseId, onBusy, onDeleted, nonce }) {
  const t = useT();
  const fmt = useFormat();
  const what = author ? 'author' : 'platform', subject = author ?? platform;
  const [snapshot, setSnapshot] = useState(false);    // create one first
  const [step, setStep] = useState('asking');         // asking → deleting → falling
  const [progress, setProgress] = useState(null);
  const [refused, setRefused] = useState(false);
  const [loose, setLoose] = useState(false);          // the button is about to be pressed
  const [left, setLeft] = useState([]);               // the databases it is not deleted in
  const { data: authors } = useAuthorList();
  const sources = platform?.sources ?? [{ id: subject.id }];
  const { data, loading, error, settled } = useWouldDelete(open ? (author ? [{ authorId: author.id }] : sources.map((x) => ({ platformId: x.id, databaseId: x.databaseId }))) : null);
  const asking = step === 'asking', all = useKept(settled ? data : null, !open || !asking), used = all?.filter((p) => p.authors || p.account);
  // a platform that PostPock comes with is in every database, but only matters where there is somebody on it
  const found = platform?.kind === 'builtin' && used?.length ? used : all, parts = found?.filter((p) => !left.includes(p.databaseId));
  const looks = parts?.flatMap((p) => p.looks).slice(0, 5) ?? [];
  useEffect(() => {
    if (!open) return;
    setSnapshot(false); setStep('asking'); setRefused(false); setLoose(false);
    setLeft(databaseId ? sources.map((x) => x.databaseId).filter((id) => id !== databaseId) : []);
  }, [open, nonce]); // eslint-disable-line react-hooks/exhaustive-deps

  const run = async () => {
    setStep('deleting');
    setProgress(null);
    setRefused(false);
    onBusy?.(true);
    const problems = [];
    // one database that is busy does not keep it in the others
    for (const p of parts) {
      const how = { databaseId: p.databaseId, snapshot: snapshot && p.unsaved > 0 && !p.trouble, onProgress: ({ done, total }) => setProgress(total ? fmt.percent(done / total) : null) };
      try {
        await (author ? libraryActions.deleteAuthor(author.id, how) : libraryActions.deletePlatform(p.platformId, how));
        putAway((author ? [author] : (authors ?? []).filter((a) => a.platformId === platform.id && (!a.databaseId || a.databaseId === p.databaseId))).map((a) => draftKey(a.id, ''))).discard();
      } catch (err) { problems.push(err); }
    }
    if (problems.length) {
      setStep('asking');
      onBusy?.(false);
      setRefused(problems.some((err) => err.code === 'busy'));
      return;
    }
    setStep('falling');
    if (looks.length && !calm()) await new Promise((done) => { setTimeout(done, FALL); });
    onClose();
    onDeleted?.();
    toast(t('deletion.done', { name: subject.name }), { icon: 'trash' });
  };

  const bytes = parts && sum(parts, 'bytes'), hidden = parts && sum(parts, 'hiddenCount');
  const amounts = parts && [!author && 'authors', 'posts', 'files'].filter((k) => k && sum(parts, k)).map((k) => t(`stats.count.${k}`, { n: fmt.number(sum(parts, k)) }));
  const list = amounts?.length > 0 && [amounts.slice(0, -1).join(t('multimedia.and.comma')), amounts.at(-1)].filter(Boolean).join(t('multimedia.and.last'));
  return (
    <Dialog open={open} onClose={onClose} dismissible={asking} title={t(`deletion.${what}`)}
      footer={<>
        <Button variant="ghost" disabled={!asking} onClick={onClose} data-autofocus>{t('common.cancel')}</Button>
        <Button variant="danger" icon="trash" loading={!asking} disabled={!asking || !parts?.length || loading || !!error} onClick={run}
          onPointerEnter={() => setLoose(true)} onPointerLeave={() => setLoose(false)} onFocus={(e) => setLoose(e.currentTarget.matches(':focus-visible'))} onBlur={() => setLoose(false)}>
          {snapshot && step === 'deleting' ? [t('deletion.snapshotFirst'), progress].filter(Boolean).join(' · ') : t(`deletion.${what}`)}
        </Button>
      </>}>
      <div className={s.body}>
        {looks.length > 0 && <Hung looks={looks} loose={loose || !asking} falling={step === 'falling'} />}
        <div className={s.who}>
          {author ? <Avatar src={author.avatar} name={author.name} size={48} /> : <PlatformMark platform={platform} size={42} />}
          <div className={s.names}>
            <b>{subject.name}</b>
            {author && <span>{[author.platform.name, author.handle].filter(Boolean).join(' · ')}</span>}
            {author && <DatabaseTag id={author.databaseId} className={s.database} />}
          </div>
        </div>
        {found?.length > 1 && (
          <fieldset className={s.from}>
            <legend>{t('deletion.from')}</legend>
            {found.map((p) => (
              <Checkbox key={p.databaseId} className={s.pick} checked={!left.includes(p.databaseId)} disabled={!asking} onChange={(on) => setLeft((cur) => (on ? cur.filter((id) => id !== p.databaseId) : [...cur, p.databaseId]))}
                label={<><DatabaseTag id={p.databaseId} /><small className="num">{t('stats.count.authors', { n: fmt.number(p.authors) })} · {t('stats.count.posts', { n: fmt.number(p.posts) })}</small></>} />
            ))}
          </fieldset>
        )}
        {parts?.length > 0 && (
          <div className={s.says}>
            {list && <p className="num">{t('deletion.all', { what: bytes ? t('deletion.size', { what: list, size: fmt.bytes(bytes) }) : list })}</p>}
            {hidden > 0 && <p className={`${s.only} num`}><Icon name="cloud-off" size={16} />{t('deletion.only', { n: fmt.number(hidden) })}</p>}
            {parts.some((p) => p.account) && <p>{t('deletion.signedOut', { name: subject.name })}</p>}
            <WayBack parts={parts} />
          </div>
        )}
        {parts?.some((p) => p.unsaved > 0 && !p.trouble) && <Checkbox checked={snapshot} disabled={!asking} onChange={setSnapshot} label={t('deletion.snapshotFirst')} className={s.first} />}
        {refused && <p className={s.refused} role="alert"><Icon name="alert" size={15} />{t('deletion.busy')}</p>}
      </div>
    </Dialog>
  );
}

/** Whether it could be brought back afterwards. Every database has snapshots of its own, and they may be out of use. */
function WayBack({ parts }) {
  const t = useT();
  const fmt = useFormat();
  const { list } = useDatabases();
  const some = parts.filter((p) => p.authors), [{ snapshot } = {}] = some;
  if (!some.length) return null;                   // nothing but a name
  const line = (safe, text) => <p key={text} className={`${s.back} num`} data-safe={safe}><Icon name={safe ? 'snapshot' : 'alert'} size={16} />{text}</p>;
  if (some.every((p) => p.snapshot && p.restorable)) {
    return line(true, some.length > 1 ? t('deletion.safeEach') : t('deletion.safe', { name: snapshot.name || t('backup.untitled', { date: fmt.dateSmart(snapshot.createdAt) }) }));
  }
  const waits = (p) => p.trouble?.kind === 'newer';
  /** A line about those of them that something applies to, with their names if that is not all there is. */
  const about = (applies, text) => {
    const those = some.filter(applies), names = those.map((p) => list.find((l) => l.id === p.databaseId)?.name).join(t('common.and'));
    return those.length > 0 && line(false, some.length > 1 ? t(text + 'In', { names }) : t(text));
  };
  const unsaved = sum(some.filter((p) => (p.snapshot || waits(p)) && !p.restorable), 'unsaved');
  return <>{[about(waits, 'deletion.snapshotsUpdate'), about((p) => p.trouble && !waits(p), 'deletion.snapshotsUnread'), about((p) => !p.trouble && !p.snapshot, 'deletion.noSnapshot'), unsaved > 0 && line(false, t('deletion.unsaved', { n: fmt.number(unsaved) }))]}</>;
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
