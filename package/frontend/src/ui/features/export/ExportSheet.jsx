import { useEffect, useRef, useState } from 'react';
import { FILE_KINDS, exportActions, useExportPlan, useLastExportConfig } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { errorText } from '../../../i18n/errors.js';
import { FILE_ICON, downloadExport } from '../../lib/files.js';
import { dayKey, useFormat } from '../../lib/format.js';
import { useKept } from '../../lib/useKept.js';
import { Icon } from '../../icons/Icon.jsx';
import { Button, Checkbox, IconButton, Tick } from '../../components/controls.jsx';
import { Calendar } from '../../components/calendar.jsx';
import { Popover, Sheet } from '../../components/overlay.jsx';
import { Spinner, toast } from '../../components/feedback.jsx';
import { Avatar, Picture } from '../../components/media.jsx';
import { AuthorSelector } from '../../components/AuthorSelector.jsx';
import { ModeField } from './ModeField.jsx';
import { TemplateInput } from './TemplateInput.jsx';
import { TreePreview } from './TreePreview.jsx';
import s from './ExportSheet.module.css';

/** To begin with, posts lie in the folder of their author by date, and files in one for every month. */
const DEFAULTS = {
  mode: 'posts', dates: { mode: 'all' }, dayPosts: null, fileTypes: null, maxPerDir: 5,
  postTemplate: [
    { type: 'key', kind: 'agg', id: 'authorName' }, { type: 'text', text: '/' },
    { type: 'key', kind: 'data', id: 'publishedDate' }, { type: 'text', text: '_' }, { type: 'key', kind: 'data', id: 'postTitle' },
  ],
  template: [
    { type: 'key', kind: 'agg', id: 'authorName' }, { type: 'text', text: '/' },
    { type: 'key', kind: 'agg', id: 'publishedDate', fmt: 'publishedYearMonth' }, { type: 'text', text: '/' },
    { type: 'key', kind: 'data', id: 'postTitle' }, { type: 'text', text: '_' }, { type: 'key', kind: 'data', id: 'position' },
  ],
};
const PRESETS = ['today', 'd7', 'd30', 'month', 'year', 'all'];
function presetRange(key) {
  const now = new Date(), today = dayKey(now);
  const back = (n) => { const d = new Date(now); d.setDate(d.getDate() - n); return dayKey(d); };
  return {
    today: { mode: 'range', from: today, to: today },
    d7: { mode: 'range', from: back(6), to: today },
    d30: { mode: 'range', from: back(29), to: today },
    month: { mode: 'range', from: dayKey(new Date(now.getFullYear(), now.getMonth(), 1)), to: today },
    year: { mode: 'range', from: `${now.getFullYear()}-01-01`, to: today },
    all: { mode: 'all' },
  }[key];
}
const sameDates = (a, b) => a.mode === b.mode && (a.mode === 'all' || (a.from === b.from && a.to === b.to));

export default function ExportSheet({ nonce, ...props }) {
  return <ExportForm key={nonce} {...props} />;
}

