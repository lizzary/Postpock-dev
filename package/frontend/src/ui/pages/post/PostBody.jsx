import { mediaKindOf } from '../../../bridge/index.js';
import { about } from '../../lib/about.js';
import { Attachment, AudioPlayer, Figure, LinkCard, TextBlock, VideoPlayer } from '../../components/content.jsx';
import { Star, StarButton } from '../../features/favorites/Star.jsx';
import s from '../../components/content.module.css';

/** The body of a post, block by block, in the order of the original. onView(file id, { time }): show a file large */
export function PostBody({ post, onView }) {
  return (
    <article className={`${s.text} ${s.body}`} lang={post.lang === 'zh' ? 'zh-CN' : post.lang}>
      {post.blocks.map((b, i) => {
        const { file } = b, view = (at) => onView(file.id, at), kind = file && file.url ? mediaKindOf(file.ext) : null;
        const menu = file && about({ type: 'file', at: 'post', file: { ...file, kind, preview: kind === 'image' ? file.url : file.poster ?? file.cover ?? null }, post: { id: post.id, title: post.title }, author: post.author, view: kind ? view : undefined });
        switch (b.type) {
          case 'image': return file && <Figure key={i} block={b} onOpen={() => view()} star={<Star id={file.id} />} menu={menu} />;
          case 'video': return file && <VideoPlayer key={i} file={file} onOpen={view} star={<Star id={file.id} />} menu={menu} />;
          case 'audio': return file && <AudioPlayer key={i} file={file} title={b.title} onOpen={view} star={<StarButton id={file.id} size="sm" />} menu={menu} />;
          case 'file': return file && <Attachment key={i} file={file} onOpen={kind ? () => view() : undefined} star={<StarButton id={file.id} size="sm" />} menu={menu} />;
          case 'linkCard': return <LinkCard key={i} block={b} />;
          default: return <TextBlock key={i} block={b} />;
        }
      })}
    </article>
  );
}
