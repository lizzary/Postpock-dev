import { useMemo, useRef, useState } from 'react';
import { Attachment, AudioPlayer, Figure, LinkCard, TextBlock, VideoPlayer } from '../../components/content.jsx';
import { ImageViewer } from './ImageViewer.jsx';
import s from '../../components/content.module.css';

/** The body of a post, block by block, in the order of the original. */
export function PostBody({ post }) {
  const images = useMemo(() => post.blocks.filter((b) => b.type === 'image' && b.file), [post.blocks]);
  const [viewer, setViewer] = useState(null);
  const origin = useRef(null);
  let imageIndex = -1;
  return (
    <article className={`${s.text} ${s.body}`} lang={post.lang === 'zh' ? 'zh-CN' : post.lang}>
      {post.blocks.map((b, i) => {
        switch (b.type) {
          case 'image': {
            if (!b.file) return null;
            const k = ++imageIndex;
            return <Figure key={i} block={b} onOpen={(el) => { origin.current = el; setViewer(k); }} />;
          }
          case 'video': return b.file && <VideoPlayer key={i} file={b.file} />;
          case 'audio': return b.file && <AudioPlayer key={i} file={b.file} title={b.title} />;
          case 'file': return b.file && <Attachment key={i} file={b.file} />;
          case 'linkCard': return <LinkCard key={i} block={b} />;
          default: return <TextBlock key={i} block={b} />;
        }
      })}
      <ImageViewer images={images} index={viewer} origin={origin} onIndex={setViewer} onClose={() => setViewer(null)} />
    </article>
  );
}
