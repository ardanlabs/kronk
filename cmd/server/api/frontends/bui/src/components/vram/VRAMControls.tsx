import { useState, useEffect, useRef } from 'react';
import { CONTEXT_WINDOW_OPTIONS, BYTES_PER_ELEMENT_OPTIONS, SLOT_OPTIONS } from './constants';
import { FieldLabel, ParamTooltip } from '../ParamTooltips';
import { formatBytes } from '../../lib/format';
import type { ContextInfo } from '../../lib/context';
import type { KVCacheMode, KVCacheOffload } from '../../types';
import KVCacheOffloadFields from '../KVCacheOffloadFields';
import { formatContextHint } from '../../lib/context';

type OffloadStrategy = 'layer' | 'expert';

// ── GPU Layers slider (Layer Offloading) ───────────────────────────────────

function GpuLayersSlider({
  blockCount,
  gpuLayers,
  onGpuLayersChange,
  variant = 'form',
}: {
  blockCount: number;
  gpuLayers?: number;
  onGpuLayersChange?: (v: number) => void;
  variant?: 'form' | 'compact';
}) {
  const totalLayers = blockCount + 1;
  const layers = gpuLayers ?? totalLayers;
  const cpuBlocks = totalLayers - layers;

  const label = variant === 'compact'
    ? `Layers on GPU (${layers}/${totalLayers})`
    : `Layers on GPU (${layers} of ${totalLayers})`;

  const hint = layers === 0
    ? 'All layers on CPU (slowest, saves most VRAM)'
    : layers >= totalLayers
      ? 'All layers on GPU (fastest)'
      : `Output and ${layers - 1} transformer blocks on GPU, ${cpuBlocks} block${cpuBlocks === 1 ? '' : 's'} on CPU`;

  if (variant === 'compact') {
    return (
      <div className="control-field" style={{ width: '100%' }}>
        <FieldLabel htmlFor="vram-compact-gpuLayers" tooltipKey="gpuLayers">
          {label}
        </FieldLabel>
        <input
          id="vram-compact-gpuLayers"
          type="range"
          min={0}
          max={totalLayers}
          value={layers}
          onChange={(e) => onGpuLayersChange?.(Number(e.target.value))}
          className="form-range"
        />
        <div style={{ fontSize: '11px', color: 'var(--color-gray-500)', marginTop: 2 }}>{hint}</div>
      </div>
    );
  }

  return (
    <div className="playground-sweep-param" style={{ width: '100%' }}>
      <FieldLabel className="playground-sweep-param-toggle" htmlFor="vram-gpuLayers" tooltipKey="gpuLayers">
        {label}
      </FieldLabel>
      <input
        id="vram-gpuLayers"
        type="range"
        min={0}
        max={totalLayers}
        value={layers}
        onChange={(e) => onGpuLayersChange?.(Number(e.target.value))}
        style={{ width: '100%', marginTop: 6 }}
      />
      <div style={{ fontSize: '11px', color: 'var(--color-gray-500)', marginTop: 2 }}>{hint}</div>
    </div>
  );
}

// ── Expert Layers slider (Expert Offloading, MoE only) ─────────────────────

function ExpertLayersSlider({
  blockCount,
  expertLayersOnGPU,
  onExpertLayersOnGPUChange,
  variant = 'form',
}: {
  blockCount: number;
  expertLayersOnGPU?: number;
  onExpertLayersOnGPUChange?: (v: number) => void;
  variant?: 'form' | 'compact';
}) {
  // Clamp the slider's displayed value to blockCount so the "all on GPU"
  // sentinel (math.MaxInt32) used as the initial state still renders as
  // a real slider position. The server already treats any value greater
  // than or equal to blockCount as "all on GPU".
  const layers = Math.min(expertLayersOnGPU ?? blockCount, blockCount);

  const label = variant === 'compact'
    ? `Experts on GPU (${layers}/${blockCount} layers)`
    : `Experts on GPU (${layers} of ${blockCount} layers)`;

  const hint = layers === 0
    ? 'All expert weights on CPU (always-active weights remain on GPU)'
    : layers >= blockCount
      ? 'All expert weights on GPU'
      : `Expert weights from top ${layers} layers on GPU, rest on CPU — always-active weights remain on GPU`;

  if (variant === 'compact') {
    return (
      <div className="control-field" style={{ width: '100%' }}>
        <FieldLabel htmlFor="vram-compact-expertLayers" tooltipKey="expertLayersOnGPU">
          {label}
        </FieldLabel>
        <input
          id="vram-compact-expertLayers"
          type="range"
          min={0}
          max={blockCount}
          value={layers}
          onChange={(e) => onExpertLayersOnGPUChange?.(Number(e.target.value))}
          className="form-range"
        />
        <div style={{ fontSize: '11px', color: 'var(--color-gray-500)', marginTop: 2 }}>{hint}</div>
      </div>
    );
  }

  return (
    <div className="playground-sweep-param" style={{ width: '100%' }}>
      <FieldLabel className="playground-sweep-param-toggle" htmlFor="vram-expertLayers" tooltipKey="expertLayersOnGPU">
        {label}
      </FieldLabel>
      <input
        id="vram-expertLayers"
        type="range"
        min={0}
        max={blockCount}
        value={layers}
        onChange={(e) => onExpertLayersOnGPUChange?.(Number(e.target.value))}
        style={{ width: '100%', marginTop: 6 }}
      />
      <div style={{ fontSize: '11px', color: 'var(--color-gray-500)', marginTop: 2 }}>{hint}</div>
    </div>
  );
}

