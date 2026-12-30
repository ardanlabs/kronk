import { useEffect, useState } from 'react';
import { api } from '../services/api';
import type { BatchEngineDetail, BatchEngineSlotsResponse, BatchRequestPerformance, BatchSlotDetail } from '../types';
import { formatModelID } from '../lib/format';
import { labelWithTip } from './ParamTooltips';

function formatSlots(slots: number[] | null | undefined): string {
  return slots && slots.length > 0 ? slots.join(', ') : 'None';
}

function formatSelectedSlot(selected: number): string {
  return selected >= 0 ? `Slot ${selected}` : '—';
}

function nextSlot(model: BatchEngineDetail, eligible: number[] | null | undefined, active: number, cursor: number): string {
  if (model.slots.length === 0) return '—';
  for (let offset = 0; offset < model.slots.length; offset += 1) {
    const candidate = (cursor + offset) % model.slots.length;
    if (candidate !== active && eligible?.includes(candidate)) return `Slot ${candidate}`;
  }
  const fallback = active >= 0 ? (active + 1) % model.slots.length : cursor;
  return `Slot ${fallback}`;
}

function formatAge(ms: number): string {
  if (ms <= 0) return '—';
  if (ms < 1) return '<1 ms';
  if (ms < 100) return `${ms.toFixed(1)} ms`;
  if (ms < 1000) return `${Math.round(ms)} ms`;
  if (ms < 60_000) return `${(ms / 1000).toFixed(2)}s`;
  const minutes = Math.floor(ms / 60_000);
  return `${minutes}m ${Math.floor((ms % 60_000) / 1000)}s`;
}

function PerformanceHeaders() {
  return (
    <>
      <th className="slot-number">{labelWithTip('TTFT', 'slotTTFT')}</th>
      <th className="slot-number">{labelWithTip('Prefill tok/s', 'slotPrefillTPS')}</th>
      <th className="slot-number">{labelWithTip('TPS', 'slotTPS')}</th>
    </>
  );
}

function PerformanceCells({ request }: { request: BatchRequestPerformance }) {
  return (
    <>
      <td className="slot-number">{formatAge(request.ttft_ms)}</td>
      <td className="slot-number">{request.prefill_tps > 0 ? request.prefill_tps.toLocaleString(undefined, { maximumFractionDigits: 1 }) : '—'}</td>
      <td className="slot-number">{request.tps > 0 ? request.tps.toFixed(1) : '—'}</td>
    </>
  );
}

function progress(slot: BatchSlotDetail): string {
  if (slot.phase === 'imc-restore') return 'Restoring session state';
  if (slot.phase === 'prefill-imc') {
    return `${slot.imc_prepared_tokens.toLocaleString()} / ${slot.imc_total_tokens.toLocaleString()} · IMC extension`;
  }
  if (slot.phase === 'prefill') {
    const complete = slot.prefilled_tokens;
    const total = complete + slot.prefill_remaining;
    return `${complete.toLocaleString()} / ${total.toLocaleString()}${slot.prefill_owner ? ' (owner)' : ''}`;
  }
  if (!slot.generation_mode) return '—';
  const rows = slot.generation_rows === 1 ? '1 row' : `${slot.generation_rows} rows`;
  return `${slot.generated_tokens.toLocaleString()} tokens · ${slot.generation_mode} · ${rows}`;
}

function requestLabel(id: string) {
  return <code className="slot-request-id" title={id || undefined}>{id.replace(/^chatcmpl-/, '') || '—'}</code>;
}

function phaseLabel(phase: BatchSlotDetail['phase']): string {
  if (phase === 'imc-restore') return 'prefill stage 1 · restore';
  if (phase === 'prefill-imc') return 'prefill stage 2 · IMC';
  if (phase === 'prefill') return 'prefill stage 2 · request';
  if (phase === 'media-prefill') return 'prefill stage 2 · media';
  return phase;
}

function modelMode(model: BatchEngineDetail): string {
  if (model.mtp) return `MTP · nDraft ${model.ndraft}`;
  if (model.ndraft > 0) return `Speculative · nDraft ${model.ndraft}`;
  return 'Non-MTP';
}

