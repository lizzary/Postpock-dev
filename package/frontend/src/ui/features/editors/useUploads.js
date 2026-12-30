import { createContext, useCallback, useEffect, useRef, useState } from 'react';
import { libraryActions, onDataEvent } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { dismiss, toast } from '../../components/feedback.jsx';

export const BringFile = createContext(null);

function retry(t, name, signal) {
  return new Promise((resolve) => {
    const id = toast(t('editor.uploadFailed', { name }), {
      tone: 'warn', duration: 12_000,
      action: { label: t('common.retry'), onClick: () => resolve(true) },
      onDismiss: () => resolve(false),
    });
    signal.addEventListener('abort', () => dismiss(id), { once: true });
  });
}

/** Keep one progress value and save guard for all uploads belonging to this editor. databaseId: the database what is written there is saved in */
export function useUploads(open, { draft, databaseId } = {}) {
  const t = useT();
  const pending = useRef(new Map());
  const active = useRef(false);
  const previews = draft?.uploads, database = useRef(databaseId);
  database.current = databaseId;
  const [progress, setProgress] = useState(null);
  useEffect(() => {
    active.current = open;
    if (!open) setProgress(null);
    const jobs = pending.current;
    const stop = () => {
      active.current = false;
      for (const controller of jobs.keys()) controller.abort();
      jobs.clear();
    };
    const off = onDataEvent((topic) => { if (topic === 'reset' || topic === 'unauthorized') stop(); });
    return () => { off(); stop(); };
  }, [open]);

  const bring = useCallback(async (file, required) => {
    if (!active.current || !file) return null;
    const job = new AbortController();
    const jobs = pending.current;
    const update = (ratio) => {
      if (job.signal.aborted) return;
      if (ratio == null) jobs.delete(job); else jobs.set(job, { size: file.size || 1, ratio });
      let total = 0, sent = 0;
      for (const item of jobs.values()) { total += item.size; sent += item.size * item.ratio; }
      setProgress(total ? `${Math.round(100 * sent / total)}%` : null);
    };
    try {
      while (!job.signal.aborted) {
        update(0);
        let result;
        try {
          result = await libraryActions.importFile(file, update, job.signal, database.current);
        } catch (err) {
          if (job.signal.aborted || err.name === 'AbortError' || err.status === 401 || !await retry(t, file.name, job.signal)) return null;
          continue;
        }
        if (job.signal.aborted || (required && required !== 'file' && result.kind !== required)) {
          libraryActions.releaseImage(result.url);
          if (!job.signal.aborted) toast(t(required === 'image' ? 'editor.notPicture' : 'lightbox.broken'), { tone: 'warn' });
          return null;
        }
        if (result.kind === 'attachment' && (file.type.startsWith('image/') || /\.(avif|hei[cf])$/i.test(file.name))) {
          toast(t('editor.asAttachment', { name: file.name }), { tone: 'warn' });
        }
        if (result.possibleDuplicate) toast(t('editor.duplicate', { name: file.name }));
        previews?.add(result.url);
        return result;
      }
      return null;
    } finally { update(null); }
  }, [previews, t]);
  return { bring, busy: progress != null, progress };
}
