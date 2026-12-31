import { useEffect, useRef, useState } from 'react';
import { settingsActions, useAccess, useDatabaseContents, useDatabases, useSettingsBackup, useSettings, useSettingsStorage } from '../../../bridge/index.js';
import { useOverlays } from '../../../app/shell.jsx';
import { useT } from '../../../i18n/index.jsx';
import { useFormat } from '../../lib/format.js';
import { switchTheme } from '../../lib/theme.js';
import { Icon } from '../../icons/Icon.jsx';
import { IconButton, Segmented } from '../../components/controls.jsx';
import { Drum } from '../../components/database.jsx';
import { Dialog } from '../../components/overlay.jsx';
import { navigate, paths } from '../../../app/router.jsx';
import { Painted } from '../../art/land/Painted.jsx';
import { StackMark, useStorageWords } from '../../pages/stats/Storage.jsx';
import { Books, Shelf, authorsIn } from '../databases/Books.jsx';
import { goneText } from '../databases/words.js';
import { PasswordSetting, ServerSetting } from './AccessSettings.jsx';
import { McpSetting } from './McpSettings.jsx';
import { IndexSetting } from './IndexSettings.jsx';
import s from './SettingsDialog.module.css';

const SECTIONS = [
  { id: 'general', icon: 'sliders' },
  { id: 'data', icon: 'database' },
  { id: 'index', icon: 'index' },
  { id: 'access', icon: 'lock' },
  { id: 'mcp', icon: 'mcp' },
];

/** Settings, grouped by what they are about. `section` opens a group directly; `focus` highlights one setting in it. */
export default function SettingsDialog({ open, onClose, section = 'general', focus, nonce }) {
  const t = useT();
  const access = useAccess();
  const { version } = useSettings();
  const { primary, several } = useDatabases();
  const { open: openOverlay } = useOverlays();
  const [current, setCurrent] = useState(section);
  const [spot, setSpot] = useState(null);          // { id, n }: a setting to bring forward
  useEffect(() => { if (open) { setCurrent(section); setSpot(focus ? { id: focus, n: Date.now() } : null); } }, [open, nonce]); // eslint-disable-line react-hooks/exhaustive-deps
  const go = (id, f = null) => { setCurrent(id); setSpot(f ? { id: f, n: Date.now() } : null); };
  // the big work surfaces open on their own; settings steps aside for them
  const handOff = (name, props) => { onClose(); openOverlay(name, props); };

  const status = {
    access: [access.password.enabled && 'lock', (access.server.enabled || access.server.running) && 'broadcast'].filter(Boolean),
    mcp: access.mcp.enabled ? ['dot'] : [],
  };

  return (
    <Dialog open={open} onClose={onClose} bare label={t('settings.title')} className={s.dialog}>
      <div className={s.layout}>
        <nav className={s.nav} aria-label={t('settings.title')}>
          <h2 className={s.title}>{t('settings.title')}</h2>
          <ul className={s.navList}>
            {SECTIONS.map((x) => (
              <li key={x.id}>
                <button type="button" className={s.navItem} data-on={current === x.id} aria-current={current === x.id ? 'page' : undefined} onClick={() => go(x.id)}>
                  <Icon name={x.icon} size={17} />
                  <span className={s.navLabel}>{t(`settings.sections.${x.id}`)}</span>
                  {status[x.id]?.length > 0 && (
                    <span className={s.navStatus}>
                      {status[x.id].map((k) => (k === 'dot' ? <i key={k} className={s.onDot} /> : <Icon key={k} name={k} size={13} />))}
                    </span>
                  )}
                </button>
              </li>
            ))}
          </ul>
          {several && <p className={s.owner}><Drum database={primary} size={13} />{t('settings.of', { name: primary.name })}</p>}
          <div className={s.about}>{t('settings.about', { version })}</div>
        </nav>
        <div className={s.pane}>
          <header className={s.paneHead}>
            <h3 className={s.paneTitle}>{t(`settings.sections.${current}`)}</h3>
            <IconButton icon="close" label={t('common.close')} onClick={onClose} />
          </header>
          <div className={s.paneBody} key={current}>
            {current === 'general' && <General />}
            {current === 'data' && <Data onOpenDatabases={() => handOff('databases')} onOpenBackup={(databaseId) => handOff('backup', { databaseId })} onOpenStats={() => { onClose(); navigate(paths.stats()); }} />}
            {current === 'access' && (
              <>
                <PasswordSetting highlight={spot?.id === 'password' ? spot.n : 0} />
                <ServerSetting onSuggestPassword={() => go('access', 'password')} />
              </>
            )}
            {current === 'index' && <IndexSetting onOpen={() => handOff('index')} />}
            {current === 'mcp' && <McpSetting onManage={() => handOff('mcp')} />}
          </div>
        </div>
      </div>
    </Dialog>
  );
}

