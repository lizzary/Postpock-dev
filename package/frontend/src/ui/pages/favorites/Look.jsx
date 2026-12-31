import { memo } from 'react';
import { Icon } from '../../icons/Icon.jsx';
import { Picture } from '../../components/media.jsx';
import { MomentFlag } from '../../components/moment.jsx';
import { useFormat } from '../../lib/format.js';
import { FILE_ICON, tintOf } from '../../lib/files.js';
import { kindOfExt } from '../../../bridge/index.js';
import { Face } from '../multimedia/Wall.jsx';
import s from './Look.module.css';

/** How a favorite looks: a whole post is a stamp, what can be seen or heard is itself, and any other file a sheet of paper. cover: the picture on the stamp, for one that goes on to the page of the post · moment: where in it, or in a video of the post, something was found: then that is what it shows */
export const Look = memo(function Look({ item, cover, moment }) {
  if (item.type === 'post') return <span className={s.stamp}><span className={s.paper}>{moment?.frame ? <Picture src={moment.frame} className={s.cover} /> : cover ?? <Picture src={item.cover?.url} className={s.cover} />}</span>{moment ? <span className={s.moment}><MomentFlag at={moment.at} /></span> : <Counts counts={item.counts} />}</span>;
  return item.kind ? <Face item={item} crop moment={moment} /> : <Sheet item={item} />;
});

/** What there is in a post. */
function Counts({ counts: { images, videos, audio, files } }) {
  const what = [['image', images], ['video', videos], ['audio', audio], ['file', files]].filter(([, n]) => n > 0);
  return what.length > 0 && <span className={`${s.counts} num`}>{what.map(([icon, n]) => <span key={icon}><Icon name={icon} size={12} />{n}</span>)}</span>;
}

/** A file there is nothing to be seen of: its type, on a sheet in the colour of its kind. */
function Sheet({ item }) {
  const fmt = useFormat();
  return (
    <span className={`${s.sheet} typed`} style={{ '--tint': tintOf(item.ext) }}>
      <Icon name={FILE_ICON[kindOfExt(item.ext)]} size={24} />
      <b>{item.ext}</b>
      <small className="num">{fmt.bytes(item.size)}</small>
    </span>
  );
}