// ── Offload Strategy selector (MoE only) ───────────────────────────────────

function OffloadStrategySelector({
  strategy,
  onStrategyChange,
  variant = 'form',
  disableExpert = false,
}: {
  strategy: OffloadStrategy;
  onStrategyChange: (s: OffloadStrategy) => void;
  variant?: 'form' | 'compact';
  disableExpert?: boolean;
}) {
  const btnStyle = (active: boolean, disabled = false): React.CSSProperties => ({
    flex: 1,
    padding: '8px 16px',
    fontSize: '13px',
    fontWeight: 500,
    border: active ? '1px solid var(--color-primary)' : '1px solid var(--color-gray-300)',
    background: active ? 'var(--color-primary)' : 'var(--color-gray-100)',
    color: active ? '#fff' : 'var(--color-text)',
    cursor: disabled ? 'not-allowed' : 'pointer',
    opacity: disabled ? 0.4 : 1,
    transition: 'background 0.15s, color 0.15s, border-color 0.15s',
  });

  const description = strategy === 'layer'
    ? 'Move entire layers to CPU. Every token pays a penalty for each CPU layer.'
    : 'Keep always-active weights on GPU, move only expert weights to CPU. Less painful.';

  const wrapperClass = variant === 'compact' ? 'control-field' : 'playground-sweep-param';
  const labelClass = variant === 'compact' ? undefined : 'playground-sweep-param-toggle';

  return (
    <div className={wrapperClass} style={{ width: '100%' }}>
      <label className={labelClass}>
        Offload Strategy<ParamTooltip text="MoE models support two offloading strategies. Layer Offloading moves entire layers to CPU. Expert Offloading keeps the always-active weights on GPU and only moves expert weights to CPU." />
      </label>
      <div style={{ display: 'flex', marginTop: 4 }}>
        <button
          type="button"
          style={{ ...btnStyle(strategy === 'layer'), borderRadius: '4px 0 0 4px' }}
          onClick={() => onStrategyChange('layer')}
        >
          Layer Offloading
        </button>
        <button
          type="button"
          style={{ ...btnStyle(strategy === 'expert', disableExpert), borderRadius: '0 4px 4px 0', borderLeft: 'none' }}
          onClick={() => !disableExpert && onStrategyChange('expert')}
          disabled={disableExpert}
        >
          Expert Offloading{disableExpert ? ' (MoE only)' : ''}
        </button>
      </div>
      <div style={{ fontSize: '11px', color: 'var(--color-gray-500)', marginTop: 4 }}>
        {description}
      </div>
    </div>
  );
}

const GPU_COUNT_FALLBACK = [1, 2, 4, 8];

function gpuCountOptions(maxDeviceCount?: number): number[] {
  if (maxDeviceCount != null && maxDeviceCount > 0) {
    return Array.from({ length: maxDeviceCount }, (_, i) => i + 1);
  }
  return GPU_COUNT_FALLBACK;
}

