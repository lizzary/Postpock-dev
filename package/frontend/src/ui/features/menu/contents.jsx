// What the menu of the right mouse button offers, by what it was opened on (see lib/about.js):
//
//   post      { post: { id, title, cover (address), publishedAt }, author }: of one a link leads to only the id and a name is known
//   file      { file: { id, kind (null: not to be seen or heard), name, ext, url, preview }, post, author, view (show it large), at (where it is, if
//             that leads somewhere itself: 'post' | 'multimedia') }
//   several   { ids, files (are they files, or posts), looks: [address] }; with take(ids), as in a post and a file, whoever lists the favorites takes them out
//   author    { author: { id, name, avatar, … }, platform, at (where it is, if that leads somewhere itself: 'sync') }, or behind a link { author: { id }, name }
//   platform  { platform, databaseId (only what is in that database is shown), files (has it any), open (show only it, where that is not a page of its own) }
//   listed    { title, sub, platform, look (in place of the mark of the platform) }: a post or an author on a platform that are not in the library, or several things in
//             a list; without a title the list itself. All there is to do with it is in `also`
//   text      { text } · link { href } · place { to, name } · page
//
// here: this is what the page, or the lightbox, is about; it need not be opened then, nor marked · also: [[item]], what else there is to do where it was
// opened · leave(): closes the window it is in, before another page is opened
import { libraryActions, useAuthorList, useFavoriteIds, useFoundPost, usePlatforms, useSettings } from '../../../bridge/index.js';
import { useOverlays, usePageMetaValue } from '../../../app/shell.jsx';
import { currentRoute, navigate, paths } from '../../../app/router.jsx';
import { useT } from '../../../i18n/index.jsx';
import { hostOf } from '../../lib/address.js';
import { back } from '../../lib/back.js';
import { copyText } from '../../lib/clipboard.js';
import { FILE_ICON, tintOf } from '../../lib/files.js';
import { shortcut } from '../../lib/keys.js';
import { switchTheme } from '../../lib/theme.js';
import { useDownload } from '../../lib/useDownload.js';
import { Icon } from '../../icons/Icon.jsx';
import { toast } from '../../components/feedback.jsx';
import { Avatar, Picture } from '../../components/media.jsx';
import { PlatformMark } from '../../components/platform.jsx';
import { showInMultimedia } from '../../pages/multimedia/ways.js';
import { showPlatform } from '../../pages/home/Library.jsx';
import { useKeeping } from '../favorites/useKeeping.js';
import { usePictureActions } from '../lightbox/usePictureActions.js';
import s from './ContextMenu.module.css';

const LONGEST = 28;              // letters of a selected text that are repeated in the menu
const PLAY = new Set(['video', 'audio']);

