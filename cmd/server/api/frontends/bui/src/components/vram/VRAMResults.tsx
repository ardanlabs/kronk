import { useState, type ReactNode } from 'react';
import KeyValueTable from '../KeyValueTable';
import { formatBytes } from '../../lib/format';
import { labelWithTip } from '../ParamTooltips';
import type { KVCacheMode, VRAMInput, MoEInfo, WeightBreakdown, PerDeviceVRAM, AutoTuneRecommendation, FitAssessment } from '../../types';

export interface CatalogConfigDefaults {
  contextWindow: number;
  nseqMax: number;
  cacheTypeK: string;
  cacheTypeV: string;
  flashAttention: string;
}

interface VRAMResultsProps {
  totalVram: number;
  slotMemory: number;
  kvCacheOffloadBytes?: number;
  kvPerSlot: number;
  kvPerTokenPerLayer: number;
  input: VRAMInput;
  moe?: MoEInfo | null;
  weights?: WeightBreakdown | null;
  modelWeightsGPU?: number;
  modelWeightsCPU?: number;
  computeBufferEst?: number;
  moeCacheBytes?: number;
  alwaysActiveGPUBytes?: number;
  alwaysActiveCPUBytes?: number;
  expertGPUBytes?: number;
  expertCPUBytes?: number;
  gpuLayers?: number;
  expertLayersOnGPU?: number;
  kvCacheOnCPU?: boolean;
  totalSystemRamEst?: number;
  unifiedFootprint?: number;
  perDevice?: PerDeviceVRAM[];
  deviceCount?: number;
  tensorSplit?: string;
  isHardwareOverridden?: boolean;
  isUnifiedMemory?: boolean;
  fitAssessment?: FitAssessment;
  modelUrl?: string;
  catalogConfigName?: string;
  catalogConfigDefaults?: CatalogConfigDefaults;
  /** True while a debounced recompute is in flight after a control change. */
  recomputing?: boolean;
}

