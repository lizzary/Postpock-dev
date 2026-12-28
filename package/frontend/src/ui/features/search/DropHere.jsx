import { useT } from '../../../i18n/index.jsx';
import { Icon } from '../../icons/Icon.jsx';
import { Portal } from '../../components/overlay.jsx';
import s from './DropHere.module.css';

/** While a file is held over a page that can be searched with a picture (see usePictureIntake). allowed: is there a model for that */
export function DropHere({ over, allowed }) {
  const t = useT();
  return over && <Portal><div className={s.drop} data-refused={!allowed}><Icon name={allowed ? 'image-search' : 'alert'} size={28} />{t(allowed ? 'search.drop' : 'search.imageNeeds')}</div></Portal>;
}
