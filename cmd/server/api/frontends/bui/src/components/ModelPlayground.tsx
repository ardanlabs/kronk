import { useState, useEffect, useRef, useCallback, useMemo } from 'react';
import { api } from '../services/api';
import { useModelList } from '../contexts/ModelListContext';
import { useDownload } from '../contexts/DownloadContext';
import DownloadInfoTable from './DownloadInfoTable';
import DownloadProgressBar from './DownloadProgressBar';
import { usePlayground } from '../contexts/PlaygroundContext';
import type {
  PlaygroundTemplateInfo,
  PlaygroundChatRequest,
  ChatMessage,
  ChatStreamResponse,
  ChatToolCall,
  ActivationType,
  ModelConfig,
  ModelLoadMode,
  KVCacheMode,
  VRAM,
} from '../types';
import AutomatedTestingPanel from './AutomatedTestingPanel';
import ChatPanel, { type StreamTransport } from './ChatPanel';
import ModelSelector from './ModelSelector';
import PlaygroundHistory from './PlaygroundHistory';
import { autoTestTools } from '../services/autoTestRunner';
import type { SamplingParams } from '../contexts/SamplingContext';
import { PARAM_TOOLTIPS, FieldLabel } from './ParamTooltips';
import KVCacheOffloadFields from './KVCacheOffloadFields';
import { formatBytes } from '../lib/format';
import { extractContextInfo, formatContextHint } from '../lib/context';
import { DEFAULT_PREFILL_BATCH_SIZE } from '../lib/modelDefaults';
import { useDevicesInfo, isMoeModel, MOE_STRATEGY_OPTIONS } from './vram';

const NEW_MODEL_VALUE = '__new__';

const defaultTools = JSON.stringify(autoTestTools, null, 2);

// ModelPlayground is the shared engine behind the standalone Testing screens.
// Each screen renders it with a fixed mode: "Basic" (manual), "Sampling" or
// "Configuration" (automated sweeps). There is no combined/mode-switching view.
export type TestingMode = 'manual' | 'sampling' | 'config';