export default function VRAMResults({
  totalVram,
  slotMemory,
  kvCacheOffloadBytes,
  kvPerSlot,
  kvPerTokenPerLayer,
  input,
  moe,
  weights,
  modelWeightsGPU,
  modelWeightsCPU,
  computeBufferEst,
  moeCacheBytes,
  alwaysActiveGPUBytes,
  alwaysActiveCPUBytes,
  expertGPUBytes,
  expertCPUBytes,
  gpuLayers,
  expertLayersOnGPU,
  kvCacheOnCPU,
  totalSystemRamEst,
  unifiedFootprint,
  perDevice,
  deviceCount,
  tensorSplit,
  isHardwareOverridden,
  isUnifiedMemory,
  fitAssessment,
  modelUrl,
  catalogConfigName,
  catalogConfigDefaults,
  recomputing,
}: VRAMResultsProps) {
  const isMoE = moe?.is_moe === true && weights != null;
  const kvOnCPU = kvCacheOnCPU ?? false;
  const kvCacheLocation = input.kv_cache_offload?.enabled ? 'all slots' : kvOnCPU ? 'System RAM' : 'GPU';
  const isPartialGPU = gpuLayers != null && gpuLayers < input.block_count + 1;
  const cpuBlocks = input.block_count - Math.max(0, (gpuLayers ?? input.block_count + 1) - 1);

  const primaryTotal = isUnifiedMemory ? (unifiedFootprint ?? 0) : totalVram;
  const primaryCapacity = isUnifiedMemory
    ? (fitAssessment?.unified.capacity_bytes ?? 0)
    : (fitAssessment?.gpu.capacity_bytes ?? 0);

  let breakdownRows: { label: ReactNode; value: string }[];
  if (isMoE) {
    breakdownRows = [
      { label: labelWithTip('Always-Active Weights (GPU)', 'alwaysActiveWeights'), value: formatBytes(alwaysActiveGPUBytes ?? 0) },
      ...(alwaysActiveCPUBytes != null && alwaysActiveCPUBytes > 0 ? [{ label: labelWithTip('Always-Active Weights (CPU)', 'alwaysActiveWeights'), value: formatBytes(alwaysActiveCPUBytes) }] : []),
      {
        label: labelWithTip(`Expert Weights — GPU (${expertLayersOnGPU ?? 0} layers)`, 'expertWeightsGPU'),
        value: formatBytes(expertGPUBytes ?? 0),
      },
      { label: labelWithTip('Expert Weights — CPU', 'expertWeightsCPU'), value: formatBytes(expertCPUBytes ?? 0) },
      { label: labelWithTip(`KV Cache (${kvCacheLocation})`, 'kvCache'), value: formatBytes(slotMemory) },
      { label: labelWithTip('Compute Buffer (estimate)', 'computeBuffer'), value: `~${formatBytes(computeBufferEst ?? 0)}` },
    ];
  } else if (isPartialGPU) {
    breakdownRows = [
      { label: labelWithTip(`Weights on GPU (${gpuLayers} of ${input.block_count + 1} layers)`, 'gpuLayers'), value: formatBytes(modelWeightsGPU ?? 0) },
      { label: labelWithTip(`Weights on CPU (${cpuBlocks} block${cpuBlocks === 1 ? '' : 's'})`, 'gpuLayers'), value: formatBytes(modelWeightsCPU ?? 0) },
      { label: labelWithTip(`KV Cache (${kvCacheLocation})`, 'kvCache'), value: formatBytes(slotMemory) },
      { label: labelWithTip('KV Per Slot', 'kvPerSlot'), value: formatBytes(kvPerSlot) },
      { label: labelWithTip('KV Per Token Per Layer', 'kvPerTokenPerLayer'), value: formatBytes(kvPerTokenPerLayer) },
      { label: labelWithTip('Compute Buffer (estimate)', 'computeBuffer'), value: `~${formatBytes(computeBufferEst ?? 0)}` },
    ];
  } else {
    breakdownRows = [
      { label: labelWithTip('Model Weights (GPU)', 'modelWeights'), value: formatBytes(modelWeightsGPU ?? input.model_size_bytes) },
      ...((modelWeightsCPU ?? 0) > 0 ? [{ label: labelWithTip('Model Weights (CPU)', 'gpuLayers'), value: formatBytes(modelWeightsCPU!) }] : []),
      { label: labelWithTip(`KV Cache (${kvCacheLocation})`, 'kvCache'), value: formatBytes(slotMemory) },
      { label: labelWithTip('KV Per Slot', 'kvPerSlot'), value: formatBytes(kvPerSlot) },
      { label: labelWithTip('KV Per Token Per Layer', 'kvPerTokenPerLayer'), value: formatBytes(kvPerTokenPerLayer) },
      { label: labelWithTip('Compute Buffer (estimate)', 'computeBuffer'), value: `~${formatBytes(computeBufferEst ?? 0)}` },
    ];
  }

  if (isMoE) {
    breakdownRows.push({ label: labelWithTip('MoE Expert Cache (budget)', 'moeCacheSize'), value: formatBytes(moeCacheBytes ?? 0) });
    breakdownRows.push({ label: labelWithTip('MoE Cache CPU Share', 'moeCacheCPUShare'), value: String(input.moe_cache_cpu_share ?? 0) });
  }

  if (kvCacheOffloadBytes || input.kv_cache_offload?.enabled) {
    breakdownRows.push({ label: labelWithTip('KV Cache Offload (disk)', 'kvCacheOffloadBytes'), value: formatBytes(kvCacheOffloadBytes ?? 0) });
  }

  const headerRows: { label: ReactNode; value: string }[] = [
    { label: labelWithTip('Model Size', 'modelSize'), value: formatBytes(input.model_size_bytes) },
    { label: labelWithTip('KV Cache Layout', 'kvCacheMode'), value: input.kv_cache_mode || 'partitioned' },
    { label: labelWithTip('Layers (Block Count)', 'blockCount'), value: String(input.block_count) },
    { label: labelWithTip('Head Count KV', 'headCountKV'), value: String(input.head_count_kv) },
    { label: labelWithTip('Key Length', 'keyLength'), value: String(input.key_length) },
    { label: labelWithTip('Value Length', 'valueLength'), value: String(input.value_length) },
  ];

  if ((input.sliding_window_layers ?? 0) > 0) {
    headerRows.push(
      { label: labelWithTip('SWA Layers', 'swaFull'), value: `${input.sliding_window_layers} of ${input.block_count}` },
      { label: labelWithTip('SWA Cache Mode', 'swaFull'), value: input.swa_full ? 'Full context' : `Compact (${input.sliding_window?.toLocaleString() ?? 'model default'} tokens)` },
    );
  }

  if (isMoE) {
    headerRows.push(
      { label: labelWithTip('Expert Count', 'expertCount'), value: String(moe!.expert_count) },
      { label: labelWithTip('Active Experts (top-k)', 'activeExperts'), value: String(moe!.expert_used_count) },
    );
    if (moe!.has_shared_experts) {
      headerRows.push({ label: labelWithTip('Shared Experts', 'sharedExperts'), value: 'Yes' });
    }
  }

  const systemRamUsed = totalSystemRamEst ?? 0;
  const showSystemRAM = !isUnifiedMemory && systemRamUsed > 0;

  return (
    <div className="vram-results">
      <div className="vram-hero" style={{ display: 'flex', gap: '32px', flexWrap: 'wrap' }}>
        <div style={{ flex: 1, minWidth: '180px' }}>
          <div className="vram-hero-label" style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
            {labelWithTip(isUnifiedMemory ? 'Total Estimated Unified Memory' : 'Total Estimated VRAM', 'totalEstimatedVRAM')}
            {recomputing && <span className="vram-loading-spinner" aria-label="Recomputing" />}
          </div>
          <div
            className="vram-hero-value"
            style={{
              opacity: recomputing ? 0.45 : 1,
              transition: 'opacity 120ms ease-out',
            }}
          >
            {formatBytes(primaryTotal)}
            {primaryCapacity > 0 && (
              <span style={{ fontSize: '0.55em', opacity: 0.5 }}> / {formatBytes(primaryCapacity)}</span>
            )}
          </div>
        </div>
        {showSystemRAM && (fitAssessment?.system_ram.capacity_bytes ?? 0) > 0 && (
          <div style={{ minWidth: '180px' }}>
            <div className="vram-hero-label">{labelWithTip('Total Estimated System RAM', 'totalEstimatedSystemRAM')}</div>
            <div className="vram-hero-value">
              {formatBytes(systemRamUsed)}
              <span style={{ fontSize: '0.55em', opacity: 0.5 }}> / {formatBytes(fitAssessment!.system_ram.capacity_bytes)}</span>
            </div>
          </div>
        )}
      </div>

      {(() => {
        if (!fitAssessment || fitAssessment.status === 'unknown') return null;

        const hasConcerns = fitAssessment.status === 'tight';
        const exceeds = fitAssessment.status === 'does_not_fit';

        const hwLabel = isHardwareOverridden ? 'the selected hardware configuration' : 'this Kronk model server';
        let icon: string;
        let summary: string;
        if (exceeds) {
          icon = '❌';
          summary = `This model does not fit the safe memory budget on ${hwLabel}`;
        } else if (hasConcerns) {
          icon = '⚠️';
          summary = `This model will run on ${hwLabel} but it's a tight fit`;
        } else {
          icon = '✅';
          summary = `This model will run on ${hwLabel} with these settings`;
        }

        const details: string[] = [];
        const addDetail = (label: string, assessment: FitAssessment['gpu']) => {
          if (assessment.status === 'unknown') return;
          if (assessment.status === 'does_not_fit') {
            details.push(`${label}: ${formatBytes(assessment.required_bytes)} needed, ${formatBytes(assessment.capacity_bytes)} available`);
          } else if (assessment.status === 'tight') {
            details.push(`${label}: limited headroom (${formatBytes(assessment.headroom_bytes)} free)`);
          } else {
            details.push(`${label}: ${formatBytes(assessment.headroom_bytes)} free`);
          }
        };
        if (isUnifiedMemory) addDetail('Unified memory', fitAssessment.unified);
        else {
          addDetail('GPU VRAM', fitAssessment.gpu);
          if (showSystemRAM) addDetail('System RAM', fitAssessment.system_ram);
        }

        const bgColor = exceeds
          ? 'var(--color-error-bg, rgba(239, 83, 80, 0.1))'
          : hasConcerns
            ? 'var(--color-warning-bg, rgba(255, 167, 38, 0.1))'
            : 'var(--color-success-bg, rgba(102, 187, 106, 0.1))';
        const borderColor = exceeds
          ? 'var(--color-error, #ef5350)'
          : hasConcerns
            ? 'var(--color-warning, #ffa726)'
            : 'var(--color-success, #66bb6a)';

        return (
          <div style={{
            marginTop: '12px',
            marginBottom: '16px',
            padding: '12px 16px',
            background: bgColor,
            borderLeft: `3px solid ${borderColor}`,
            borderRadius: '4px',
            fontSize: '0.9em',
          }}>
            <div style={{ fontWeight: 600 }}>{icon} {summary}</div>
            {details.length > 0 && (
              <div style={{ marginTop: '4px', fontSize: '0.9em', opacity: 0.8 }}>
                {details.join(' · ')}
              </div>
            )}
          </div>
        );
      })()}

      {!isUnifiedMemory && perDevice && perDevice.length >= 1 && (() => {
        return (
        <div style={{ marginTop: '16px' }}>
          <h4 className="vram-breakdown-title">Per-GPU VRAM Allocation (estimated)</h4>
          {perDevice.map((dev, i) => {
            const barMax = Math.max(1, dev.total_bytes);
            return (
              <div key={i} style={{ marginBottom: '8px' }}>
                <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: '0.85em', marginBottom: '2px' }}>
                  <span>{dev.label}</span>
                  <span>{formatBytes(dev.total_bytes)}</span>
                </div>
                <div style={{ background: 'var(--color-gray-200)', borderRadius: '4px', height: '20px', overflow: 'hidden', display: 'flex' }}>
                  {dev.weights_bytes > 0 && (
                    <div style={{ width: `${(dev.weights_bytes / barMax) * 100}%`, background: 'var(--color-primary)', height: '100%' }} title={`Weights: ${formatBytes(dev.weights_bytes)}`} />
                  )}
                  {dev.kv_bytes > 0 && (
                    <div style={{ width: `${(dev.kv_bytes / barMax) * 100}%`, background: 'var(--color-orange)', height: '100%' }} title={`KV Cache: ${formatBytes(dev.kv_bytes)}`} />
                  )}
                  {dev.compute_bytes > 0 && (
                    <div style={{ width: `${(dev.compute_bytes / barMax) * 100}%`, background: '#8b5cf6', height: '100%' }} title={`Compute Buffer: ${formatBytes(dev.compute_bytes)}`} />
                  )}
                  {(dev.moe_cache_bytes ?? 0) > 0 && (
                    <div style={{ width: `${((dev.moe_cache_bytes ?? 0) / barMax) * 100}%`, background: '#14b8a6', height: '100%' }} title={`MoE Expert Cache: ${formatBytes(dev.moe_cache_bytes ?? 0)}`} />
                  )}
                </div>
              </div>
            );
          })}
          <div style={{ display: 'flex', gap: '12px', fontSize: '0.75em', opacity: 0.7, marginTop: '4px' }}>
            <span style={{ color: 'var(--color-primary)' }}>■ Weights</span>
            <span style={{ color: 'var(--color-orange)' }}>■ KV Cache</span>
            <span style={{ color: '#8b5cf6' }}>■ Compute</span>
            {(moeCacheBytes ?? 0) > 0 && <span style={{ color: '#14b8a6' }}>■ MoE Cache</span>}
          </div>
          <div className="alert alert-info" style={{ marginTop: '8px', fontSize: '0.85em' }}>
            <strong>Note:</strong> Per-GPU allocation is estimated based on tensor split proportions. Actual distribution may vary depending on llama.cpp split mode behavior.
          </div>
        </div>
        );
      })()}

      <CatalogConfigSection
        input={input}
        isMoE={isMoE}
        gpuLayers={gpuLayers}
        expertLayersOnGPU={expertLayersOnGPU}
        kvCacheOnCPU={kvOnCPU}
        deviceCount={deviceCount}
        tensorSplit={tensorSplit}
        modelUrl={modelUrl}
        configName={catalogConfigName}
        defaults={catalogConfigDefaults}
      />

      <div className="vram-breakdown">
        <div>
          <h4 className="vram-breakdown-title">
            {isMoE ? (isUnifiedMemory ? 'MoE Placement and Memory Breakdown' : 'MoE VRAM Breakdown') : 'Breakdown'}
          </h4>
          <KeyValueTable rows={breakdownRows} />
        </div>
        <div>
          <h4 className="vram-breakdown-title">Model Header</h4>
          <KeyValueTable rows={headerRows} />
        </div>
      </div>

    </div>
  );
}

