import { useId } from 'react';
import type { KVCacheOffload } from '../types';
import { FieldLabel } from './ParamTooltips';

interface KVCacheOffloadFieldsProps {
  variant: 'playground' | 'form' | 'compact';
  value?: KVCacheOffload;
  onChange: (value: KVCacheOffload) => void;
  disabled?: boolean;
}

export default function KVCacheOffloadFields({ variant, value, onChange, disabled }: KVCacheOffloadFieldsProps) {
  const id = useId();
  const enabled = value?.enabled ?? false;
  const directory = value?.directory ?? '';
  const wrapper = variant === 'playground' ? 'form-group' : variant === 'compact' ? 'control-field' : 'playground-sweep-param';
  const label = variant === 'form' ? 'playground-sweep-param-toggle' : undefined;
  const field = variant === 'form' ? 'playground-sweep-param-values' : undefined;

  return (
    <>
      <div className={wrapper}>
        <FieldLabel htmlFor={id} className={label} tooltipKey="kvCacheOffload">KV Cache Offload</FieldLabel>
        <select
          id={id}
          className={variant === 'compact' ? 'form-select' : field}
          value={enabled ? 'on' : 'off'}
          disabled={disabled}
          onChange={e => onChange({ enabled: e.target.value === 'on', directory })}
        >
          <option value="off">Off (default)</option>
          <option value="on">On (disk)</option>
        </select>
      </div>
      <div className={wrapper}>
        <FieldLabel htmlFor={`${id}-dir`} className={label} tooltipKey="kvCacheOffloadDirectory">Offload Directory</FieldLabel>
        <input
          id={`${id}-dir`}
          className={variant === 'compact' ? 'form-input' : field}
          type="text"
          disabled={disabled || !enabled}
          value={directory}
          placeholder="<Kronk base>/kv-cache-offload"
          onChange={e => onChange({ enabled, directory: e.target.value })}
        />
      </div>
    </>
  );
}