export default function ModelPlayground({ mode }: { mode: TestingMode }) {
  const { models, loadModels } = useModelList();
  const { download, isDownloading, startDownload, cancelDownload, clearDownload } = useDownload();

  // Persistent state from context (survives navigation)
  const {
    session, setSession,
    chatMessages, setChatMessages,
    selectedModel, setSelectedModel,
    playgroundMode, setPlaygroundMode,
    setSweepMode,
    activeTab, setActiveTab,
    systemPrompt, setSystemPrompt,
    grammar, setGrammar,
    templateMode, setTemplateMode,
    selectedTemplate, setSelectedTemplate,
    customScript, setCustomScript,
    contextWindow, setContextWindow,
    prefillBatchSize, setPrefillBatchSize,
    prefillBatchSizeWhileGenerating, setPrefillBatchSizeWhileGenerating,
    physicalBatchSize, setPhysicalBatchSize,
    nSeqMax, setNSeqMax,
    flashAttention, setFlashAttention,
    activationType, setActivationType,
    cacheType, setCacheType,
    kvCacheMode, setKVCacheMode,
    kvCacheOffload, setKVCacheOffload, inheritedOffload, setInheritedOffload,
    loadMode, setLoadMode,
    cacheMode, setCacheMode,
    moeMode, setMoeMode,
    moeKeepTopN, setMoeKeepTopN,
    tensorBuftOverrides, setTensorBuftOverrides,
    hydratedModelId, setHydratedModelId,
  } = usePlayground();

  // Lock the engine to this screen's mode. Manual maps to the chat/tools view;
  // sampling/config map to the automated sweep with the matching sweep type.
  useEffect(() => {
    if (mode === 'manual') {
      setPlaygroundMode('manual');
    } else {
      setPlaygroundMode('automated');
      setSweepMode(mode);
    }
  }, [mode, setPlaygroundMode, setSweepMode]);

  // Local-only state (OK to reset on navigation)
  const [templates, setTemplates] = useState<PlaygroundTemplateInfo[]>([]);

  // Sampling parameters state
  const [temperature, setTemperature] = useState(0.8);
  const [topP, setTopP] = useState(0.9);
  const [topK, setTopK] = useState(40);
  const [minP, setMinP] = useState(0.0);
  const [maxTokens, setMaxTokens] = useState(4096);
  const [maxReasoningTokens, setMaxReasoningTokens] = useState<number | null>(null);
  const [repeatPenalty, setRepeatPenalty] = useState(1.0);
  const [repeatLastN, setRepeatLastN] = useState(64);
  const [frequencyPenalty, setFrequencyPenalty] = useState(0.0);
  const [presencePenalty, setPresencePenalty] = useState(0.0);
  const [dryMultiplier, setDryMultiplier] = useState(1.05);
  const [dryBase, setDryBase] = useState(1.75);
  const [dryAllowedLength, setDryAllowedLength] = useState(2);
  const [dryPenaltyLastN, setDryPenaltyLastN] = useState(0);
  const [xtcProbability, setXtcProbability] = useState(0.0);
  const [xtcThreshold, setXtcThreshold] = useState(0.1);
  const [xtcMinKeep, setXtcMinKeep] = useState(1);
  const [enableThinking, setEnableThinking] = useState<'true' | 'false'>('true');
  const [reasoningEffort, setReasoningEffort] = useState<'none' | 'minimal' | 'low' | 'medium' | 'high'>('medium');

  // MTP nDraft override (null = use server default of 4). Only applies when
  // the target ships an auto-detected MTP head and no separate draft model.
  const [mtpNDraft, setMtpNDraft] = useState<number | null>(null);

  // Catalog config state
  const [catalogConfig, setCatalogConfig] = useState<ModelConfig | null>(null);
  const [configLoading, setConfigLoading] = useState(false);

  // Session loading state
  const [sessionLoading, setSessionLoading] = useState(false);
  const [sessionError, setSessionError] = useState('');

  const toolTestAbortRef = useRef<(() => void) | null>(null);
  const sessionRef = useRef(session);
  sessionRef.current = session;

  // HuggingFace pull state
  const [showPullForm, setShowPullForm] = useState(false);
  const [hfModelUrl, setHfModelUrl] = useState('');
  const [hfProjUrl, setHfProjUrl] = useState('');
  const [showProjUrl, setShowProjUrl] = useState(false);
  const prePullModelIdsRef = useRef<Set<string>>(new Set());
  const pendingAutoSelectRef = useRef(false);
  const expectedFilenameRef = useRef('');

  // Device info
  const devicesInfo = useDevicesInfo();

  // Model metadata (for context info)
  const [modelMetadata, setModelMetadata] = useState<Record<string, string> | undefined>(undefined);
  const contextInfo = extractContextInfo(modelMetadata);

  // MoE state
  const [moeBlockCount, setMoeBlockCount] = useState(0);
  const [modelVramInfo, setModelVramInfo] = useState<VRAM | null>(null);
  const isMoE = isMoeModel(modelVramInfo, modelMetadata);

  const [hasMtpHead, setHasMtpHead] = useState(false);
  const hasSeparateDraft = !!catalogConfig?.['draft-model']?.['model-id'];
  const showMtpOverride = hasMtpHead && !hasSeparateDraft;

  // Tool test state
  const [toolDefs, setToolDefs] = useState(defaultTools);
  const [toolPrompt, setToolPrompt] = useState("What's the weather in Boston? Use the get_weather tool.");
  const [toolResult, setToolResult] = useState<string>('');
  const [toolCalls, setToolCalls] = useState<ChatToolCall[]>([]);
  const [toolTestRunning, setToolTestRunning] = useState(false);

  const loadTemplates = useCallback(async () => {
    try {
      const list = await api.listPlaygroundTemplates();
      setTemplates(list);
    } catch {
      // Templates may not be available yet
    }
  }, []);

  useEffect(() => {
    loadModels();
    loadTemplates();
  }, [loadModels, loadTemplates]);

  useEffect(() => {
    if (!selectedModel || selectedModel === NEW_MODEL_VALUE) {
      setCatalogConfig(null);
      return;
    }

    if (hydratedModelId === selectedModel) return;

    let cancelled = false;
    setConfigLoading(true);
    setInheritedOffload(undefined);
    setKVCacheOffload(undefined);
    api.showModel(selectedModel)
      .then((info) => {
        if (cancelled) return;
        const mc = info.model_config;
        setActivationType(mc?.['activation-type'] ?? 'f32');
        setInheritedOffload(mc?.['kv-cache-offload'] ?? undefined);
        setGrammar(mc?.['sampling-parameters']?.grammar || null);
        setPrefillBatchSizeWhileGenerating(mc?.['prefill-batch-size-while-generating'] ?? undefined);
        setPhysicalBatchSize(mc?.['physical-batch-size'] ?? undefined);
        if (mc) {
          const nSeqMax = mc['nseq-max'] || 1;
          setCatalogConfig(mc);
          setContextWindow(mc['context-window'] || 8192);
          setPrefillBatchSize(mc['prefill-batch-size'] || DEFAULT_PREFILL_BATCH_SIZE);
          setNSeqMax(nSeqMax);
          setFlashAttention(mc['flash-attention'] || 'auto');
          setCacheType(mc['cache-type-k'] || mc['cache-type-v'] || '');
          setKVCacheMode(mc['kv-cache-mode'] || 'partitioned');
          setLoadMode(mc['load-mode'] || 'auto');
          setCacheMode(mc['incremental-cache'] ? 'imc' : 'none');
          setMoeMode(mc.moe?.mode || '');
          setMoeKeepTopN(mc.moe?.['keep-experts-top-n'] ?? 0);
        }

        // Store metadata for context info.
        setModelMetadata(info.metadata);
        setHasMtpHead(info.summary?.mtp_source === 'embedded');

        // Store the Go-calculated VRAM information for display.
        setModelVramInfo(info.vram || null);

        // Extract block_count for MoE layer slider range.
        if (info.metadata) {
          const blockKey = Object.keys(info.metadata).find(k => k.endsWith('.block_count'));
          setMoeBlockCount(blockKey ? parseInt(info.metadata[blockKey], 10) || 0 : 0);
        }

        setHydratedModelId(selectedModel);
      })
      .catch((err) => {
        if (!cancelled) setSessionError(err.message || 'Failed to load model config');
      })
      .finally(() => { if (!cancelled) setConfigLoading(false); });

    return () => { cancelled = true; };
  }, [selectedModel, hydratedModelId, setGrammar]);

  useEffect(() => {
    return () => {
      toolTestAbortRef.current?.();
    };
  }, []);

  const handlePullModel = () => {
    const url = hfModelUrl.trim();
    if (!url || isDownloading || session) return;

    prePullModelIdsRef.current = new Set(models?.data?.map((m) => m.id) || []);
    expectedFilenameRef.current = url.split('/').pop() || '';
    pendingAutoSelectRef.current = true;
    startDownload(url, hfProjUrl.trim() || undefined);
  };

  useEffect(() => {
    if (!pendingAutoSelectRef.current) return;

    if (download?.status === 'error') {
      pendingAutoSelectRef.current = false;
      return;
    }

    if (download?.status !== 'complete') return;

    const before = prePullModelIdsRef.current;
    const all = models?.data ?? [];
    const added = all.filter((m) => !before.has(m.id));
    const filename = expectedFilenameRef.current;

    const chosen =
      added.find((m) => filename && m.id.includes(filename)) ??
      added.find((m) => !m.id.includes('mmproj') && !m.id.includes('proj')) ??
      added[0] ??
      all.find((m) => filename && m.id.includes(filename));

    pendingAutoSelectRef.current = false;

    if (chosen) {
      setSelectedModel(chosen.id);
      setShowPullForm(false);
      setHfModelUrl('');
      setHfProjUrl('');
      setShowProjUrl(false);
    }

    clearDownload();
  }, [models, download?.status]);

  const handleCreateSession = async () => {
    if (!selectedModel) return;

    setSessionLoading(true);
    setSessionError('');

    try {
      // Build config with only user-changed values.
      const config: Record<string, any> = {};

      if (!catalogConfig || contextWindow !== (catalogConfig['context-window'] || 8192)) {
        config['context_window'] = contextWindow;
      }
      if (!catalogConfig || prefillBatchSize !== (catalogConfig['prefill-batch-size'] || DEFAULT_PREFILL_BATCH_SIZE)) {
        config['prefill_batch_size'] = prefillBatchSize;
      }
      if (prefillBatchSizeWhileGenerating !== undefined && prefillBatchSizeWhileGenerating > 0 &&
          (!catalogConfig || prefillBatchSizeWhileGenerating !== catalogConfig['prefill-batch-size-while-generating'])) {
        config['prefill_batch_size_while_generating'] = prefillBatchSizeWhileGenerating;
      }
      if (physicalBatchSize !== undefined && physicalBatchSize > 0 &&
          (!catalogConfig || physicalBatchSize !== catalogConfig['physical-batch-size'])) {
        config['physical_batch_size'] = physicalBatchSize;
      }
      if (!catalogConfig || nSeqMax !== (catalogConfig['nseq-max'] || 1)) {
        config['nseq_max'] = nSeqMax;
      }
      if (!catalogConfig || flashAttention !== (catalogConfig['flash-attention'] || 'auto')) {
        config['flash_attention'] = flashAttention;
      }
      if (!catalogConfig || activationType !== catalogConfig['activation-type']) {
        config['activation_type'] = activationType;
      }
      if (!catalogConfig || cacheType !== (catalogConfig['cache-type-k'] || '')) {
        config['cache_type_k'] = cacheType || 'f16';
        config['cache_type_v'] = cacheType || 'f16';
      }
      if (!catalogConfig || loadMode !== (catalogConfig['load-mode'] || 'auto')) {
        config['load_mode'] = loadMode;
      }
      if (!catalogConfig || kvCacheMode !== (catalogConfig['kv-cache-mode'] || 'partitioned')) {
        config['kv_cache_mode'] = kvCacheMode;
      }
      if (kvCacheOffload) {
        config['kv_cache_offload'] = kvCacheOffload;
      }
      const catalogCacheMode = catalogConfig?.['incremental-cache'] ? 'imc' : 'none';
      if (!catalogConfig || cacheMode !== catalogCacheMode) {
        config['incremental_cache'] = cacheMode === 'imc';
      }
      if (moeMode) {
        config['moe_mode'] = moeMode;
        if (moeMode === 'keep_top_n') {
          config['moe_keep_experts_top_n'] = moeKeepTopN;
        }
      }
      if (moeMode === 'custom' && tensorBuftOverrides.length > 0) {
        config['tensor_buft_overrides'] = tensorBuftOverrides;
      }
      // MTP nDraft override — only meaningful for targets with an MTP head.
      if (showMtpOverride && mtpNDraft != null) {
        config['draft_ndraft'] = mtpNDraft;
      }

      const resp = await api.createPlaygroundSession({
        model_id: selectedModel,
        template_mode: templateMode,
        template_name: templateMode === 'builtin' ? selectedTemplate : undefined,
        template_script: templateMode === 'custom' ? customScript : undefined,
        config: config as any,
      });
      setSession(resp);
      const effectiveLayout = resp.effective_config?.['kv_cache_mode'];
      if (effectiveLayout === 'partitioned' || effectiveLayout === 'shared') {
        setKVCacheMode(effectiveLayout);
      }
      setChatMessages([]);
    } catch (err: any) {
      setSessionError(err.message || 'Failed to load model');
    } finally {
      setSessionLoading(false);
    }
  };

  const handleUnloadSession = async () => {
    if (!session) return;

    // Abort any active streams first
    toolTestAbortRef.current?.();
    toolTestAbortRef.current = null;
    setToolTestRunning(false);

    try {
      await api.deletePlaygroundSession(session.session_id);
      setSession(null);
      setChatMessages([]);
    } catch (err: any) {
      setSessionError(err.message || 'Failed to unload model');
    }
  };

  const handleToolTest = useCallback(() => {
    if (!session || toolTestRunning) return;

    setToolTestRunning(true);
    setToolResult('');
    setToolCalls([]);

    let tools: any[];
    try {
      tools = JSON.parse(toolDefs);
    } catch {
      setToolResult('Invalid JSON in tool definitions');
      setToolTestRunning(false);
      return;
    }

    const messages: ChatMessage[] = [
      { role: 'user', content: toolPrompt },
    ];

    let fullContent = '';
    let collectedToolCalls: ChatToolCall[] = [];

    const abort = api.streamPlaygroundChat(
      {
        session_id: session.session_id,
        messages,
        tools,
        stream: true,
      },
      (data: ChatStreamResponse) => {
        const choice = data.choices?.[0];
        if (choice?.delta?.content) {
          fullContent += choice.delta.content;
        }
        if (choice?.delta?.tool_calls) {
          for (const tc of choice.delta.tool_calls) {
            const existing = collectedToolCalls.find(c => c.index === tc.index);
            if (existing) {
              if (tc.id && !existing.id) existing.id = tc.id;
              if (tc.type) existing.type = tc.type;
              if (tc.function?.name && !existing.function.name) existing.function.name = tc.function.name;
              if (tc.function?.arguments) {
                existing.function.arguments += tc.function.arguments;
              }
            } else {
              collectedToolCalls.push({
                id: tc.id || '',
                index: tc.index,
                type: tc.type || 'function',
                function: {
                  name: tc.function?.name || '',
                  arguments: tc.function?.arguments || '',
                },
              });
            }
          }
        }
        if (choice?.finish_reason === 'tool_calls') {
          setToolCalls([...collectedToolCalls]);
        }
      },
      (error: string) => {
        toolTestAbortRef.current = null;
        setToolResult(`Error: ${error}`);
        setToolTestRunning(false);
      },
      () => {
        toolTestAbortRef.current = null;
        setToolResult(fullContent);
        if (collectedToolCalls.length > 0) {
          setToolCalls([...collectedToolCalls]);
        }
        setToolTestRunning(false);
      }
    );
    toolTestAbortRef.current = abort;
  }, [session, toolTestRunning, toolDefs, toolPrompt]);

  // ── ChatPanel bridge for Basic Chat tab ─────────────────────────────
  const playgroundSampling = useMemo<SamplingParams>(() => ({
    maxTokens,
    maxReasoningTokens,
    temperature,
    topP,
    topK,
    minP,
    presencePenalty,
    repeatPenalty,
    repeatLastN,
    dryMultiplier,
    dryBase,
    dryAllowedLen: dryAllowedLength,
    dryPenaltyLast: dryPenaltyLastN,
    xtcProbability,
    xtcThreshold,
    xtcMinKeep,
    frequencyPenalty,
    enableThinking,
    reasoningEffort,
    includeUsage: true,
    logprobs: false,
    topLogprobs: 0,
    grammar,
    systemPrompt,
  }), [maxTokens, maxReasoningTokens, temperature, topP, topK, minP, presencePenalty, repeatPenalty, repeatLastN,
    dryMultiplier, dryBase, dryAllowedLength, dryPenaltyLastN, xtcProbability, xtcThreshold,
    xtcMinKeep, frequencyPenalty, enableThinking, reasoningEffort, grammar, systemPrompt]);

  const setPlaygroundSampling = useCallback((partial: Partial<SamplingParams>) => {
    if (partial.maxTokens !== undefined) setMaxTokens(partial.maxTokens);
    if (partial.maxReasoningTokens !== undefined) setMaxReasoningTokens(partial.maxReasoningTokens);
    if (partial.temperature !== undefined) setTemperature(partial.temperature);
    if (partial.topP !== undefined) setTopP(partial.topP);
    if (partial.topK !== undefined) setTopK(partial.topK);
    if (partial.minP !== undefined) setMinP(partial.minP);
    if (partial.presencePenalty !== undefined) setPresencePenalty(partial.presencePenalty);
    if (partial.repeatPenalty !== undefined) setRepeatPenalty(partial.repeatPenalty);
    if (partial.repeatLastN !== undefined) setRepeatLastN(partial.repeatLastN);
    if (partial.dryMultiplier !== undefined) setDryMultiplier(partial.dryMultiplier);
    if (partial.dryBase !== undefined) setDryBase(partial.dryBase);
    if (partial.dryAllowedLen !== undefined) setDryAllowedLength(partial.dryAllowedLen);
    if (partial.dryPenaltyLast !== undefined) setDryPenaltyLastN(partial.dryPenaltyLast);
    if (partial.xtcProbability !== undefined) setXtcProbability(partial.xtcProbability);
    if (partial.xtcThreshold !== undefined) setXtcThreshold(partial.xtcThreshold);
    if (partial.xtcMinKeep !== undefined) setXtcMinKeep(partial.xtcMinKeep);
    if (partial.frequencyPenalty !== undefined) setFrequencyPenalty(partial.frequencyPenalty);
    if (partial.enableThinking !== undefined) setEnableThinking(partial.enableThinking as 'true' | 'false');
    if (partial.reasoningEffort !== undefined) setReasoningEffort(partial.reasoningEffort as typeof reasoningEffort);
    if (partial.grammar !== undefined) setGrammar(partial.grammar);
    if (partial.systemPrompt !== undefined) setSystemPrompt(partial.systemPrompt);
  }, [setGrammar, setSystemPrompt]);

  const playgroundTransport = useCallback<StreamTransport>(({ messages, sampling, onMessage, onError, onComplete }) => {
    if (!session) {
      onError('No model loaded');
      return () => {};
    }
    return api.streamPlaygroundChat(
      {
        session_id: session.session_id,
        messages,
        stream: true,
        stream_options: { include_usage: sampling.includeUsage },
        temperature: sampling.temperature,
        top_p: sampling.topP,
        top_k: sampling.topK,
        min_p: sampling.minP,
        max_tokens: sampling.maxTokens,
        max_reasoning_tokens: sampling.maxReasoningTokens ?? undefined,
        repeat_penalty: sampling.repeatPenalty,
        repeat_last_n: sampling.repeatLastN,
        frequency_penalty: sampling.frequencyPenalty,
        presence_penalty: sampling.presencePenalty,
        dry_multiplier: sampling.dryMultiplier,
        dry_base: sampling.dryBase,
        dry_allowed_length: sampling.dryAllowedLen,
        dry_penalty_last_n: sampling.dryPenaltyLast,
        xtc_probability: sampling.xtcProbability,
        xtc_threshold: sampling.xtcThreshold,
        xtc_min_keep: sampling.xtcMinKeep,
        enable_thinking: (sampling.enableThinking || undefined) as 'true' | 'false' | undefined,
        reasoning_effort: (sampling.reasoningEffort || undefined) as PlaygroundChatRequest['reasoning_effort'],
        grammar: sampling.grammar ?? '',
        logprobs: sampling.logprobs,
        top_logprobs: sampling.topLogprobs,
      },
      onMessage,
      onError,
      onComplete,
    );
  }, [session]);

  const handlePlaygroundClear = useCallback(() => {
    setChatMessages([]);
  }, [setChatMessages]);

  return (
    <div className="playground-container">
      <div className="playground-header">
        <div className="playground-header-title">
          <h2>{mode === 'manual' ? 'Basic' : mode === 'sampling' ? 'Sampling' : 'Configuration'}</h2>
          <p className="playground-header-subtitle">
            {mode === 'manual'
              ? 'Verify a model performs the basic tasks it needs to — chat and tool calling — correctly.'
              : mode === 'sampling'
              ? 'Find the sampling parameters that produce the best quality and speed for a model.'
              : 'Find the runtime configuration that runs a model the fastest within your hardware limits.'}
          </p>
        </div>
      </div>

      <div className="playground-layout">
        {/* Left Sidebar: Model Config + Mode Selector */}
        <div className="playground-mode-selector">
          <div className="playground-model-config">
            <div className="form-group">
              <label>Model</label>
              <ModelSelector
                models={models?.data}
                selectedModel={showPullForm ? NEW_MODEL_VALUE : selectedModel}
                onSelect={(val) => {
                  if (val === NEW_MODEL_VALUE) {
                    setSelectedModel('');
                    setShowPullForm(true);
                  } else {
                    setSelectedModel(val);
                    setShowPullForm(false);
                  }
                }}
                disabled={!!session}
                extraItems={[{ id: NEW_MODEL_VALUE, label: 'New…' }]}
              />
            </div>

            {showPullForm && !session && (
              <div className="playground-pull-form">
                <div className="form-group">
                  <label>HuggingFace Model URL or Shorthand</label>
                  <input
                    type="text"
                    value={hfModelUrl}
                    onChange={(e) => setHfModelUrl(e.target.value)}
                    placeholder="owner/repo:Q4_K_M or org/repo/model.gguf"
                    disabled={isDownloading}
                  />
                </div>

                <button
                  type="button"
                  className="btn btn-secondary btn-small playground-pull-toggle"
                  onClick={() => setShowProjUrl((v) => !v)}
                  disabled={isDownloading}
                >
                  {showProjUrl ? '− Hide projection URL' : '+ Projection URL (optional)'}
                </button>

                {showProjUrl && (
                  <div className="form-group">
                    <label>Projection URL (vision/audio models)</label>
                    <input
                      type="text"
                      value={hfProjUrl}
                      onChange={(e) => setHfProjUrl(e.target.value)}
                      placeholder="org/repo/mmproj.gguf"
                      disabled={isDownloading}
                    />
                  </div>
                )}

                <div className="playground-pull-actions">
                  <button
                    className="btn btn-primary"
                    type="button"
                    onClick={handlePullModel}
                    disabled={isDownloading || !hfModelUrl.trim()}
                  >
                    {isDownloading ? 'Pulling…' : 'Pull'}
                  </button>
                  {isDownloading && (
                    <button className="btn btn-danger" type="button" onClick={cancelDownload}>
                      Cancel
                    </button>
                  )}
                  {download && download.status !== 'downloading' && (
                    <button className="btn" type="button" onClick={clearDownload}>
                      Clear
                    </button>
                  )}
                </div>

                {download && download.meta && (
                  <DownloadInfoTable meta={download.meta} />
                )}

                {download && download.progress && isDownloading && (
                  <DownloadProgressBar progress={download.progress} meta={download.meta} />
                )}

                {download && download.messages.length > 0 && (
                  <div className="status-box playground-pull-status">
                    {download.messages.map((msg, idx) => (
                      <div key={idx} className={`status-line ${msg.type}`}>
                        {msg.text}
                      </div>
                    ))}
                  </div>
                )}
              </div>
            )}

            <div className="form-group">
              <label htmlFor="pg-template-mode">Template Mode</label>
              <select
                id="pg-template-mode"
                value={templateMode}
                onChange={(e) => setTemplateMode(e.target.value as 'builtin' | 'custom')}
                disabled={!!session}
              >
                <option value="builtin">Builtin</option>
                <option value="custom">Custom</option>
              </select>
            </div>

            {templateMode === 'builtin' ? (
              <div className="form-group">
                <label htmlFor="pg-template">Template</label>
                <select
                  id="pg-template"
                  value={selectedTemplate}
                  onChange={(e) => setSelectedTemplate(e.target.value)}
                  disabled={!!session}
                >
                  <option value="">Auto (from catalog)</option>
                  {templates.map((t) => (
                    <option key={t.name} value={t.name}>
                      {t.name}
                    </option>
                  ))}
                </select>
              </div>
            ) : (
              <div className="form-group">
                <label htmlFor="pg-template-script">Template Script</label>
                <textarea
                  id="pg-template-script"
                  value={customScript}
                  onChange={(e) => setCustomScript(e.target.value)}
                  disabled={!!session}
                  rows={8}
                  className="playground-textarea"
                  placeholder="Paste Jinja template..."
                />
              </div>
            )}
          </div>

          {devicesInfo && (
            <div className="playground-system-info">
              {devicesInfo.gpuCount > 0 && (
                <span>
                  {devicesInfo.gpuCount} GPU{devicesInfo.gpuCount > 1 ? 's' : ''}{devicesInfo.gpuType ? ` (${devicesInfo.gpuType})` : ''}
                </span>
              )}
              {devicesInfo.gpuDevices.map((device) => (
                <span key={device.index}>
                  {device.name}: {device.description || device.name} ({device.hardware_type}, {device.backend})
                </span>
              ))}
              {devicesInfo.gpuVramBytes > 0 && (
                <span>Total VRAM: {formatBytes(devicesInfo.gpuVramBytes)}</span>
              )}
              {devicesInfo.ramBytes > 0 && (
                <span>System RAM: {formatBytes(devicesInfo.ramBytes)}</span>
              )}
            </div>
          )}

          {/* The screen is locked to its own mode (no cross-mode switches),
              but History stays available for the sweep screens. */}
          <button
            className={`playground-mode-btn ${playgroundMode !== 'history' ? 'active' : ''}`}
            onClick={() => setPlaygroundMode(mode === 'manual' ? 'manual' : 'automated')}
          >
            {mode === 'manual' ? 'Basic' : mode === 'sampling' ? 'Sampling' : 'Configuration'}
          </button>
          {/* Basic (manual) runs don't produce sweep history, so History is
              only offered on the Sampling and Configuration screens. */}
          {mode !== 'manual' && (
            <button
              className={`playground-mode-btn ${playgroundMode === 'history' ? 'active' : ''}`}
              onClick={() => setPlaygroundMode('history')}
            >
              History
            </button>
          )}
        </div>

        {playgroundMode === 'automated' && (
          <div className="playground-test" style={{ flex: 1 }}>
            <div className="playground-tab-content">
              <AutomatedTestingPanel
                session={session}
                catalogSampling={catalogConfig?.['sampling-parameters'] ?? null}
                isMoE={isMoE}
                gpuVramBytes={devicesInfo?.gpuVramBytes}
                lockSweep={mode === 'sampling' || mode === 'config'}
                sessionSeed={{
                  model_id: selectedModel,
                  template_mode: templateMode,
                  template_name: templateMode === 'builtin' ? selectedTemplate : undefined,
                  template_script: templateMode === 'custom' ? customScript : undefined,
                  base_config: {
                    context_window: contextWindow,
                    prefill_batch_size: prefillBatchSize,
                    prefill_batch_size_while_generating: prefillBatchSizeWhileGenerating,
                    physical_batch_size: physicalBatchSize,
                    nseq_max: nSeqMax,
                    flash_attention: flashAttention,
                    activation_type: activationType,
                    cache_type_k: cacheType || undefined,
                    cache_type_v: cacheType || undefined,
                    kv_cache_mode: kvCacheMode,
                    kv_cache_offload: kvCacheOffload,
                    load_mode: loadMode,
                    incremental_cache: cacheMode === 'imc',
                    moe_mode: moeMode || undefined,
                    moe_keep_experts_top_n: moeMode === 'keep_top_n' ? moeKeepTopN : undefined,
                    tensor_buft_overrides: moeMode === 'custom' && tensorBuftOverrides.length > 0 ? tensorBuftOverrides : undefined,
                    draft_ndraft: showMtpOverride && mtpNDraft != null ? mtpNDraft : undefined,
                  },
                }}
              />
            </div>
          </div>
        )}

        {playgroundMode === 'history' && (
          <div className="playground-test" style={{ flex: 1 }}>
            <div className="playground-tab-content">
              {/* Scope history to the current Testing screen's sweep type. */}
              <PlaygroundHistory filterMode={mode === 'sampling' || mode === 'config' ? mode : undefined} />
            </div>
          </div>
        )}

        {playgroundMode === 'manual' && (
        <>
        {/* Setup Panel */}
        <div className="playground-setup">
          <h3>Setup</h3>

          {isMoE && !session && devicesInfo && (
            <div className="playground-moe-guide">
              <div className="playground-moe-guide-header">
                <span className="playground-moe-guide-icon">🧩</span>
                <span>Mixture of Experts Model Detected</span>
              </div>
              <div className="playground-moe-guide-body">
                <div className="playground-moe-guide-hw">
                  <strong>Your Hardware:</strong> {devicesInfo.gpuType || 'GPU'} — {formatBytes(devicesInfo.gpuVramBytes)} VRAM, {formatBytes(devicesInfo.ramBytes)} RAM
                </div>
              </div>
            </div>
          )}

          <h4>Configuration</h4>
          <div className="playground-config-grid-fluid">
            <div className="form-group">
              <FieldLabel htmlFor="pg-context-window" tooltipKey="contextWindow">Context Window</FieldLabel>
              <input
                id="pg-context-window"
                type="number"
                value={contextWindow}
                onChange={(e) => setContextWindow(Number(e.target.value))}
                disabled={!!session}
                max={contextInfo?.max}
              />
              {contextInfo && contextInfo.hasRoPE && (
                <div style={{ fontSize: '11px', color: 'var(--color-gray-500)', marginTop: 2 }}>
                  {formatContextHint(contextInfo)}
                </div>
              )}
            </div>
            <div className="form-group">
              <FieldLabel htmlFor="pg-prefill-batch-size" tooltipKey="prefillBatchSize">Prefill Batch Size</FieldLabel>
              <input
                id="pg-prefill-batch-size"
                type="number"
                value={prefillBatchSize}
                onChange={(e) => setPrefillBatchSize(Number(e.target.value))}
                min={1}
                disabled={!!session}
              />
            </div>
            <div className="form-group">
              <FieldLabel htmlFor="pg-prefill-batch-size-while-generating" tooltipKey="prefillBatchSizeWhileGenerating">Prefill Batch Size While Generating</FieldLabel>
              <input
                id="pg-prefill-batch-size-while-generating"
                type="number"
                value={prefillBatchSizeWhileGenerating ?? ''}
                placeholder="Follow Prefill Batch Size"
                onChange={(e) => {
                  const value = e.target.valueAsNumber;
                  setPrefillBatchSizeWhileGenerating(Number.isInteger(value) && value > 0 ? value : undefined);
                }}
                min={1}
                step={1}
                disabled={!!session}
              />
            </div>
            <div className="form-group">
              <FieldLabel htmlFor="pg-physical-batch-size" tooltipKey="physicalBatchSize">Physical Batch Size</FieldLabel>
              <input
                id="pg-physical-batch-size"
                type="number"
                value={physicalBatchSize ?? ''}
                placeholder="Auto"
                onChange={(e) => {
                  const value = e.target.valueAsNumber;
                  setPhysicalBatchSize(Number.isInteger(value) && value > 0 ? value : undefined);
                }}
                min={1}
                step={1}
                disabled={!!session}
              />
            </div>
            <div className="form-group">
              <FieldLabel htmlFor="pg-nseqmax" tooltipKey="nSeqMax">NSeqMax</FieldLabel>
              <input
                id="pg-nseqmax"
                type="number"
                value={nSeqMax}
                onChange={(e) => setNSeqMax(Number(e.target.value))}
                min={1}
                disabled={!!session}
              />
            </div>
            <div className="form-group">
              <FieldLabel htmlFor="pg-flash-attn" tooltipKey="flashAttention">Flash Attention</FieldLabel>
              <select
                id="pg-flash-attn"
                value={flashAttention}
                onChange={(e) => setFlashAttention(e.target.value)}
                disabled={!!session}
              >
                <option value="auto">Auto</option>
                <option value="enabled">Enabled</option>
                <option value="disabled">Disabled</option>
              </select>
            </div>
            <div className="form-group">
              <FieldLabel htmlFor="pg-activation-type" tooltipKey="activationType">Activation Precision</FieldLabel>
              <select
                id="pg-activation-type"
                value={activationType}
                onChange={(e) => setActivationType(e.target.value as ActivationType)}
                disabled={!!session}
              >
                <option value="f32">F32 (default)</option>
                <option value="bf16">BF16 (experimental)</option>
              </select>
            </div>
            <div className="form-group">
              <FieldLabel htmlFor="pg-cache-type" tooltipKey="cacheType">KV Cache Type</FieldLabel>
              <select
                id="pg-cache-type"
                value={cacheType}
                onChange={(e) => setCacheType(e.target.value)}
                disabled={!!session}
              >
                <option value="">Default (f16)</option>
                <option value="f16">f16</option>
                <option value="f8_e4m3">f8_e4m3 (FP8)</option>
                <option value="q8_0">q8_0</option>
                <option value="q4_0">q4_0</option>
              </select>
            </div>
            <div className="form-group">
              <FieldLabel htmlFor="pg-kv-cache-mode" tooltipKey="kvCacheMode">KV Cache Layout</FieldLabel>
              <select
                id="pg-kv-cache-mode"
                value={kvCacheMode}
                onChange={(e) => setKVCacheMode(e.target.value as KVCacheMode)}
                disabled={!!session}
              >
                <option value="partitioned">Partitioned (default)</option>
                <option value="shared">Shared</option>
              </select>
            </div>
            <KVCacheOffloadFields
              variant="playground"
              value={session?.effective_config?.kv_cache_offload ?? kvCacheOffload ?? inheritedOffload}
              disabled={!!session || configLoading}
              onChange={next => {
                const unchanged = next.enabled === (inheritedOffload?.enabled ?? false) &&
                  next.directory === (inheritedOffload?.directory ?? '');
                setKVCacheOffload(unchanged ? undefined : next);
              }}
            />
            <div className="form-group">
              <FieldLabel htmlFor="pg-load-mode" tooltipKey="loadMode">Load Mode</FieldLabel>
              <select
                id="pg-load-mode"
                value={loadMode}
                onChange={(e) => setLoadMode(e.target.value as ModelLoadMode)}
                disabled={!!session}
              >
                <option value="auto">auto (default)</option>
                <option value="mmap">mmap</option>
                <option value="none">none</option>
                <option value="mlock">mlock</option>
                <option value="mmap+mlock">mmap+mlock</option>
                <option value="direct-io">direct-io</option>
              </select>
            </div>
            <div className="form-group">
              <FieldLabel tooltipKey="cacheMode">Cache Mode</FieldLabel>
              <select
                value={cacheMode}
                onChange={(e) => setCacheMode(e.target.value)}
                disabled={!!session}
              >
                <option value="none">None</option>
                <option value="imc">IMC (Incremental)</option>
              </select>
            </div>
            {isMoE && (
              <div className="form-group">
                <FieldLabel htmlFor="pg-moe-mode" tooltipKey="moeMode">Expert Strategy</FieldLabel>
                <select
                  id="pg-moe-mode"
                  value={moeMode}
                  onChange={(e) => setMoeMode(e.target.value)}
                  disabled={!!session}
                >
                  {MOE_STRATEGY_OPTIONS.map(opt => (
                    <option key={opt.value} value={opt.value}>{opt.label}</option>
                  ))}
                </select>
              </div>
            )}
            {isMoE && moeMode === 'keep_top_n' && (
              <div className="form-group">
                <FieldLabel htmlFor="pg-moe-topn" tooltipKey="moeKeepExpertsTopN">GPU Expert Layers ({moeKeepTopN} of {moeBlockCount || '?'} — more = faster, more VRAM)</FieldLabel>
                <input
                  id="pg-moe-topn"
                  type="range"
                  value={moeKeepTopN}
                  onChange={(e) => setMoeKeepTopN(Number(e.target.value))}
                  min={0}
                  max={moeBlockCount || 64}
                  disabled={!!session}
                />
              </div>
            )}
            {showMtpOverride && (
              <div className="form-group">
                <FieldLabel htmlFor="pg-mtp-ndraft" tooltipKey="mtpNDraft">⚡ MTP Draft Tokens</FieldLabel>
                <input
                  id="pg-mtp-ndraft"
                  type="number"
                  value={mtpNDraft ?? ''}
                  placeholder="4 (default)"
                  onChange={(e) => setMtpNDraft(e.target.value === '' ? null : Number(e.target.value))}
                  min={1}
                  max={20}
                  disabled={!!session}
                />
              </div>
            )}
          </div>
          {isMoE && (moeMode === 'experts_cpu' || moeMode === 'keep_top_n') && (
            <div className="playground-moe-tips" style={{ fontSize: '0.85em', color: 'var(--color-text-secondary, #aaa)', padding: '0 0 8px', lineHeight: 1.4 }}>
              💡 {PARAM_TOOLTIPS.moeTipBatch} {PARAM_TOOLTIPS.moeTipFlashAttention}
            </div>
          )}

          {isMoE && moeMode === 'custom' && (
            <div className="playground-moe-custom">
              <div className="form-group">
                <label>Tensor Buffer Overrides</label>
                <p style={{ fontSize: '0.8em', color: 'var(--color-text-secondary, #aaa)', margin: '0 0 8px' }}>
                  Select which tensors to offload to CPU. These are applied as tensor-buft-overrides.
                </p>
              </div>

              <div className="playground-moe-shortcuts">
                <label className="playground-moe-shortcut">
                  <input
                    type="checkbox"
                    checked={tensorBuftOverrides.includes('moe-experts')}
                    onChange={(e) => {
                      setTensorBuftOverrides(prev =>
                        e.target.checked
                          ? [...prev.filter(s => s !== 'moe-experts'), 'moe-experts']
                          : prev.filter(s => s !== 'moe-experts')
                      );
                    }}
                    disabled={!!session}
                  />
                  All expert FFN tensors → CPU
                  <span className="playground-moe-shortcut-hint">moe-experts</span>
                </label>

                <label className="playground-moe-shortcut">
                  <input
                    type="checkbox"
                    checked={tensorBuftOverrides.includes('all-ffn')}
                    onChange={(e) => {
                      setTensorBuftOverrides(prev =>
                        e.target.checked
                          ? [...prev.filter(s => s !== 'all-ffn'), 'all-ffn']
                          : prev.filter(s => s !== 'all-ffn')
                      );
                    }}
                    disabled={!!session}
                  />
                  All FFN tensors → CPU
                  <span className="playground-moe-shortcut-hint">all-ffn</span>
                </label>
              </div>

              {moeBlockCount > 0 && (
                <div className="form-group" style={{ marginTop: 8 }}>
                  <label>Block-Specific Overrides</label>
                  <div style={{ display: 'flex', gap: 6, alignItems: 'center', flexWrap: 'wrap' }}>
                    <select
                      id="pg-moe-block-select"
                      disabled={!!session}
                      defaultValue=""
                      onChange={(e) => {
                        const val = e.target.value;
                        if (!val) return;
                        setTensorBuftOverrides(prev => prev.includes(val) ? prev : [...prev, val]);
                        e.target.value = '';
                      }}
                    >
                      <option value="">Add block override…</option>
                      {Array.from({ length: moeBlockCount }, (_, i) => (
                        <option key={i} value={`moe-experts:block:${i}`}>
                          Block {i} expert tensors → CPU
                        </option>
                      ))}
                      {Array.from({ length: moeBlockCount }, (_, i) => (
                        <option key={`block-${i}`} value={`block:${i}`}>
                          Block {i} (all tensors) → CPU
                        </option>
                      ))}
                    </select>
                  </div>
                </div>
              )}

              {tensorBuftOverrides.length > 0 && (
                <div className="playground-moe-overrides-list">
                  {tensorBuftOverrides.map((override, i) => (
                    <div key={i} className="playground-moe-override-item">
                      <code>{override}</code>
                      <button
                        type="button"
                        className="playground-moe-override-remove"
                        onClick={() => setTensorBuftOverrides(prev => prev.filter((_, j) => j !== i))}
                        disabled={!!session}
                        title="Remove"
                      >
                        ×
                      </button>
                    </div>
                  ))}
                </div>
              )}

              <div className="form-group" style={{ marginTop: 8 }}>
                <label htmlFor="pg-moe-raw-override">Custom Pattern (regex)</label>
                <div style={{ display: 'flex', gap: 6 }}>
                  <input
                    id="pg-moe-raw-override"
                    type="text"
                    placeholder="e.g., blk\.5\.ffn_.*"
                    disabled={!!session}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') {
                        const val = (e.target as HTMLInputElement).value.trim();
                        if (val) {
                          setTensorBuftOverrides(prev => prev.includes(val) ? prev : [...prev, val]);
                          (e.target as HTMLInputElement).value = '';
                        }
                      }
                    }}
                  />
                </div>
              </div>
            </div>
          )}

          <div className="playground-session-controls">
            {!session ? (
              <button
                className="btn btn-primary"
                onClick={handleCreateSession}
                disabled={!selectedModel || sessionLoading || configLoading}
              >
                {sessionLoading ? 'Loading Model...' : configLoading ? 'Loading Config...' : 'Load Model'}
              </button>
            ) : (
              <button className="btn btn-danger" onClick={handleUnloadSession}>
                Unload Model
              </button>
            )}
          </div>

          {sessionError && <div className="playground-error">{sessionError}</div>}

          {session && (
            <div className="playground-session-info">
              <strong>Status:</strong> {session.status}
              {session.effective_config && (
                <div className="playground-effective-config">
                  <strong>Effective Config:</strong>
                  <div className="playground-config-grid">
                    {Object.entries(session.effective_config).map(([key, value]) => (
                      <div key={key} className="playground-config-item">
                        <span className="playground-config-key">{key}:</span>{' '}
                        <span className="playground-config-value">{typeof value === 'object' ? JSON.stringify(value) : String(value)}</span>
                      </div>
                    ))}
                  </div>
                </div>
              )}
            </div>
          )}
        </div>

        {/* Test Panel */}
        <div className="playground-test">
          <div className="playground-tabs" role="tablist">
            <button
              role="tab"
              id="tab-chat"
              aria-selected={activeTab === 'chat'}
              aria-controls="tabpanel-chat"
              className={`playground-tab ${activeTab === 'chat' ? 'active' : ''}`}
              onClick={() => setActiveTab('chat')}
            >
              Basic Chat
            </button>
            <button
              role="tab"
              id="tab-tools"
              aria-selected={activeTab === 'tools'}
              aria-controls="tabpanel-tools"
              className={`playground-tab ${activeTab === 'tools' ? 'active' : ''}`}
              onClick={() => setActiveTab('tools')}
            >
              Tool Calling Test
            </button>
          </div>

          <div className="playground-tab-content">
            {activeTab === 'chat' && (
              <div role="tabpanel" id="tabpanel-chat" aria-labelledby="tab-chat" className="playground-chat">
                <ChatPanel
                  messages={chatMessages}
                  setMessages={setChatMessages}
                  onClear={handlePlaygroundClear}
                  sampling={playgroundSampling}
                  setSampling={setPlaygroundSampling}
                  modelBaseline={null}
                  transport={playgroundTransport}
                  modelVRAM={modelVramInfo}
                  isMoE={isMoE}
                  disabled={!session}
                  disabledPlaceholder={session ? 'Start chatting with the loaded model' : 'Load a model to start chatting'}
                  inputCapabilities={session?.input_capabilities ?? null}
                  headerLeft={<h2>Basic Chat</h2>}
                />
              </div>
            )}

            {activeTab === 'tools' && (
              <div role="tabpanel" id="tabpanel-tools" aria-labelledby="tab-tools" className="playground-tools">
                <div className="form-group">
                  <label>Tool Definitions (JSON)</label>
                  <textarea
                    value={toolDefs}
                    onChange={(e) => setToolDefs(e.target.value)}
                    rows={12}
                    className="playground-textarea monospace"
                  />
                </div>

                <div className="form-group">
                  <label>Test Prompt</label>
                  <input
                    type="text"
                    value={toolPrompt}
                    onChange={(e) => setToolPrompt(e.target.value)}
                  />
                </div>

                <button
                  className="btn btn-primary"
                  onClick={handleToolTest}
                  disabled={!session || toolTestRunning}
                >
                  {toolTestRunning ? 'Running...' : 'Run Test'}
                </button>

                {(toolCalls.length > 0 || toolResult) && (
                  <div className="playground-tool-results">
                    <h4>Results</h4>
                    {toolCalls.length > 0 ? (
                      <div className="playground-tool-pass">
                        <span className="playground-badge success">PASS</span>
                        Model emitted {toolCalls.length} tool call(s)
                        {toolCalls.map((tc, i) => (
                          <div key={i} className="playground-tool-call">
                            <strong>{tc.function.name}</strong>
                            <pre>{tc.function.arguments}</pre>
                            {tc.id && <small>ID: {tc.id}</small>}
                          </div>
                        ))}
                      </div>
                    ) : (
                      <div className="playground-tool-fail">
                        <span className="playground-badge fail">NO TOOL CALLS</span>
                        <pre>{toolResult}</pre>
                      </div>
                    )}
                  </div>
                )}
              </div>
            )}

          </div>
        </div>
        </>
        )}
      </div>
    </div>
  );
}