/** → { head: { look, title, sub, database (its databaseId) } | null, groups: [[{ icon, label, keys, danger, star, onClick(from: { x, y }) }]] } */
export function useContents(subject) {
  const t = useT();
  const { open } = useOverlays();
  const { theme } = useSettings();
  const meta = usePageMetaValue();
  const kept = useFavoriteIds(), keep = useKeeping();
  const download = useDownload(), { copy: copyPicture, alike } = usePictureActions();
  const { data: authors } = useAuthorList(), { data: platforms } = usePlatforms();
  const linked = subject.type === 'post' && subject.post.cover === undefined;
  const { data: found } = useFoundPost(linked ? subject.post.id : null);
  const { here, at, also = [], leave } = subject;

  const go = (to) => () => { leave?.(); navigate(to); };
  const inWindow = (name, props) => () => { leave?.(); open(name, props); };
  const copy = async (text, says) => { const ok = await copyText(text); toast(t(ok ? says : 'menu.copyFailed'), ok ? { tone: 'ok', icon: 'copy' } : { tone: 'warn' }); };
  const opens = (to, label = t('common.open')) => [!here && { icon: 'arrow-right', label, onClick: go(to) }, { icon: 'new-tab', label: t('menu.newTab'), onClick: () => window.open(`#${to}`, '_blank') }];
  const copyLink = (to) => ({ icon: 'link', label: t('menu.copyLink'), onClick: () => copy(`${location.origin}${location.pathname}#${to}`, 'menu.linkCopied') });
  /** Adds what it is about to the favorites, or takes it out. whole: the post a file is from */
  const star = (ids, whole) => {
    const on = ids.every((id) => kept[id]);
    return { icon: whole && !on ? 'star-post' : on ? 'star-on' : 'star', star: on ? 'on' : 'off', label: t(whole ? (on ? 'favorites.removePost' : 'favorites.addPost') : on ? 'favorites.remove' : 'favorites.add'), onClick: (from) => (on && subject.take ? subject.take(ids) : keep(ids, !on, from)) };
  };

  const CONTENTS = {
    post: () => {
      const { post: { id, ...given } } = subject, post = { ...given, title: found?.title ?? given.title, cover: given.cover ?? found?.cover?.url }, author = subject.author ?? found?.author;
      /** Of a post behind a link all else has to be read first. */
      const whole = async () => {
        const p = author && given.publishedAt ? { authorId: author.id, publishedAt: given.publishedAt } : found ?? await libraryActions.findPost(id);
        if (!p) toast(t('post.notFound'), { tone: 'warn' });
        return p;
      };
      return {
        head: { look: <Picture src={post.cover} className={s.cover} eager />, title: post.title, sub: author?.name ?? '\u00a0', database: author?.databaseId },
        groups: [opens(paths.post(id)), [star([id])], [
          currentRoute().name !== 'author' && { icon: 'user', label: t('stats.toAuthor'), onClick: async () => { const p = await whole(); if (p) go(paths.author(p.authorId))(); } },
          { icon: 'download', label: t('common.download'), onClick: () => download(id) },
          { icon: 'export', label: t('bar.export'), onClick: async () => { const p = await whole(); if (p) inWindow('export', { scope: 'author', authorId: p.authorId, postId: id, postDay: p.publishedAt.slice(0, 10) })(); } },
          copyLink(paths.post(id)),
        ]],
      };
    },
    file: () => {
      const { file, post, author, view } = subject, { id, kind, name, ext, preview } = file, picture = kind === 'image';
      return {
        head: { look: preview ? <Picture src={preview} className={s.cover} eager /> : <span className={`${s.sheet} typed`} style={{ '--tint': tintOf(ext) }}><Icon name={FILE_ICON[kind] ?? (ext === 'zip' ? 'archive' : 'file')} size={17} /><b>{ext}</b></span>, title: `${name}.${ext}`, sub: `${author.name} · ${post.title}` },
        groups: [
          [view && { icon: PLAY.has(kind) ? 'play' : 'expand', label: t(PLAY.has(kind) ? 'post.play' : 'multimedia.view'), onClick: () => view(id) }, at !== 'post' && { icon: 'arrow-up-right', label: t('multimedia.openPost'), onClick: subject.toPost ?? go(paths.post(post.id)) }],
          [star([id]), star([post.id], true)],
          [
            { icon: 'download', label: t('common.download'), onClick: () => download(id) },
            picture && copyPicture && { icon: 'copy', label: t('lightbox.copy'), onClick: () => copyPicture(file.url) },
            picture && { icon: 'image-search', label: t('lightbox.alike'), onClick: () => alike({ url: file.url, name: `${name}.${ext}` }, { leave, search: subject.search }) },
            kind && at !== 'multimedia' && { icon: 'multimedia', label: t('lightbox.inMultimedia'), onClick: () => { leave?.(); showInMultimedia({ id, author }); } },
          ],
        ],
      };
    },
    several: () => {
      const { ids, files, looks = [] } = subject;
      return {
        head: { look: <span className={s.pile}>{looks.slice(0, 3).map((url, i) => <Picture key={i} src={url} className={s.cover} eager />)}</span>, title: t(files ? 'multimedia.selected' : 'sync.selected', { n: ids.length }) },
        groups: [[star(ids)], [{ icon: 'download', label: t('common.download'), onClick: () => download(ids) }]],
      };
    },
    author: () => {
      const known = authors?.find((a) => a.id === subject.author.id), author = { ...known, ...subject.author }, { id, name = subject.name } = author, platform = subject.platform ?? author.platform ?? platforms?.find((p) => p.id === author.platformId);
      /** Everything about them, for a window that shows it. */
      const whole = async (then) => { const all = 'banner' in author ? { ...author, platform } : await libraryActions.findAuthor(id); if (all) then(all); else toast(t('author.notFound'), { tone: 'warn' }); };
      const { url } = author;
      return {
        head: { look: <Avatar src={author.avatar} name={name} size={40} />, title: name, sub: platform?.name, database: author.databaseId },
        groups: [
          opens(paths.author(id)),
          [{ icon: 'multimedia', label: t('multimedia.title'), onClick: go(paths.multimedia({ authorId: id })) }, { icon: 'stats', label: t('stats.title'), onClick: go(paths.stats({ authorId: id })) }],
          [
            platform?.kind !== 'custom' && at !== 'sync' && { icon: 'sync', label: t('bar.sync'), onClick: inWindow('sync', { scope: 'author', authorId: id }) },
            { icon: 'export', label: t('bar.export'), onClick: inWindow('export', { scope: 'author', authorId: id }) },
            { icon: 'edit', label: t('author.editProfile'), onClick: () => whole((all) => inWindow('newAuthor', { author: all })()) },
            url && { icon: 'arrow-up-right', label: t('author.openOn', { platform: platform?.name ?? hostOf(url) }), onClick: () => window.open(url, '_blank', 'noreferrer') },
          ],
          [{ icon: 'trash', label: t('deletion.author'), danger: true, onClick: subject.remove ?? (() => whole((all) => inWindow('delete', { author: all })())) }],
        ],
      };
    },
    platform: () => {
      const { platform: p, databaseId, files } = subject;
      return {
        head: { look: <PlatformMark platform={p} size={36} />, title: p.name, sub: t(p.kind === 'custom' ? 'status.custom' : `status.${p.connection}`) },
        groups: [
          [!here && { icon: 'arrow-right', label: t('menu.onlyPlatform'), onClick: subject.open ?? (() => { leave?.(); showPlatform(p.id); }) }],
          [{ icon: 'user-plus', label: t('home.addAuthor'), onClick: inWindow('newAuthor', { platformId: p.id, databaseId }) }, files && { icon: 'multimedia', label: t('multimedia.title'), onClick: go(paths.multimedia({ platformId: p.id })) }, files && { icon: 'stats', label: t('stats.title'), onClick: go(paths.stats({ platformId: p.id })) }],
          [{ icon: 'edit', label: t('editor.editPlatform'), onClick: inWindow('editPlatform', { platform: p }) }, p.site && { icon: 'arrow-up-right', label: t('menu.website'), onClick: () => window.open(p.site, '_blank', 'noreferrer') }],
          [{ icon: 'trash', label: t('deletion.platform'), danger: true, onClick: inWindow('delete', { platform: p, databaseId }) }],
        ],
      };
    },
    listed: () => ({ head: subject.title ? { look: subject.look ?? <PlatformMark platform={subject.platform} size={36} />, title: subject.title, sub: subject.sub } : null, groups: [] }),
    text: () => {
      const { text } = subject, words = text.replace(/\s+/g, ' ');
      return { head: null, groups: [[
        { icon: 'copy', label: t('common.copy'), keys: shortcut('C'), onClick: () => copy(text, 'common.copied') },
        { icon: 'search', label: t('menu.searchFor', { text: words.length > LONGEST ? `${words.slice(0, LONGEST).trimEnd()}…` : words }), onClick: inWindow('search', { authorId: null, text: words.slice(0, 100) }) },
      ]] };
    },
    link: () => {
      const { href } = subject;
      return { head: { look: <Icon name="globe" size={24} />, title: hostOf(href), sub: href }, groups: [[{ icon: 'new-tab', label: t('menu.newTab'), onClick: () => window.open(href, '_blank', 'noreferrer') }, { icon: 'copy', label: t('menu.copyAddress'), onClick: () => copy(href, 'menu.addressCopied') }]] };
    },
    place: () => ({ head: null, groups: [[...opens(subject.to), copyLink(subject.to)]] }),
    page: () => ({
      head: null,
      groups: [
        [
          history.state?.from != null && { icon: 'arrow-left', label: t('common.back'), onClick: back },
          { icon: 'search', label: t('bar.search'), keys: shortcut('K'), onClick: inWindow('search', { authorId: meta.scope === 'home' ? null : meta.authorId }) },
          currentRoute().name !== 'favorites' && { icon: 'favorites', label: t('favorites.title'), onClick: go(paths.favorites()) },
          { icon: 'dice', label: t('home.random'), onClick: async () => { const post = await libraryActions.randomPost(meta.postId); if (post) go(paths.post(post.id))(); } },
        ],
        [{ icon: theme === 'dark' ? 'sun' : 'moon', label: t(theme === 'dark' ? 'menu.toLight' : 'menu.toDark'), onClick: (from) => switchTheme(theme === 'dark' ? 'light' : 'dark', from) }, { icon: 'settings', label: t('bar.settings'), onClick: inWindow('settings') }],
      ],
    }),
  };
  const { head, groups } = CONTENTS[subject.type]();
  // what only this place offers comes after what it is: for a page that is all there is about it, so there it comes first
  const all = subject.type === 'page' ? [...also, ...groups] : groups.at(-1)?.some((x) => x?.danger) ? [...groups.slice(0, -1), ...also, groups.at(-1)] : [...groups, ...also];
  return { head, groups: all.map((g) => g.filter(Boolean)).filter((g) => g.length) };
}