interface VRAMControlsProps {
  kvCacheMode: KVCacheMode;
  onKVCacheModeChange: (v: KVCacheMode) => void;
  kvCacheOffload?: KVCacheOffload;
  onKVCacheOffloadChange: (v: KVCacheOffload) => void;
  contextWindow: number;
  onContextWindowChange: (v: number) => void;
  bytesPerElement: number;
  onBytesPerElementChange: (v: number) => void;
  slots: number;
  onSlotsChange: (v: number) => void;
  variant?: 'form' | 'compact';
  maxDeviceCount?: number;
  isMoE?: boolean;
  blockCount?: number;
  gpuLayers?: number;
  onGpuLayersChange?: (v: number) => void;
  expertLayersOnGPU?: number;
  onExpertLayersOnGPUChange?: (v: number) => void;
  moeCacheSize?: number;
  onMoECacheSizeChange?: (v: number) => void;
  moeCacheCPUShare?: number;
  onMoECacheCPUShareChange?: (v: number) => void;
  kvCacheOnCPU?: boolean;
  onKvCacheOnCPUChange?: (v: boolean) => void;
  hasSWA?: boolean;
  swaFull?: boolean;
  onSwaFullChange?: (v: boolean) => void;
  deviceCount?: number;
  onDeviceCountChange?: (v: number) => void;
  tensorSplit?: string;
  onTensorSplitChange?: (v: string) => void;
  contextInfo?: ContextInfo | null;
  modelSizeBytes?: number;
  modelWeightsCPU?: number;
  kvCpuBytes?: number;
  totalSystemRamEst?: number;
  systemRAMBytes?: number;
  showHardwareOverrides?: boolean;
  gpuMemoryOverrideGB?: string;
  onGpuMemoryOverrideGBChange?: (v: string) => void;
  gpuMemoryOverrideInvalid?: boolean;
  systemMemoryOverrideGB?: string;
  onSystemMemoryOverrideGBChange?: (v: string) => void;
  systemMemoryOverrideInvalid?: boolean;
  deviceCountOverride?: number | null;
  onDeviceCountOverrideChange?: (v: number | null) => void;
  detectedGpuTotalBytes?: number;
  detectedSystemRAMBytes?: number;
  detectedDeviceCount?: number;
  canAutoFit?: boolean;
  autoFitDisabled?: boolean;
  autoFitting?: boolean;
  autoFitError?: string | null;
  onAutoFit?: () => void;
}

