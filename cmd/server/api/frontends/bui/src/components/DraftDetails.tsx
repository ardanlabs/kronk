import type { CatalogSummary } from '../types';
import { formatBytes } from '../lib/format';
import KeyValueTable from './KeyValueTable';
import { labelWithTip } from './ParamTooltips';

type DraftInfo = Partial<Pick<CatalogSummary, 'draft' | 'has_draft' | 'has_mtp' | 'mtp_source'>>;

export function draftLabel(info: DraftInfo): string {
  if (info.draft) {
    const method = info.draft.method;
    if (method === 'mtp') return 'MTP companion';
    if (method === 'dspark') return 'DSpark companion';
    if (method === 'dflash2') return 'DFlash2 companion';
    if (method === 'conventional') return 'Conventional companion';
    return 'Companion (method unspecified)';
  }
  if (info.mtp_source === 'embedded') return 'MTP embedded';
  if (info.mtp_source === 'companion') return 'MTP companion';
  if (info.has_draft) return 'Companion (method unspecified)';
  if (info.has_mtp) return 'MTP (source unspecified)';
  return 'None';
}

interface DraftDetailsProps extends DraftInfo {
  url?: string;
  size?: number;
  pullPreview?: boolean;
}

export default function DraftDetails({ url, size, pullPreview, ...info }: DraftDetailsProps) {
  const draft = info.draft;
  const sourceURL = url || draft?.url;
  const bytes = size ?? draft?.size;

  return (
    <div>
      <KeyValueTable rows={[
        { label: labelWithTip('Draft', 'catalogDraft'), value: draftLabel(info) },
        { label: labelWithTip('Draft method', 'catalogDraftMethod'), value: draft?.method || (info.mtp_source || info.has_mtp ? 'mtp' : 'Not specified') },
        { label: labelWithTip('Draft source', 'catalogDraftSource'), value: draft?.original || 'Not specified' },
        { label: labelWithTip('Draft file', 'catalogDraftFile'), value: draft?.file || 'Not specified' },
        { label: labelWithTip('Draft URL', 'catalogDraftURL'), value: sourceURL ? <code style={{ overflowWrap: 'anywhere' }}>{sourceURL}</code> : 'Not specified' },
        ...pullPreview ? [] : [{ label: labelWithTip('Draft size', 'catalogDraftSize'), value: bytes != null && bytes > 0 ? formatBytes(bytes) : 'Unknown' }],
      ]} />
      {!pullPreview && (draft?.method === 'dspark' || draft?.method === 'dflash2') && (
        <p>Compatible {draft.method === 'dflash2' ? 'DFlash2' : 'DSpark'} companions are used automatically with speculation set to auto (the default). Set speculation to disabled to turn drafting off.</p>
      )}
      {!pullPreview && draft?.method === 'dflash2' && (
        <p>DFlash2 defaults to 3 draft tokens per round, capped by the companion's trained limit. It supports text-only requests with greedy or supported positive-temperature sampling; unsupported sampling or media requests fall back to target-only generation.</p>
      )}
    </div>
  );
}
