import { mcpKey } from '../../../bridge/index.js';
import { useT } from '../../../i18n/index.jsx';
import { Segmented } from '../../components/controls.jsx';

const { PRESETS, presetOf } = mcpKey;
/** Sets of permissions for the common cases. "Custom" is only there while it is none of them. */
export function Presets({ value, onChange, ...look }) {
  const t = useT(), preset = presetOf(value);
  const names = [...Object.keys(PRESETS), ...(preset === 'custom' ? ['custom'] : [])];
  return <Segmented size="sm" value={preset} label={t('mcp.permissions')} onChange={(name) => PRESETS[name] && onChange(PRESETS[name]())} options={names.map((name) => ({ value: name, label: t(`mcp.presets.${name}`) }))} {...look} />;
}