function General() {
  const t = useT();
  const settings = useSettings();
  const themeRef = useRef(null);
  const setTheme = (theme) => switchTheme(theme, themeRef.current?.querySelector(`[data-selected="false"]`));
  return (
    <section className={s.group}>
      <div className={s.row}>
        <div className={s.label}><Icon name="language" size={18} />{t('settings.language')}</div>
        <Segmented value={settings.language} onChange={(v) => settingsActions.update({ language: v })} label={t('settings.language')}
          options={[{ value: 'en', label: 'English' }, { value: 'zh-CN', label: '简体中文' }]} />
      </div>
      <div className={s.row}>
        <div className={s.label}><Icon name="palette" size={18} />{t('settings.theme')}</div>
        <div ref={themeRef}>
          <Segmented value={settings.theme} onChange={setTheme} label={t('settings.theme')}
            options={[{ value: 'light', label: t('settings.light'), icon: 'sun' }, { value: 'dark', label: t('settings.dark'), icon: 'moon' }]} />
        </div>
      </div>
    </section>
  );
}

function Data({ onOpenDatabases, onOpenBackup, onOpenStats }) {
  const t = useT();
  const { syncThreads: threads } = useSettings();
  const setLanes = (syncThreads) => settingsActions.update({ syncThreads });

  return (
    <section className={s.group}>
      <div className={s.row}>
        <div className={s.label}><Icon name="layers" size={18} />{t('settings.threads')}</div>
        <div className={s.lanesWrap}>
          <IconButton icon="minus" size="sm" label="−" tip={false} disabled={threads <= 1} onClick={() => setLanes(threads - 1)} />
          <div className={s.lanes} role="slider" aria-label={t('settings.threads')} aria-valuemin={1} aria-valuemax={8} aria-valuenow={threads} tabIndex={0}
            onKeyDown={(e) => { if (e.key === 'ArrowRight' || e.key === 'ArrowUp') setLanes(Math.min(8, threads + 1)); if (e.key === 'ArrowLeft' || e.key === 'ArrowDown') setLanes(Math.max(1, threads - 1)); }}>
            {Array.from({ length: 8 }, (_, i) => (
              <button key={i} type="button" tabIndex={-1} className={s.lane} data-on={i < threads} style={{ '--i': i }} onClick={() => setLanes(i + 1)} aria-label={String(i + 1)} />
            ))}
          </div>
          <IconButton icon="plus" size="sm" label="+" tip={false} disabled={threads >= 8} onClick={() => setLanes(threads + 1)} />
          <span className={`${s.lanesValue} num`}>{t('settings.threadsValue', { n: threads })}</span>
        </div>
      </div>
      <DatabasesCard onOpen={onOpenDatabases} />
      <StorageCard onOpen={onOpenStats} />
      <BackupCard onOpen={onOpenBackup} />
    </section>
  );
}

const SMALL = 36, ROOM = 132;    // px: how long a tall volume is there, and how much room there is for all of them. Most are 0.185 as thick as they are long
/** Where the database is, or which ones are open together, and the way to change that. */
function DatabasesCard({ onOpen }) {
  const t = useT();
  const { list, primary, several } = useDatabases();
  const contents = useDatabaseContents(true);
  const gone = list.find((d) => !d.available), shown = list.slice(0, 4);
  return (
    <button type="button" className={s.backup} onClick={onOpen}>
      <span className={`${s.mini} ${s.books}`}>
        {shown.map((d) => <Books key={d.id || d.path} database={d} authors={authorsIn(contents, d)} size={SMALL} most={Math.floor((ROOM / shown.length - 10) / (SMALL * 0.185))} />)}
        <Shelf scale={0.6} />
      </span>
      <span className={s.backupText}>
        <span className={s.backupTitle}><Icon name="database" size={16} />{t('databases.title')}</span>
        <span className={s.backupMeta}>{several ? t('databases.count', { n: list.length }) : primary?.path}</span>
        {gone ? <span className={`${s.backupMeta} ${s.gone}`}>{goneText(t, gone)}</span>
          : several && <span className={`${s.backupMeta} ${s.names}`}>{list.map((d) => d.name).join(t('common.and'))}</span>}
      </span>
      <span className={s.backupGo}>{t('common.manage')}<Icon name="arrow-right" size={15} /></span>
    </button>
  );
}

/** What the database takes up, and the way to the statistics. */
function StorageCard({ onOpen }) {
  const t = useT();
  const { data } = useSettingsStorage();
  const words = useStorageWords();
  const says = data && words(data);
  return (
    <button type="button" className={s.backup} onClick={onOpen}>
      {data ? <StackMark storage={data.storage} /> : <span className={s.mini} />}
      <span className={s.backupText}>
        <span className={s.backupTitle}><Icon name="stats" size={16} />{t('stats.storage.title')}</span>
        <span className={`${s.backupMeta} num`}>{says?.total ?? '\u00a0'}</span>
        <span className={`${s.backupMeta} num`}>{says?.free ?? '\u00a0'}</span>
      </span>
      <span className={s.backupGo}>{t('stats.open')}<Icon name="arrow-right" size={15} /></span>
    </button>
  );
}