// ── Catalog Config Section ──────────────────────────────────────────────────

function cacheTypeName(bytesPerElement: number): string {
  switch (bytesPerElement) {
    case 4: return 'f32';
    case 2: return 'f16';
    case 1: return 'q8_0';
    default: return 'f16';
  }
}

export function getCatalogConfigDefaults(recommended?: AutoTuneRecommendation): CatalogConfigDefaults | undefined {
  if (!recommended) return undefined;

  return {
    contextWindow: recommended.context_window,
    nseqMax: recommended.nseq_max,
    cacheTypeK: recommended.cache_type_k,
    cacheTypeV: recommended.cache_type_v,
    flashAttention: recommended.flash_attention,
  };
}

export interface VramComputedConfig {
  kvCacheMode: KVCacheMode;
  kvCacheOffload?: VRAMInput['kv_cache_offload'];
  contextWindow: number;
  nseqMax: number;
  cacheTypeK: string;
  cacheTypeV: string;
  flashAttention: string;
  ngpuLayers: number | null;
  offloadKQV: boolean | null;
  swaFull: boolean;
  splitMode: string;
  tensorSplit: string;
  moeMode: string;
  moeKeepTopN: number | null;
  moeCacheSize: number;
  moeCacheCPUShare: number;
}

function buildComputedCatalogConfig(
  input: VRAMInput,
  isMoE: boolean,
  gpuLayers?: number,
  expertLayersOnGPU?: number,
  kvCacheOnCPU?: boolean,
  deviceCount?: number,
  tensorSplit?: string,
  flashAttention = 'enabled',
): VramComputedConfig {
  const cacheType = cacheTypeName(input.bytes_per_element);
  const gpuCount = deviceCount ?? 1;
  const allLayersOnGPU = gpuLayers == null || gpuLayers >= input.block_count + 1;

  let ngpuLayers: number | null = null;
  if (gpuLayers != null && gpuLayers < input.block_count + 1) {
    ngpuLayers = gpuLayers === 0 ? -1 : gpuLayers;
  }

  let moeMode = '';
  let moeKeepTopN: number | null = null;
  if (isMoE && allLayersOnGPU) {
    const layers = expertLayersOnGPU ?? 0;
    const allExpertsOnGPU = layers >= input.block_count;
    if (!allExpertsOnGPU) {
      if (layers > 0) {
        moeMode = 'keep_top_n';
        moeKeepTopN = layers;
      } else {
        moeMode = 'experts_cpu';
      }
    }
  }

  let effectiveTensorSplit = '';
  if (gpuCount > 1) {
    const nums = tensorSplit
      ?.split(',')
      .map(s => parseFloat(s.trim()))
      .filter(n => !isNaN(n)) ?? [];
    if (nums.length > 0) {
      effectiveTensorSplit = nums.join(', ');
    }
  }

  return {
    contextWindow: input.context_window,
    kvCacheMode: input.kv_cache_mode || 'partitioned',
    kvCacheOffload: input.kv_cache_offload,
    nseqMax: input.slots,
    cacheTypeK: cacheType,
    cacheTypeV: cacheType,
    flashAttention,
    ngpuLayers,
    offloadKQV: kvCacheOnCPU ? false : null,
    swaFull: input.swa_full,
    splitMode: '',
    tensorSplit: effectiveTensorSplit,
    moeMode,
    moeKeepTopN,
    moeCacheSize: isMoE ? (input.moe_cache_size ?? 0) : 0,
    moeCacheCPUShare: isMoE ? (input.moe_cache_cpu_share ?? 0) : 0,
  };
}

