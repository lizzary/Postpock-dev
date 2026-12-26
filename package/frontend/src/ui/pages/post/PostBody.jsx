import { mediaKindOf } from '../../../bridge/index.js';
import { Attachment, AudioPlayer, Figure, LinkCard, TextBlock, VideoPlayer } from '../../components/content.jsx';
import s from '../../components/content.module.css';

/** The body of a post, block by block, in the order of the original. onView(file id, { time }): show a file large */
export function PostBody({ post, onView }) {
  return (
    <article className={`${s.text} ${s.body}`} lang={post.lang === 'zh' ? 'zh-CN' : post.lang}>
      {post.blocks.map((b, i) => {
        const { file } = b, view = (at) => onView(file.id, at);
        switch (b.type) {
          case 'image': return file && <Figure key={i} block={b} onOpen={() => view()} />;
          case 'video': return file && <VideoPlayer key={i} file={file} onOpen={view} />;
          case 'audio': return file && <AudioPlayer key={i} file={file} title={b.title} onOpen={view} />;
          case 'file': return file && <Attachment key={i} file={file} onOpen={file.url && mediaKindOf(file.ext) ? () => view() : undefined} />;
          case 'linkCard': return <LinkCard key={i} block={b} />;
          default: return <TextBlock key={i} block={b} />;
        }
      })}
    </article>
  );
}