export default function VRAMControls({
  kvCacheMode, onKVCacheModeChange,
  kvCacheOffload, onKVCacheOffloadChange,
  contextWindow, onContextWindowChange,
  bytesPerElement, onBytesPerElementChange,
  slots, onSlotsChange,
  variant = 'form',
  maxDeviceCount,
  isMoE, blockCount,
  gpuLayers, onGpuLayersChange,
  expertLayersOnGPU, onExpertLayersOnGPUChange,
  moeCacheSize, onMoECacheSizeChange,
  moeCacheCPUShare, onMoECacheCPUShareChange,
  kvCacheOnCPU, onKvCacheOnCPUChange,
  hasSWA, swaFull, onSwaFullChange,
  deviceCount, onDeviceCountChange,
  tensorSplit, onTensorSplitChange,
  contextInfo,
  modelSizeBytes, modelWeightsCPU, kvCpuBytes, totalSystemRamEst, systemRAMBytes,
  showHardwareOverrides,
  gpuMemoryOverrideGB, onGpuMemoryOverrideGBChange, gpuMemoryOverrideInvalid,
  systemMemoryOverrideGB, onSystemMemoryOverrideGBChange, systemMemoryOverrideInvalid,
  deviceCountOverride, onDeviceCountOverrideChange,
  detectedGpuTotalBytes, detectedSystemRAMBytes, detectedDeviceCount,
  canAutoFit, autoFitDisabled, autoFitting, autoFitError, onAutoFit,
}: VRAMControlsProps) {
  const layoutControl = (
    <div className={variant === 'compact' ? 'control-field' : 'playground-sweep-param'}>
      <FieldLabel htmlFor={`vram-${variant}-kv-cache-mode`} tooltipKey="kvCacheMode"
        className={variant === 'compact' ? undefined : 'playground-sweep-param-toggle'}>KV Cache Layout</FieldLabel>
      <select
        id={`vram-${variant}-kv-cache-mode`}
        value={kvCacheMode}
        onChange={(e) => onKVCacheModeChange(e.target.value as KVCacheMode)}
        className={variant === 'compact' ? 'form-select' : 'playground-sweep-param-values'}
      >
        <option value="partitioned">Partitioned (default)</option>
        <option value="shared">Shared</option>
      </select>
    </div>
  );
  const [compactAdvancedOpen, setCompactAdvancedOpen] = useState(false);
  const [offloadStrategy, setOffloadStrategy] = useState<OffloadStrategy>('layer');

  // Reset offload strategy when block count changes (new model loaded).
  const prevBlockCountRef = useRef(blockCount);
  useEffect(() => {
    if (blockCount !== prevBlockCountRef.current) {
      prevBlockCountRef.current = blockCount;
      setOffloadStrategy('layer');
      return;
    }
    if (blockCount == null || blockCount <= 0 || !isMoE) return;
    if ((gpuLayers ?? blockCount + 1) >= blockCount + 1 && (expertLayersOnGPU ?? blockCount) < blockCount) {
      setOffloadStrategy('expert');
    } else if ((gpuLayers ?? blockCount + 1) < blockCount + 1 && expertLayersOnGPU === Math.max(0, (gpuLayers ?? blockCount + 1) - 1)) {
      setOffloadStrategy('layer');
    }
  }, [blockCount, isMoE, gpuLayers, expertLayersOnGPU]);

  // When strategy changes, sync the hidden values so the calculation is correct.
  const handleStrategyChange = (s: OffloadStrategy) => {
    setOffloadStrategy(s);
    if (blockCount == null || blockCount <= 0) return;
    if (s === 'layer') {
      // Layer offloading: expert layers follow GPU layers.
      onExpertLayersOnGPUChange?.(Math.max(0, (gpuLayers ?? blockCount + 1) - 1));
    } else {
      // Expert offloading: all layers stay on GPU, keep current expert layers.
      onGpuLayersChange?.(blockCount + 1);
    }
  };

  // For layer offloading, keep expert layers synced with GPU layers.
  const handleLayerOffloadGpuChange = (v: number) => {
    onGpuLayersChange?.(v);
    onExpertLayersOnGPUChange?.(Math.max(0, v - 1));
  };

  const moeCacheCPUShareControl = isMoE && (
    <div className={variant === 'compact' ? 'control-field' : 'playground-sweep-param'}>
      <FieldLabel htmlFor={`vram-${variant}-moe-cache-cpu-share`} tooltipKey="moeCacheCPUShare">MoE Cache CPU Share (0–1)</FieldLabel>
      <input
        id={`vram-${variant}-moe-cache-cpu-share`}
        type="number"
        min="0"
        max="1"
        step="any"
        value={moeCacheCPUShare ?? 0}
        onChange={(e) => {
          const value = e.target.valueAsNumber;
          if (Number.isFinite(value) && value >= 0 && value <= 1) onMoECacheCPUShareChange?.(value);
        }}
        className={variant === 'compact' ? 'form-input' : 'playground-sweep-param-values'}
      />
    </div>
  );

  const moeCacheControl = isMoE && (
    <div className={variant === 'compact' ? 'control-field' : 'playground-sweep-param'}>
      <FieldLabel htmlFor={`vram-${variant}-moe-cache`} tooltipKey="moeCacheSize">MoE Expert Cache (GiB)</FieldLabel>
      <input
        id={`vram-${variant}-moe-cache`}
        type="number"
        min="0"
        step="0.5"
        value={(moeCacheSize ?? 0) / (1024 ** 3)}
        onChange={(e) => onMoECacheSizeChange?.(Math.round(Math.max(0, Number(e.target.value)) * (1024 ** 3)))}
        className={variant === 'compact' ? 'form-input' : 'playground-sweep-param-values'}
      />
    </div>
  );

  if (variant === 'compact') {
    return (
      <div>
        <div className="controls-row">
          <div className="control-field">
            <FieldLabel htmlFor="vram-compact-ctx" tooltipKey="contextWindow" after={
              contextInfo && contextInfo.hasRoPE ? (
                <span style={{ fontSize: '11px', fontWeight: 400, color: 'var(--color-gray-500)', display: 'block', textTransform: 'none', letterSpacing: 'normal' }}>
                  {formatContextHint(contextInfo)}
                </span>
              ) : undefined
            }>
              Context Window
            </FieldLabel>
            <select
              id="vram-compact-ctx"
              value={contextWindow}
              onChange={(e) => onContextWindowChange(Number(e.target.value))}
              className="form-select"
            >
              {CONTEXT_WINDOW_OPTIONS.filter(opt => !contextInfo || opt.value <= contextInfo.max).map((opt) => (
                <option key={opt.value} value={opt.value}>
                  {opt.label} ({opt.value.toLocaleString()} tokens)
                </option>
              ))}
            </select>
          </div>
          <div className="control-field">
            <FieldLabel htmlFor="vram-compact-bpe" tooltipKey="cacheType">Cache Type</FieldLabel>
            <select
              id="vram-compact-bpe"
              value={bytesPerElement}
              onChange={(e) => onBytesPerElementChange(Number(e.target.value))}
              className="form-select"
            >
              {BYTES_PER_ELEMENT_OPTIONS.map((opt) => (
                <option key={opt.value} value={opt.value}>
                  {opt.label}
                </option>
              ))}
            </select>
          </div>
          <div className="control-field">
            <FieldLabel htmlFor="vram-compact-slots" tooltipKey="nSeqMax">Slots</FieldLabel>
            <select
              id="vram-compact-slots"
              value={slots}
              onChange={(e) => onSlotsChange(Number(e.target.value))}
              className="form-select"
            >
              {SLOT_OPTIONS.map((s) => (
                <option key={s} value={s}>{s}</option>
              ))}
            </select>
          </div>
          {moeCacheControl}
          {moeCacheCPUShareControl}
          {layoutControl}
          <KVCacheOffloadFields variant={variant} value={kvCacheOffload} onChange={onKVCacheOffloadChange} />
          <CompactAdvancedToggle
            open={compactAdvancedOpen}
            onToggle={() => setCompactAdvancedOpen(!compactAdvancedOpen)}
          />
        </div>
        {blockCount != null && blockCount > 0 && (
          <div style={{ marginTop: '8px' }}>
            <OffloadStrategySelector
              strategy={offloadStrategy}
              onStrategyChange={handleStrategyChange}
              variant="compact"
              disableExpert={!isMoE}
            />
            <div style={{ marginTop: '8px' }}>
              {offloadStrategy === 'layer' || !isMoE ? (
                <GpuLayersSlider
                  blockCount={blockCount}
                  gpuLayers={gpuLayers}
                  onGpuLayersChange={isMoE ? handleLayerOffloadGpuChange : onGpuLayersChange}
                  variant="compact"
                />
              ) : (
                <ExpertLayersSlider
                  blockCount={blockCount}
                  expertLayersOnGPU={expertLayersOnGPU}
                  onExpertLayersOnGPUChange={onExpertLayersOnGPUChange}
                  variant="compact"
                />
              )}
            </div>
          </div>
        )}
        {canAutoFit && (
          <div style={{ marginTop: '8px', display: 'flex', alignItems: 'center', gap: '6px' }}>
            <button type="button" className="btn btn-secondary" onClick={onAutoFit} disabled={autoFitting || autoFitDisabled}>
              {autoFitting ? 'Finding Fit…' : 'Auto Fit'}
            </button>
            <ParamTooltip tooltipKey="autoFit" />
          </div>
        )}
        {autoFitError && (
          <div className="status-line error" style={{ marginTop: '8px' }}>{autoFitError}</div>
        )}
        {compactAdvancedOpen && (
          <CompactAdvancedContent
            kvCacheOnCPU={kvCacheOnCPU}
            onKvCacheOnCPUChange={onKvCacheOnCPUChange}
            hasSWA={hasSWA}
            swaFull={swaFull}
            onSwaFullChange={onSwaFullChange}
            maxDeviceCount={maxDeviceCount}
            deviceCount={deviceCount}
            onDeviceCountChange={onDeviceCountChange}
            tensorSplit={tensorSplit}
            onTensorSplitChange={onTensorSplitChange}
          />
        )}
      </div>
    );
  }

  return (
    <div className="playground-sweep-params">
      {layoutControl}
      <KVCacheOffloadFields variant={variant} value={kvCacheOffload} onChange={onKVCacheOffloadChange} />
      <div className="playground-sweep-param">
        <FieldLabel className="playground-sweep-param-toggle" htmlFor="vram-contextWindow" tooltipKey="contextWindow">Context Window</FieldLabel>
        <select
          id="vram-contextWindow"
          value={contextWindow}
          onChange={(e) => onContextWindowChange(Number(e.target.value))}
          className="playground-sweep-param-values"
        >
          {CONTEXT_WINDOW_OPTIONS.filter(opt => !contextInfo || opt.value <= contextInfo.max).map((opt) => (
            <option key={opt.value} value={opt.value}>
              {opt.label} ({opt.value.toLocaleString()} tokens)
            </option>
          ))}
        </select>
        {contextInfo && contextInfo.hasRoPE && (
          <div style={{ fontSize: '11px', color: 'var(--color-gray-500)', marginTop: 2 }}>
            {formatContextHint(contextInfo)}
          </div>
        )}
      </div>

      <div className="playground-sweep-param">
        <FieldLabel className="playground-sweep-param-toggle" htmlFor="vram-bytesPerElement" tooltipKey="cacheType">Cache Type</FieldLabel>
        <select
          id="vram-bytesPerElement"
          value={bytesPerElement}
          onChange={(e) => onBytesPerElementChange(Number(e.target.value))}
          className="playground-sweep-param-values"
        >
          {BYTES_PER_ELEMENT_OPTIONS.map((opt) => (
            <option key={opt.value} value={opt.value}>
              {opt.label}
            </option>
          ))}
        </select>
      </div>

      <div className="playground-sweep-param">
        <FieldLabel className="playground-sweep-param-toggle" htmlFor="vram-slots" tooltipKey="nSeqMax">Slots</FieldLabel>
        <select
          id="vram-slots"
          value={slots}
          onChange={(e) => onSlotsChange(Number(e.target.value))}
          className="playground-sweep-param-values"
        >
          {SLOT_OPTIONS.map((s) => (
            <option key={s} value={s}>{s}</option>
          ))}
        </select>
      </div>

      {moeCacheControl}
      {moeCacheCPUShareControl}

      {showHardwareOverrides && (
        <div style={{ gridColumn: '1 / -1', borderTop: '1px solid var(--color-gray-200)', paddingTop: '16px', marginTop: '8px' }}>
          <h4 style={{ margin: '0 0 12px 0', fontSize: '14px', fontWeight: 600 }}>Hardware Configuration</h4>
          <div className="playground-sweep-params" style={{ margin: 0 }}>
            <div className="playground-sweep-param">
              <FieldLabel className="playground-sweep-param-toggle" htmlFor="vram-gpuCountOverride" tooltipKey="gpuCount">
                GPU Count
              </FieldLabel>
              <select
                id="vram-gpuCountOverride"
                value={deviceCountOverride ?? ''}
                onChange={(e) => {
                  const val = e.target.value;
                  onDeviceCountOverrideChange?.(val === '' ? null : Number(val));
                }}
                className="playground-sweep-param-values"
              >
                <option value="">Auto-detect{detectedDeviceCount != null ? ` (${detectedDeviceCount} GPU${detectedDeviceCount > 1 ? 's' : ''})` : ''}</option>
                {GPU_COUNT_FALLBACK.map(n => (
                  <option key={n} value={n}>{n} GPU{n > 1 ? 's' : ''}</option>
                ))}
              </select>
            </div>

            <div className="playground-sweep-param">
              <label className="playground-sweep-param-toggle" htmlFor="vram-gpuMemOverride">
                Total GPU Memory (GiB)<ParamTooltip text="Total GPU memory across all selected GPUs. Leave empty to auto-detect from this server." />
              </label>
              <input
                id="vram-gpuMemOverride"
                type="text"
                value={gpuMemoryOverrideGB ?? ''}
                onChange={(e) => onGpuMemoryOverrideGBChange?.(e.target.value)}
                className="playground-sweep-param-values"
                placeholder={detectedGpuTotalBytes ? `Auto-detect (${(detectedGpuTotalBytes / (1024 * 1024 * 1024)).toFixed(1)} GiB)` : 'e.g. 24'}
                style={gpuMemoryOverrideInvalid ? { borderColor: 'var(--color-error, #ef5350)' } : undefined}
              />
              {gpuMemoryOverrideInvalid && (
                <div style={{ fontSize: '11px', color: 'var(--color-error, #ef5350)', marginTop: 2 }}>Enter a positive number in GiB</div>
              )}
              <div style={{ fontSize: '11px', color: 'var(--color-gray-500)', marginTop: 2 }}>
                Total across all GPUs — assumes even per-GPU capacity
              </div>
            </div>

            <div className="playground-sweep-param">
              <label className="playground-sweep-param-toggle" htmlFor="vram-sysMemOverride">
                System Memory (GiB)<ParamTooltip text="Total system RAM. Used to check CPU offload feasibility. Leave empty to auto-detect from this server." />
              </label>
              <input
                id="vram-sysMemOverride"
                type="text"
                value={systemMemoryOverrideGB ?? ''}
                onChange={(e) => onSystemMemoryOverrideGBChange?.(e.target.value)}
                className="playground-sweep-param-values"
                placeholder={detectedSystemRAMBytes ? `Auto-detect (${(detectedSystemRAMBytes / (1024 * 1024 * 1024)).toFixed(1)} GiB)` : 'e.g. 64'}
                style={systemMemoryOverrideInvalid ? { borderColor: 'var(--color-error, #ef5350)' } : undefined}
              />
              {systemMemoryOverrideInvalid && (
                <div style={{ fontSize: '11px', color: 'var(--color-error, #ef5350)', marginTop: 2 }}>Enter a positive number in GiB</div>
              )}
            </div>
          </div>
        </div>
      )}

      <div className="playground-sweep-param">
        <FieldLabel className="playground-sweep-param-toggle" htmlFor="vram-kvCpu" tooltipKey="kvCacheOnCPU" style={{ display: 'flex', alignItems: 'center', gap: '6px' }}>
          <input
            id="vram-kvCpu"
            type="checkbox"
            checked={kvCacheOnCPU ?? false}
            onChange={(e) => onKvCacheOnCPUChange?.(e.target.checked)}
          />
          KV Cache on CPU
        </FieldLabel>
      </div>

      <div className="playground-sweep-param">
        <FieldLabel className="playground-sweep-param-toggle" htmlFor="vram-swaFull" tooltipKey="swaFull" style={{ display: 'flex', alignItems: 'center', gap: '6px' }}>
          <input
            id="vram-swaFull"
            type="checkbox"
            checked={swaFull ?? true}
            onChange={(e) => onSwaFullChange?.(e.target.checked)}
            disabled={!hasSWA}
          />
          Full SWA Cache
        </FieldLabel>
        <div style={{ fontSize: '11px', color: 'var(--color-gray-500)', marginTop: 2 }}>
          {hasSWA ? (swaFull ? 'Full-context cache for SWA layers' : 'Compact model-defined sliding-window cache') : 'No sliding-window layers detected'}
        </div>
      </div>

      {!showHardwareOverrides && (
      <div className="playground-sweep-param">
        <FieldLabel className="playground-sweep-param-toggle" htmlFor="vram-deviceCount" tooltipKey="gpuCount">GPU Count</FieldLabel>
        <select
          id="vram-deviceCount"
          value={deviceCount ?? 1}
          onChange={(e) => onDeviceCountChange?.(Number(e.target.value))}
          className="playground-sweep-param-values"
        >
          {gpuCountOptions(maxDeviceCount).map(n => (
            <option key={n} value={n}>{n} GPU{n > 1 ? 's' : ''}</option>
          ))}
        </select>
      </div>
      )}

      {(deviceCount ?? 1) > 1 && (
        <div className="playground-sweep-param">
          <FieldLabel className="playground-sweep-param-toggle" htmlFor="vram-tensorSplit" tooltipKey="tensorSplit">
            Tensor Split (proportions, e.g. 0.6,0.4)
          </FieldLabel>
          <input
            id="vram-tensorSplit"
            type="text"
            value={tensorSplit ?? ''}
            onChange={(e) => onTensorSplitChange?.(e.target.value)}
            className="playground-sweep-param-values"
            placeholder="empty = equal split"
          />
          <div style={{ fontSize: '11px', color: 'var(--color-gray-500)', marginTop: 2 }}>
            Leave empty for equal distribution across GPUs
          </div>
        </div>
      )}

      {blockCount != null && blockCount > 0 && (
        <div style={{ gridColumn: '1 / -1' }}>
          <OffloadStrategySelector
            strategy={offloadStrategy}
            onStrategyChange={handleStrategyChange}
            variant="form"
            disableExpert={!isMoE}
          />
        </div>
      )}

      {blockCount != null && blockCount > 0 && (
        <div style={{ gridColumn: '1 / -1' }}>
          {offloadStrategy === 'layer' || !isMoE ? (
            <GpuLayersSlider
              blockCount={blockCount}
              gpuLayers={gpuLayers}
              onGpuLayersChange={isMoE ? handleLayerOffloadGpuChange : onGpuLayersChange}
              variant="form"
            />
          ) : (
            <ExpertLayersSlider
              blockCount={blockCount}
              expertLayersOnGPU={expertLayersOnGPU}
              onExpertLayersOnGPUChange={onExpertLayersOnGPUChange}
              variant="form"
            />
          )}
        </div>
      )}

      {canAutoFit && (
        <div style={{ gridColumn: '1 / -1', display: 'flex', alignItems: 'center', gap: '6px' }}>
          <button type="button" className="btn btn-secondary" onClick={onAutoFit} disabled={autoFitting || autoFitDisabled}>
            {autoFitting ? 'Finding Fit…' : 'Auto Fit'}
          </button>
          <ParamTooltip tooltipKey="autoFit" />
        </div>
      )}

      {autoFitError && (
        <div className="status-line error" style={{ gridColumn: '1 / -1' }}>{autoFitError}</div>
      )}

      {modelSizeBytes != null && modelSizeBytes > 0 && (
        <CpuOffloadBar
          modelSizeBytes={modelSizeBytes}
          modelWeightsCPU={modelWeightsCPU ?? 0}
          kvCpuBytes={kvCpuBytes ?? 0}
          totalSystemRamEst={totalSystemRamEst ?? 0}
          systemRAMBytes={systemRAMBytes}
        />
      )}

    </div>
  );
}
interface AdvancedSectionProps {
  kvCacheOnCPU?: boolean;
  onKvCacheOnCPUChange?: (v: boolean) => void;
  hasSWA?: boolean;
  swaFull?: boolean;
  onSwaFullChange?: (v: boolean) => void;
  maxDeviceCount?: number;
  deviceCount?: number;
  onDeviceCountChange?: (v: number) => void;
  tensorSplit?: string;
  onTensorSplitChange?: (v: string) => void;
}