function ExportForm({ open, onClose, scope = 'home', authorId, postId, postDay }) {
  const t = useT();
  const fmt = useFormat();
  const scopeKey = scope === 'home' ? 'home' : `author:${authorId}`;
  const last = useLastExportConfig(open ? scopeKey : null);
  const [cfg, setCfg] = useState(null);
  const [starting, setStarting] = useState(false);

  // each opening: the page's last configuration; the author page always includes its author; a post selects itself
  useEffect(() => {
    if (!open || cfg || last.loading || (!last.settled && !last.error)) return;
    const base = { ...DEFAULTS, authorIds: scope === 'home' ? [] : [authorId], ...last.data };
    if (scope !== 'home' && !base.authorIds.includes(authorId)) base.authorIds = [authorId, ...base.authorIds];
    if (postId && postDay) Object.assign(base, { dates: { mode: 'range', from: postDay, to: postDay }, dayPosts: [postId] });
    setCfg(base);
  }, [open, cfg, last.loading, last.settled, last.error, last.data, scope, authorId, postId, postDay]);

  const set = (patch) => {
    const next = { ...cfg, ...patch };
    setCfg(next);
    exportActions.saveConfig(scopeKey, next);
  };
  // closed it asks for nothing more, and goes with what it had
  const { options, platforms, keys, posts, dayPosts, loadingDay, plan, planning, problems, error } = useKept(useExportPlan(scope, open ? cfg : null), !open);
  const allTypes = options?.fileTypes.map((f) => f.ext) ?? [];
  const errors = problems.map((code) => t('export.errors.' + code));
  if (error?.code === 'invalid') errors.push(errorText(t, error));
  const canStart = plan?.files > 0 && !starting;
  const asPosts = cfg?.mode === 'posts', template = asPosts ? 'postTemplate' : 'template';
  const example = asPosts ? 'md' : cfg?.fileTypes?.find((ext) => allTypes.includes(ext)) ?? allTypes[0];
  const inside = plan && (asPosts
    ? [t('author.postCount', { n: fmt.number(plan.posts) }), plan.files > plan.posts && t('export.attachmentCount', { n: fmt.number(plan.files - plan.posts) }), fmt.bytes(plan.bytes)].filter(Boolean).join(' · ')
    : t('export.summary', { files: fmt.number(plan.files), size: fmt.bytes(plan.bytes) }));

  const start = async () => {
    if (!canStart) return;
    setStarting(true);
    try {
      const { taskId } = await exportActions.start(plan);
      exportActions.saveConfig(scopeKey, { ...cfg, dayPosts });
      toast(asPosts ? t('export.startedPosts', { n: fmt.number(plan.posts) }) : t('export.started', { n: fmt.number(plan.files) }), { tone: 'ok', icon: 'archive' });
      onClose();
      downloadExport(taskId);
    } catch { /* The request client reports submission errors. */ }
    finally { setStarting(false); }
  };

  return (
    <Sheet open={open} onClose={onClose} label={t('export.title')}>
      <div className={s.sheet}>
        <header className={s.head}>
          <span className={s.mark}><Icon name="export" size={19} /></span>
          <h2 className={s.title}>{scope === 'home' ? t('export.homeTitle') : t('export.authorTitle')}</h2>
          <IconButton icon="close" label={t('common.close')} onClick={onClose} />
        </header>
        {!cfg ? <div className={s.wait}><Spinner size={22} /></div> : (
          <div className={s.main}>
            <div className={s.config}>
              <ModeField value={cfg.mode} onChange={(mode) => set({ mode })} />
              <Section n={1} title={t('export.authors')}>
                <AuthorsField ids={cfg.authorIds} options={options?.authors ?? []} platforms={platforms} onChange={(authorIds) => set({ authorIds, dayPosts: null })} />
              </Section>
              <Section n={2} title={t('export.dates')}>
                <DatesField cfg={cfg} set={set} marks={options?.calendar}>
                  {loadingDay ? <Spinner size={16} /> : posts && <DayPosts posts={posts} selected={dayPosts} set={set} />}
                </DatesField>
              </Section>
              {!asPosts && (
                <Section n={3} title={t('export.fileTypes')} aside={allTypes.length > 0 && (
                  <span className={s.miniActions}>
                    <button type="button" onClick={() => set({ fileTypes: null })}>{t('common.selectAll')}</button>
                    <button type="button" onClick={() => set({ fileTypes: [] })}>{t('common.selectNone')}</button>
                  </span>
                )}>
                  <TypesField types={options?.fileTypes ?? []} value={cfg.fileTypes} onChange={(fileTypes) => set({ fileTypes })} />
                </Section>
              )}
            </div>

            <div className={s.result}>
              <div className={s.nameBlock}>
                <div className={s.nameHead}><span className={s.step}>{asPosts ? 3 : 4}</span>{t('export.fileName')}</div>
                <TemplateInput key={template} value={cfg[template]} onChange={(next) => set({ [template]: next })} catalog={keys} suffix={example && '.' + example} invalid={errors.length > 0} />
                {errors.length > 0 && <ul className={s.errors}>{errors.map((message) => <li key={message}><Icon name="alert" size={14} />{message}</li>)}</ul>}
              </div>
              <TreePreview plan={plan} loading={planning} none={t(asPosts ? 'export.noPosts' : 'export.noFiles')} maxPerDir={cfg.maxPerDir} onMaxPerDir={(maxPerDir) => set({ maxPerDir })} />
            </div>
          </div>
        )}
        <footer className={s.foot}>
          <div className={s.summary}>
            {inside && <span className="num">{inside}</span>}
          </div>
          <Button variant="ghost" className={s.cancel} onClick={onClose}>{t('common.cancel')}</Button>
          <Button variant="primary" icon="download" disabled={!canStart} loading={starting} onClick={start}>{t('export.start')}</Button>
        </footer>
      </div>
    </Sheet>
  );
}