function ModelSlots({ model }: { model: BatchEngineDetail }) {
  const stage2IMCNext = nextSlot(
    model,
    model.eligible_imc_slots,
    model.imc_selector_selected,
    model.imc_selector_next,
  );
  const stage2Next = nextSlot(
    model,
    model.eligible_prefill_slots,
    model.prefill_selector_selected,
    model.prefill_selector_selected >= 0
      ? (model.prefill_selector_selected + 1) % model.slots.length
      : model.prefill_selector_next,
  );
  return (
    <div className="card slot-model-card">
      <div className="slot-model-heading">
        <div>
          <h3 title={model.model_id}>{formatModelID(model.model_id)}</h3>
          <span className="slot-mode-badge">{modelMode(model)}</span>
        </div>
        <span className="slot-iteration">Iteration {model.iteration.toLocaleString()}</span>
      </div>

      <div className="slot-summary-grid">
        <div><span>{labelWithTip('Batch sizing', 'slotBatchSizing')}</span><strong>{model.prefill_batch_size.toLocaleString()} / {model.nubatch.toLocaleString()} / {model.nbatch.toLocaleString()}</strong><small>Prefill batch / NUBatch / NBatch</small></div>
        <div><span>{labelWithTip('Request queue', 'slotQueue')}</span><strong>{model.queued_requests + model.pending_requests}</strong><small>{model.queued_requests} channel + {model.pending_requests} pending</small></div>
        <div><span>{labelWithTip('Prefill stage 1 · IMC extension', 'slotIMCSelector')}</span><strong>{formatSelectedSlot(model.imc_selector_selected)}</strong><small>Next: {stage2IMCNext} · Waiting: {formatSlots(model.eligible_imc_slots)}</small></div>
        <div><span>{labelWithTip('Prefill stage 2 · request', 'slotPrefillSelector')}</span><strong>{formatSelectedSlot(model.prefill_selector_selected)}</strong><small>Next: {stage2Next} · Waiting: {formatSlots(model.eligible_prefill_slots)}</small></div>
      </div>

      <div className="table-container">
        <table className="slots-table">
          <thead>
            <tr>
              <th>{labelWithTip('Slot', 'slotID')}</th>
              <th>{labelWithTip('Phase', 'slotPhase')}</th>
              <th>{labelWithTip('Request', 'slotRequest')}</th>
              <th className="slot-number">{labelWithTip('Age', 'slotAge')}</th>
              <PerformanceHeaders />
              <th>{labelWithTip('Progress', 'slotProgress')}</th>
              <th className="slot-number">{labelWithTip('Past', 'slotPastTokens')}</th>
            </tr>
          </thead>
          <tbody>
            {model.slots.map((slot) => (
              <tr key={slot.id} className={slot.prefill_owner ? 'slot-prefill-owner' : undefined}>
                <td><strong>{slot.id}</strong></td>
                <td><span className={`slot-phase slot-phase-${slot.phase}`}>{phaseLabel(slot.phase)}</span></td>
                <td>{requestLabel(slot.request_id)}</td>
                <td className="slot-number">{formatAge(slot.request_age_ms)}</td>
                <PerformanceCells request={slot} />
                <td>{progress(slot)}</td>
                <td className="slot-number">{slot.past_tokens.toLocaleString()}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {model.recent_requests.length > 0 && (
        <>
          <h4>Recent requests <span className="slot-iteration">· Last 10 successful requests across all slots</span></h4>
          <div className="table-container">
            <table className="slots-table">
              <thead>
                <tr>
                  <th>{labelWithTip('Slot', 'slotID')}</th>
                  <th>{labelWithTip('Finished', 'slotCompleted')}</th>
                  <th>{labelWithTip('Request', 'slotRequest')}</th>
                  <th className="slot-number">{labelWithTip('Total', 'slotDuration')}</th>
                  <PerformanceHeaders />
                  <th className="slot-number">{labelWithTip('Uncached', 'slotUncached')}</th>
                  <th className="slot-number">{labelWithTip('Output', 'slotOutput')}</th>
                </tr>
              </thead>
              <tbody>
                {model.recent_requests.map((req) => (
                  <tr key={req.request_id}>
                    <td><strong>{req.slot_id}</strong></td>
                    <td><time dateTime={req.completed_at} title={new Date(req.completed_at).toLocaleString()}>{new Date(req.completed_at).toLocaleTimeString()}</time></td>
                    <td>{requestLabel(req.request_id)}</td>
                    <td className="slot-number">{formatAge(req.duration_ms)}</td>
                    <PerformanceCells request={req} />
                    <td className="slot-number">{req.uncached_tokens.toLocaleString()}</td>
                    <td className="slot-number">{req.generated_tokens.toLocaleString()}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}
    </div>
  );
}

export default function Slots() {
  const [data, setData] = useState<BatchEngineSlotsResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const loadSlots = async (silent = false) => {
    if (!silent) setLoading(true);
    setError(null);
    try {
      setData(await api.listBatchEngineSlots());
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load batch engine slots');
    } finally {
      if (!silent) setLoading(false);
    }
  };

  useEffect(() => {
    loadSlots();
    const id = window.setInterval(() => loadSlots(true), 1000);
    return () => window.clearInterval(id);
  }, []);

  return (
    <div>
      <div className="page-header-with-action">
        <div>
          <h2>Batch Engine Slots</h2>
          <p className="page-description">Live scheduler, prefill, generation, and IMC preparation state for loaded generation models</p>
        </div>
        <button className="btn btn-primary" onClick={() => loadSlots()} disabled={loading}>Refresh</button>
      </div>

      {error && <div className="alert alert-error">{error}</div>}
      {loading && !data && <div className="loading">Loading slot state…</div>}
      {!loading && data?.length === 0 && (
        <div className="empty-state">No loaded generation models expose batch-engine slots.</div>
      )}
      {data?.map((model) => <ModelSlots key={model.model_id} model={model} />)}
    </div>
  );
}