function CompactAdvancedToggle({ open, onToggle }: { open: boolean; onToggle: () => void }) {
  return (
    <div style={{ display: 'flex', alignItems: 'flex-end', flexShrink: 0, paddingBottom: '8px' }}>
      <button
        type="button"
        onClick={onToggle}
        style={{
          background: 'none',
          border: 'none',
          padding: 0,
          cursor: 'pointer',
          fontSize: '13px',
          color: 'var(--color-text-secondary)',
          display: 'flex',
          alignItems: 'center',
          gap: '4px',
          whiteSpace: 'nowrap',
        }}
      >
        <span style={{ display: 'inline-block', transition: 'transform 0.2s', transform: open ? 'rotate(90deg)' : 'rotate(0deg)' }}>▶</span>
        Advanced
      </button>
    </div>
  );
}

function CompactAdvancedContent({
  kvCacheOnCPU, onKvCacheOnCPUChange,
  hasSWA, swaFull, onSwaFullChange,
  maxDeviceCount, deviceCount, onDeviceCountChange,
  tensorSplit, onTensorSplitChange,
}: AdvancedSectionProps) {
  return (
    <div style={{ marginTop: '8px', display: 'flex', flexWrap: 'wrap', gap: '12px' }}>
      <div className="control-field">
        <FieldLabel htmlFor="vram-compact-kvCpu" tooltipKey="kvCacheOnCPU" style={{ display: 'flex', alignItems: 'center', gap: '6px' }}>
          <input
            id="vram-compact-kvCpu"
            type="checkbox"
            checked={kvCacheOnCPU ?? false}
            onChange={(e) => onKvCacheOnCPUChange?.(e.target.checked)}
          />
          KV Cache on CPU
        </FieldLabel>
      </div>
      <div className="control-field">
        <FieldLabel htmlFor="vram-compact-swaFull" tooltipKey="swaFull" style={{ display: 'flex', alignItems: 'center', gap: '6px' }}>
          <input
            id="vram-compact-swaFull"
            type="checkbox"
            checked={swaFull ?? true}
            onChange={(e) => onSwaFullChange?.(e.target.checked)}
            disabled={!hasSWA}
          />
          Full SWA Cache
        </FieldLabel>
        <div style={{ fontSize: '11px', color: 'var(--color-gray-500)', marginTop: 2 }}>
          {hasSWA ? (swaFull ? 'Full context' : 'Compact window') : 'No SWA layers'}
        </div>
      </div>
      <div className="control-field">
        <FieldLabel htmlFor="vram-compact-deviceCount" tooltipKey="gpuCount">GPU Count</FieldLabel>
        <select
          id="vram-compact-deviceCount"
          value={deviceCount ?? 1}
          onChange={(e) => onDeviceCountChange?.(Number(e.target.value))}
          className="form-select"
        >
          {gpuCountOptions(maxDeviceCount).map(n => (
            <option key={n} value={n}>{n} GPU{n > 1 ? 's' : ''}</option>
          ))}
        </select>
      </div>
      {(deviceCount ?? 1) > 1 && (
        <div className="control-field">
          <FieldLabel htmlFor="vram-compact-tensorSplit" tooltipKey="tensorSplit">Tensor Split</FieldLabel>
          <input
            id="vram-compact-tensorSplit"
            type="text"
            value={tensorSplit ?? ''}
            onChange={(e) => onTensorSplitChange?.(e.target.value)}
            className="form-input"
            placeholder="e.g. 0.6,0.4"
          />
        </div>
      )}
    </div>
  );
}