function Section({ n, title, aside, children }) {
  return (
    <section className={s.section}>
      <div className={s.sectionHead}>
        <span className={s.step}>{n}</span>
        <h3 className={s.sectionTitle}>{title}</h3>
        {aside}
      </div>
      {children}
    </section>
  );
}

/** The chosen authors as a compact summary; the full selector opens on demand. */
function AuthorsField({ ids, options, platforms, onChange }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const btn = useRef(null);
  const chosen = ids.map((id) => options.find((a) => a.id === id)).filter(Boolean);
  const nPlatforms = new Set(chosen.map((a) => a.platformId)).size;
  const SHOW = 4;
  return (
    <div className={s.authors}>
      <button ref={btn} type="button" className={s.authorField} data-empty={!chosen.length} onClick={() => setOpen((v) => !v)} aria-expanded={open}>
        {chosen.length ? (
          <>
            <span className={s.stackAv}>{chosen.slice(0, SHOW).map((a) => <Avatar key={a.id} src={a.avatar} name={a.name} size={24} />)}</span>
            <span className={s.authorSummary}>
              <span className={s.authorNames}>{chosen.slice(0, 2).map((a) => a.name).join(t('common.and'))}{chosen.length > 2 ? ` +${chosen.length - 2}` : ''}</span>
              <span className={s.authorMeta}>{t('picker.authorsCount', { n: chosen.length })} · {t('picker.platformsCount', { n: nPlatforms })}</span>
            </span>
          </>
        ) : (
          <span className={s.authorSummary}><span className={s.authorNames}>{t('export.addAuthors')}</span></span>
        )}
        <Icon name="chevron-down" size={15} className={s.fieldChev} />
      </button>
      <Popover open={open} onClose={() => setOpen(false)} anchor={btn} placement="bottom-start" trapFocus={false} label={t('export.addAuthors')}>
        <AuthorSelector authors={options} platforms={platforms ?? []} value={ids} onChange={onChange} autoFocus />
      </Popover>
    </div>
  );
}

/** The date range as one field; presets and the calendar share a popover. */
function DatesField({ cfg, set, marks, children }) {
  const t = useT();
  const fmt = useFormat();
  const [open, setOpen] = useState(false);
  const btn = useRef(null);
  const d = cfg.dates;
  const single = d.mode === 'range' && d.from === d.to ? d.from : null;
  const days = d.mode === 'range' ? Math.round((new Date(`${d.to}T00:00`) - new Date(`${d.from}T00:00`)) / 86400000) + 1 : 0;
  const preset = PRESETS.find((p) => sameDates(d, presetRange(p)));
  const rangeText = d.mode === 'all' ? t('export.allDates') : single ? fmt.date(single) : `${fmt.date(d.from)} – ${fmt.date(d.to)}`;
  return (
    <div className={s.dates}>
      <button ref={btn} type="button" className={s.pickField} aria-expanded={open} onClick={() => setOpen((v) => !v)}>
        <Icon name="calendar" size={16} className={s.pickIcon} />
        <span className={s.pickText}>
          <span className={s.pickMain}>{preset && preset !== 'all' ? t(`export.presets.${preset}`) : rangeText}</span>
          {d.mode === 'range' && <span className={s.pickSub}>{preset && preset !== 'all' ? `${rangeText} · ` : ''}{t('export.days', { n: days })}</span>}
        </span>
        <Icon name="chevron-down" size={15} className={s.fieldChev} />
      </button>
      <Popover open={open} onClose={() => setOpen(false)} anchor={btn} placement="bottom-start" trapFocus={false} label={t('export.dates')}>
        <div className={s.datePop}>
          <ul className={s.presetList}>
            {PRESETS.map((p) => (
              <li key={p}>
                <button type="button" data-on={preset === p} onClick={() => { set({ dates: presetRange(p), dayPosts: null }); setOpen(false); }}>
                  {t(`export.presets.${p}`)}{preset === p && <Icon name="check" size={14} />}
                </button>
              </li>
            ))}
          </ul>
          <div className={s.calPop}>
            <Calendar mode="range" value={d.mode === 'range' ? { from: d.from, to: d.to } : null} marks={marks} maxDay={dayKey(new Date())}
              onChange={(r) => set({ dates: { mode: 'range', from: r.from, to: r.to }, dayPosts: null })} />
          </div>
        </div>
      </Popover>
      {children}
    </div>
  );
}