function defaultComment(isDefault: boolean): string {
  return isDefault ? ' # AutoTune default' : '';
}

function configToYAML(config: VramComputedConfig, configName?: string, defaults?: CatalogConfigDefaults): string {
  const lines: string[] = [];
  lines.push(`${configName ?? 'model-name/variant'}:`);
  lines.push(`  kv-cache-mode: ${config.kvCacheMode}`);
  if (config.kvCacheOffload) {
    lines.push('  kv-cache-offload:');
    lines.push(`    enabled: ${config.kvCacheOffload.enabled}`);
    lines.push(`    directory: ${JSON.stringify(config.kvCacheOffload.directory ?? '')}`);
  }
  lines.push(`  context-window: ${config.contextWindow}${defaultComment(config.contextWindow === defaults?.contextWindow)}`);
  lines.push(`  nseq-max: ${config.nseqMax}${defaultComment(config.nseqMax === defaults?.nseqMax)}`);
  lines.push(`  cache-type-k: ${config.cacheTypeK}${defaultComment(config.cacheTypeK === defaults?.cacheTypeK)}`);
  lines.push(`  cache-type-v: ${config.cacheTypeV}${defaultComment(config.cacheTypeV === defaults?.cacheTypeV)}`);
  lines.push(`  flash-attention: ${config.flashAttention}${defaultComment(config.flashAttention === defaults?.flashAttention)}`);

  if (config.ngpuLayers != null) {
    lines.push(`  ngpu-layers: ${config.ngpuLayers}`);
  }

  if (config.offloadKQV === false) {
    lines.push('  offload-kqv: false');
  }

  if (!config.swaFull) {
    lines.push('  swa-full: false');
  }

  if (config.moeMode || config.moeCacheSize > 0 || config.moeCacheCPUShare > 0) {
    lines.push('  moe:');
    if (config.moeMode) lines.push(`    mode: ${config.moeMode}`);
    if (config.moeMode === 'keep_top_n' && config.moeKeepTopN != null) {
      lines.push(`    keep-experts-top-n: ${config.moeKeepTopN}`);
    }
    if (config.moeCacheSize > 0) lines.push(`    cache-size: ${config.moeCacheSize}`);
    lines.push(`    cache-cpu-share: ${config.moeCacheCPUShare}`);
  }

  if (config.tensorSplit) {
    lines.push(`  tensor-split: [${config.tensorSplit}]`);
  }
  if (config.splitMode) {
    lines.push(`  split-mode: ${config.splitMode}`);
  }

  return lines.join('\n');
}