/**
 * The data-backup entry: how the snapshots stand. If those of a database cannot be read it says so, and leads there. onOpen(databaseId): undefined for the one that is
 * shown first anyway
 */
function BackupCard({ onOpen }) {
  const t = useT();
  const fmt = useFormat();
  const { list } = useDatabases();
  const { data } = useSettingsBackup();
  const snaps = data?.snapshots ?? [], last = snaps.at(-1), pending = data?.pending.total ?? 0;
  const [trouble] = data?.troubles ?? [], newer = trouble?.kind === 'newer', owner = trouble?.databaseId && list.find((d) => d.id === trouble.databaseId)?.name;
  const none = !!trouble && !last;               // there is nothing to tell but that
  return (
    <button type="button" className={s.backup} onClick={() => onOpen(trouble?.databaseId)}>
      {none ? <SmallCanvases bare={!newer} /> : <SmallTimeline snaps={snaps} pending={pending} />}
      <span className={s.backupText}>
        <span className={s.backupTitle}><Icon name="snapshot" size={16} />{t('backup.entry')}</span>
        {!none && <span className={s.backupMeta}>{data ? (last ? t('settings.backupMeta', { n: snaps.length, date: fmt.relative(last.createdAt) }) : t('settings.backupNone')) : '\u00a0'}</span>}
        {trouble ? <span className={`${s.backupMeta} ${s.gone} ${s.whole}`}>{t(`settings.backup${newer ? 'Update' : 'Unread'}${owner ? 'Of' : ''}`, { name: owner })}</span>
          : data && (pending > 0 || last) && <span className={s.backupState} data-pending={pending > 0}><i />{pending > 0 ? t('settings.backupPending', { n: fmt.number(pending) }) : t('settings.backupClean')}</span>}
      </span>
      <span className={s.backupGo}>{t('settings.open')}<Icon name="arrow-right" size={15} /></span>
    </button>
  );
}

/** Some canvases that are turned to the wall, as in the window that the card leads to. bare: the one in the middle has lost its cloth */
function SmallCanvases({ bare }) {
  const { theme } = useSettings();
  const canvases = [{ x: 30, y: 38, w: 38, h: 30, turn: -0.04 }, { x: 103, y: 38, w: 34, h: 37, turn: 0.05 }, { x: 66, y: 40, w: 46, h: 34, turn: -0.01, bare }];
  return <Painted className={s.mini} w={140} h={44} rank={2} job={{ type: 'turned', w: 140, h: 44, canvases, size: 0.95, shade: theme === 'dark' ? '#34335c' : '#a596b4' }} />;
}

/** The recent snapshots, each one placed by its date, its bar showing how much it saved, ending in "now" with what is still unsaved. */
function SmallTimeline({ snaps, pending }) {
  const last = snaps.at(-1), shown = snaps.slice(-8);
  const W = 140, AXIS = 34, X0 = 6, X1 = W - 8;
  const t0 = shown.length ? Date.parse(shown[0].createdAt) : Date.now(), t1 = Date.now();
  const xOf = (iso) => X0 + ((Date.parse(iso) - t0) / Math.max(1, t1 - t0)) * (X1 - X0 - 16);
  const max = Math.max(1, pending, ...shown.map((x) => x.changes.total));
  const h = (n) => (n ? 4 + 18 * Math.sqrt(n / max) : 0);
  const lastX = last ? xOf(last.createdAt) : X0;
  return (
    <svg className={s.mini} viewBox={`0 0 ${W} 44`} aria-hidden="true">
      <path d={`M2 ${AXIS}H${W - 2}`} className={s.miniAxis} />
      {last && <path d={`M${lastX} ${AXIS}H${X1}`} className={s.miniLit} data-pending={pending > 0} />}
      {shown.map((x, i) => {
        const cx = xOf(x.createdAt);
        return (
          <g key={x.id} className={s.miniSnap} style={{ '--k': i }}>
            <rect x={cx - 2} y={AXIS - 5 - h(x.changes.total)} width={4} height={h(x.changes.total)} rx={1.5} />
            <circle cx={cx} cy={AXIS} r={2.6} />
          </g>
        );
      })}
      <g className={s.miniNow} data-pending={pending > 0} style={{ '--k': shown.length }}>
        {pending > 0 && <rect x={X1 - 2.5} y={AXIS - 5 - h(pending)} width={5} height={h(pending)} rx={1.5} />}
        <circle cx={X1} cy={AXIS} r={3.4} />
      </g>
    </svg>
  );
}