/** File types grouped by kind: one line per kind, its extensions unfold on demand. */
function TypesField({ types, value, onChange }) {
  const t = useT();
  const fmt = useFormat();
  const [open, setOpen] = useState(() => new Set());
  const all = types.map((x) => x.ext);
  const on = new Set(value?.filter((e) => all.includes(e)) ?? all);
  const label = (ext) => ext ? '.' + ext : t('export.noExtension');
  const kinds = FILE_KINDS.map((k) => ({ k, list: types.filter((x) => x.kind === k) })).filter((g) => g.list.length);
  const put = (exts, yes) => {
    const next = new Set(on);
    for (const e of exts) (yes ? next.add(e) : next.delete(e));
    onChange(next.size === all.length ? null : all.filter((e) => next.has(e)));
  };
  if (!types.length) return <div className={s.typesNone}>{t('export.noTypes')}</div>;
  return (
    <ul className={s.kinds}>
      {kinds.map(({ k, list }) => {
        const exts = list.map((x) => x.ext), n = exts.filter((e) => on.has(e)).length;
        const files = list.reduce((sum, x) => sum + (on.has(x.ext) ? x.count : 0), 0);
        const expanded = open.has(k);
        return (
          <li key={k} className={s.kind} data-open={expanded} data-off={n === 0}>
            <div className={s.kindRow}>
              <button type="button" className={s.kindTick} onClick={() => put(exts, n !== exts.length)} aria-label={t(`export.kinds.${k}`)}>
                <Tick state={n === 0 ? 'off' : n === exts.length ? 'on' : 'mixed'} size={16} />
              </button>
              <button type="button" className={s.kindMain} aria-expanded={expanded}
                onClick={() => setOpen((cur) => { const x = new Set(cur); if (x.has(k)) x.delete(k); else x.add(k); return x; })}>
                <Icon name={FILE_ICON[k]} size={15} className={s.kindIcon} />
                <span className={s.kindName}>{t(`export.kinds.${k}`)}</span>
                <span className={`${s.kindMeta} num`}>
                  {exts.length > 1 ? t('export.kindTypes', { n, total: exts.length }) : label(exts[0])} · {t('export.kindFiles', { n: fmt.number(files) })}
                </span>
                {exts.length > 1 && <Icon name="chevron-down" size={14} className={s.kindChev} />}
              </button>
            </div>
            {expanded && exts.length > 1 && (
              <div className={s.exts}>
                {list.map(({ ext, count }) => (
                  <button key={ext} type="button" className={s.ext} aria-pressed={on.has(ext)} onClick={() => put([ext], !on.has(ext))}>
                    {label(ext)}<span className="num">{fmt.number(count)}</span>
                  </button>
                ))}
              </div>
            )}
          </li>
        );
      })}
    </ul>
  );
}

/** One day picked: every post of that day, all ticked unless the user says otherwise. */
function DayPosts({ posts, selected, set }) {
  const t = useT();
  const chosen = new Set(selected ?? posts.map((p) => p.id));
  const n = chosen.size;
  const setChosen = (ids) => set({ dayPosts: ids.length === posts.length ? null : ids });
  return (
    <div className={s.day}>
      <div className={s.dayHead}>
        <Checkbox checked={n === posts.length && n > 0} indeterminate={n > 0 && n < posts.length} disabled={!posts.length}
          onChange={(on) => setChosen(on ? posts.map((p) => p.id) : [])} label={t('export.dayPosts', { n: posts.length })} />
        {posts.length > 0 && <span className={`${s.dayCount} num`}>{t('export.selectedPosts', { n, total: posts.length })}</span>}
      </div>
      <ul className={s.dayList}>
        {posts.map((p) => (
          <li key={p.id}>
            <Checkbox className={s.dayRow} checked={chosen.has(p.id)} onChange={(on) => setChosen(on ? [...chosen, p.id] : [...chosen].filter((x) => x !== p.id))}
              label={
                <span className={s.dayItem}>
                  <Picture src={p.cover} className={s.dayCover} />
                  <span className={s.dayText}>
                    <span className={s.dayTitle}>{p.title}</span>
                    <span className={s.dayAuthor}><Avatar src={p.author?.avatar} name={p.author?.name} size={14} />{p.author?.name}</span>
                  </span>
                </span>
              } />
          </li>
        ))}
      </ul>
    </div>
  );
}