function CpuOffloadBar({
  modelSizeBytes,
  modelWeightsCPU,
  kvCpuBytes,
  totalSystemRamEst,
  systemRAMBytes,
}: {
  modelSizeBytes: number;
  modelWeightsCPU: number;
  kvCpuBytes: number;
  totalSystemRamEst: number;
  systemRAMBytes?: number;
}) {
  const systemRamUsed = totalSystemRamEst;
  const offloadPct = modelSizeBytes > 0 ? (modelWeightsCPU / modelSizeBytes) * 100 : 0;
  const pctLabel = `${Math.round(offloadPct)}% offloaded`;
  const barMax = Math.max(1, modelSizeBytes);

  return (
    <div style={{ gridColumn: '1 / -1', marginTop: '4px', marginBottom: '4px' }}>
      <h4 className="vram-breakdown-title">
        Model Weights on CPU
        {systemRamUsed <= 0 && <span style={{ fontWeight: 400, opacity: 0.7 }}> — Everything on GPU</span>}
      </h4>
      <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: '0.85em', marginBottom: '2px' }}>
        <span>
          {modelWeightsCPU > 0
            ? `${pctLabel} — ${formatBytes(modelWeightsCPU)} on CPU`
            : pctLabel}
        </span>
        <span>{formatBytes(systemRamUsed)}{systemRAMBytes != null && systemRAMBytes > 0 ? ` / ${formatBytes(systemRAMBytes)}` : ''}</span>
      </div>
      <div style={{ background: 'var(--color-gray-300)', borderRadius: '4px', height: '20px', overflow: 'hidden', display: 'flex' }}>
        {modelWeightsCPU > 0 && (
          <div
            style={{
              width: `${(modelWeightsCPU / barMax) * 100}%`,
              background: 'var(--color-primary)',
              height: '100%',
            }}
            title={`Model weights: ${formatBytes(modelWeightsCPU)}`}
          />
        )}
        {kvCpuBytes > 0 && (
          <div
            style={{
              width: `${(kvCpuBytes / barMax) * 100}%`,
              background: 'var(--color-orange)',
              height: '100%',
            }}
            title={`KV cache: ${formatBytes(kvCpuBytes)}`}
          />
        )}
      </div>
      {modelWeightsCPU > 0 && kvCpuBytes > 0 && (
        <div style={{ display: 'flex', gap: '12px', fontSize: '0.75em', opacity: 0.7, marginTop: '4px' }}>
          <span style={{ color: 'var(--color-primary)' }}>■ Weights</span>
          <span style={{ color: 'var(--color-orange)' }}>■ KV Cache</span>
        </div>
      )}
    </div>
  );
}