function CatalogConfigSection({ input, isMoE, gpuLayers, expertLayersOnGPU, kvCacheOnCPU, deviceCount, tensorSplit, configName, defaults }: {
  input: VRAMInput;
  isMoE: boolean;
  gpuLayers?: number;
  expertLayersOnGPU?: number;
  kvCacheOnCPU?: boolean;
  deviceCount?: number;
  tensorSplit?: string;
  modelUrl?: string;
  configName?: string;
  defaults?: CatalogConfigDefaults;
}) {
  const [open, setOpen] = useState(false);
  const config = buildComputedCatalogConfig(input, isMoE, gpuLayers, expertLayersOnGPU, kvCacheOnCPU, deviceCount, tensorSplit, defaults?.flashAttention);
  const yaml = configToYAML(config, configName, defaults);

  return (
    <div style={{ marginTop: '0px', padding: '0px 12px 25px 0px', background: 'var(--color-gray-50)', borderRadius: '6px' }}>
      <div style={{ display: 'flex', alignItems: 'center', gap: '12px' }}>
        <button
          type="button"
          onClick={() => setOpen(!open)}
          aria-expanded={open}
          aria-controls="computed-catalog-config"
          style={{
            background: 'none',
            border: 'none',
            padding: 0,
            cursor: 'pointer',
            fontSize: '14px',
            fontWeight: 600,
            color: 'var(--color-text)',
            display: 'flex',
            alignItems: 'center',
            gap: '6px',
          }}
        >
          <span style={{ display: 'inline-block', transition: 'transform 0.2s', transform: open ? 'rotate(90deg)' : 'rotate(0deg)', fontSize: '12px' }}>▶</span>
          Computed Catalog Configuration
        </button>
      </div>
      {open && (
        <pre id="computed-catalog-config" style={{
          marginTop: '8px',
          padding: '12px',
          background: 'var(--color-gray-100)',
          borderRadius: '6px',
          fontSize: '0.85em',
          overflow: 'auto',
          whiteSpace: 'pre',
        }}>
          {yaml}
        </pre>
      )}
    </div>
  );
}
