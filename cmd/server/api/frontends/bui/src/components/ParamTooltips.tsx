import { useRef, useCallback, type ReactNode } from 'react';

export const PARAM_TOOLTIPS = {
  // Model summary
  summaryText: 'Whether Kronk classifies this as a text-input model rather than a dedicated speech-generation model.',
  summaryImages: 'Image input capability reported by Kronk from model metadata and projection availability. This does not verify the native runtime can load the model.',
  summaryAudio: 'Audio input capability reported by Kronk from model metadata and projection availability. Unknown means the required facts are unavailable.',
  summaryVideo: 'Video input capability reported by Kronk from model metadata and projection availability. Unknown means the required facts are unavailable.',
  summaryTooling: 'Kronk currently infers tool-calling capability for chat models from the presence of a chat template. This is not a guarantee that every tool format is supported.',
  summaryReasoning: 'Kronk currently infers reasoning capability for chat models from the presence of a chat template. Model-specific reasoning behavior may differ.',
  summaryContext: 'The resolved context window for the selected model or configuration profile. Unknown means its load configuration has not been resolved.',
  summaryYarn: 'Reports configured YaRN scaling and the configured context window, not a guaranteed model maximum. RoPE metadata alone does not establish a supported extension limit.',
  summaryDraftSource: 'Draft weights declared as embedded in the target model or supplied by a separate companion file. A declared source does not prove runtime support or that speculative decoding will activate.',
  summarySpeculation: 'Auto prefers a configured classic draft, then companion or embedded MTP, then the selected DFlash2 or DSpark companion. Disabled uses the target alone. Classic, mtp, dflash2, and dspark require their respective drafter. Unsupported requests can fall back to target-only generation.',
  summaryActivation: 'Dense uses the feed-forward weights on every token. MoE routes each token to a subset of experts. This is independent of sequence processing.',
  summarySequence: 'Attention-only, hybrid attention/recurrent, or recurrent sequence processing, independently of Dense or MoE parameter activation.',

  // Fine-tuning
  trainingWorkflowID: 'Workflow identifier returned when a training job is submitted. Use it together with the run ID to retrieve that exact execution.',
  trainingRunID: 'Run identifier returned when a training job is submitted. This selects one execution of the workflow, not its latest run.',
  fineTuningInputKind: 'Start with a source document to prepare examples, or use an already prepared JSONL dataset to enter training directly.',
  fineTuningSource: 'A PDF, DOCX, Markdown, or text document containing the source material used to create grounded training examples. The server enforces the upload size limit.',
  fineTuningDataset: 'A training-ready JSONL file containing validated prompt, target, and evidence records. Use this directly when dataset preparation is already complete.',
  fineTuningDestination: 'Create a named reusable dataset or add records from a new document to an existing dataset. Existing documents are not prepared again.',
  fineTuningDatasetName: 'Name for a reusable collection of prepared examples. Each update saves a new version while retaining previous versions.',
  fineTuningDatasetVersion: 'Saved dataset version to download as JSONL. Earlier versions remain available after documents are added or removed.',
  fineTuningGoal: 'The kind of behavior the prepared examples should teach: answering questions, assigning categories, predicting numbers, or generating text.',
  fineTuningPreparationModel: 'The installed catalog chat model used to generate and verify preparation examples. It does not select the base model for adapter training.',
  fineTuningModel: 'The installed model used to generate and verify preparation examples, and later selected as the base model for fine-tuning.',
  fineTuningPreviewCount: 'Number of examples generated for review before building the full dataset. Choose between 1 and 5. Accepting the preview continues preparation, not training.',
  fineTuningMaxQuestions: 'Maximum records saved from this document. A record is one saved input and expected output, including reviewed and evaluation records. Choose Unlimited or set a positive whole-number limit. Grounding and verification may yield fewer records. Applies to every preparation goal; existing dataset records are unchanged.',
  fineTuningPageStart: 'First PDF page to process, starting at 1. Use PDF viewer page numbers, not printed labels. Choose a page range and set both bounds to restrict extraction, preview, and generation, or choose the whole document.',
  fineTuningPageEnd: 'Last PDF page to process, inclusive. Must be at or after the first page. Pages outside the range are not converted into training evidence. The uploaded PDF is unchanged.',
  fineTuningDatasetInstructions: 'Instructions that guide which source-grounded examples are created, including their audience, topic emphasis, question style, and answer detail.',
  fineTuningPrompt: 'The instruction or question presented to the model in one training example.',
  fineTuningTarget: 'The expected model response, grounded in the source evidence for this training example.',
  fineTuningTrainingMethod: 'Parameter-efficient training method applied to the frozen base model. LoRA learns small low-rank adapter matrices instead of rewriting the base weights.',
  fineTuningMaximumEpochs: 'Maximum number of complete passes over the training split. The checkpoint with the lowest validation loss is selected.',
  fineTuningBatchSize: 'Number of training examples included in each optimizer update.',
  fineTuningLearningRate: 'Step size used by Adaptive Moment Estimation when updating the LoRA adapter weights.',
  fineTuningLoRARank: 'Dimension of the trainable low-rank matrices. Higher ranks provide more adapter capacity while using more memory.',
  fineTuningSequenceLimit: 'Maximum tokens allowed in one complete training example. This value comes from the installed model GGUF.',
  fineTuningCheckpointSelection: 'Rule used to choose the final adapter checkpoint after evaluating validation loss at the end of each epoch.',
  fineTuningOutputAdapter: 'Format and precision of the llama.cpp-compatible LoRA adapter produced after evaluation succeeds.',
  fineTuningOptimizer: 'Algorithm used to update trainable LoRA weights from answer-token loss.',
  fineTuningWeightDecay: 'Regularization applied by Adaptive Moment Estimation to discourage unnecessarily large adapter weights.',
  fineTuningLoRAAlpha: 'LoRA scaling numerator. Together with rank and adapter scale, this controls the adapter contribution during training.',
  fineTuningEarlyStoppingPatience: 'Number of consecutive epochs without enough validation improvement before training stops early. Zero disables early stopping.',
  fineTuningLoRAScale: 'Multiplier applied to every LoRA update before it is combined with the frozen base weight.',
  fineTuningTargetModules: 'Transformer projections that receive LoRA adapters in every model layer.',
  fineTuningBaseWeights: 'The original Gemma weights remain unchanged; only the LoRA adapter matrices are trained.',
  fineTuningLoss: 'Cross-entropy is calculated only for answer tokens. Prompt and padding tokens do not contribute to training loss.',
  fineTuningShuffleSeed: 'Fixed seed used to reproduce adapter initialization and training-example order.',
  fineTuningOversizedExamples: 'Examples beyond the model context limit are rejected instead of silently truncated.',
  fineTuningBatchPadding: 'Examples in a batch are padded to power-of-two sequence buckets. Padding tokens are excluded from loss.',

  // Sampling – Generation
  temperature: 'Scales the probability distribution to control randomness. Lower values (e.g. 0.2) make output more focused and deterministic; higher values (e.g. 1.5) increase variety and creativity. Leave empty to use the model default.',
  top_p: 'Nucleus sampling — samples only from the smallest set of tokens whose cumulative probability reaches this value. Lower values (e.g. 0.5) focus on the most likely tokens; 1.0 effectively disables top-p filtering. Works alongside temperature.',
  top_k: 'Limits sampling to the top K most probable tokens at each step. Lower values (e.g. 10) make output more predictable; higher values allow more variety. Set very high to approximate no limit. Leave empty to use the model default.',
  min_p: 'Filters out tokens whose probability is below this fraction of the top token\'s probability. For example, 0.05 removes tokens less than 5% as likely as the best choice. Higher = stricter filtering. 0 disables.',

  // Sampling – Repetition Control
  repeat_penalty: 'Penalizes tokens that appeared in the recent context window (controlled by Repeat Last N). Values above 1.0 discourage repetition; 1.0 means no penalty. Typical range is 1.0–1.3. Too high can make text incoherent.',
  repeat_last_n: 'How many recent tokens to check when applying the repeat penalty. Larger values look further back for repetitions. To disable repetition penalties, set Repeat Penalty to 1.0 instead.',
  frequency_penalty: 'Reduces the likelihood of a token proportional to how many times it has appeared. Positive values discourage overused tokens; negative values encourage them. Common range: -2.0 to 2.0. 0 disables.',
  presence_penalty: 'Applies a flat penalty to any token that has appeared at all, regardless of how often. Positive values encourage the model to use new tokens; negative values favor staying on existing ones. 0 disables.',

  // Sampling – DRY Sampler
  dry_multiplier: 'Strength of the DRY (Don\'t Repeat Yourself) anti-repetition penalty. Higher values more aggressively penalize repeated n-gram patterns. Leave empty to use the model default.',
  dry_base: 'Base for exponential DRY penalty growth. Higher values make the penalty increase faster for longer repeated sequences. Typical values are 1.5–2.0.',
  dry_allowed_length: 'Minimum n-gram length that DRY penalizes. Repeats of length ≥ this value are penalized; shorter repeats are ignored. Useful for allowing common short phrases. Higher values are more lenient.',
  dry_penalty_last_n: 'How many recent tokens DRY examines when looking for repeated patterns. Larger values detect repetitions from further back. 0 means use the full context.',

  // Sampling – XTC Sampler
  xtc_probability: 'Chance of enabling XTC (eXtreme Token Culling) on each token sampling step. When active, XTC removes very high-probability ("obvious") tokens to increase variety. 0 disables XTC entirely, 1 always applies it.',
  xtc_threshold: 'Probability cutoff for XTC culling. When XTC is active, tokens with probability ≥ this threshold are candidates for removal (with safeguards to keep output coherent). Lower thresholds make XTC more aggressive.',
  xtc_min_keep: 'Minimum number of token candidates to keep after XTC culling, preventing over-aggressive filtering. Ensures at least this many choices remain available.',

  // Sampling – Generation limit
  max_tokens: 'Maximum number of tokens (word-pieces) to generate. Rule of thumb: 1 token ≈ 0.75 words in English. Output may stop earlier on end-of-sequence or when the context window is full. Higher values allow longer answers but take more time.',
  max_reasoning_tokens: 'Limits reasoning across the response. At the limit, the model can continue with an answer or tool call. Leave blank to use the model default or enter 0 for no separate limit. Max Tokens still applies.',

  // Sampling – Reasoning
  enable_thinking: 'Enables reasoning/thinking mode in the prompt template (model-dependent). May improve accuracy on complex tasks but increases token usage and latency. Some models ignore this or keep reasoning internal.',
  reasoning_effort: 'Requested reasoning level (model/provider dependent): none, minimal, low, medium, high. When omitted, the model template chooses its default. Higher effort may produce more thorough reasoning but uses more tokens and time. Unsupported models ignore this.',

  // Config sweep
  physicalBatchSize: 'Requested physical micro-batch size for decoding, separate from the prefill token budget. Leave unset for automatic sizing. Correctness constraints may raise or cap this request; effective_nbatch and effective_nubatch are derived runtime sizes, not overrides.',
  prefillBatchSize: 'Maximum prompt tokens contributed by the current prefill owner in one decode iteration. Larger values can reach generation in fewer calls but increase compute-buffer memory and make each call longer for other active slots.',
  prefillBatchSizeWhileGenerating: 'Maximum tokens per text prefill or text-only IMC preparation chunk while another slot is generating. Leave unset to follow Prefill Batch Size. Positive values are capped by Prefill Batch Size. Smaller chunks may shorten streaming pauses but increase time to first token. Native batch capacities, media chunks, and IMC snapshot/restore work are unchanged.',
  contextWindow: 'Maximum number of tokens (input + output combined) the model can handle at once. Larger windows support longer conversations but increase VRAM usage proportionally via the KV cache. Models with RoPE can extend beyond native context using YaRN (up to ~4× recommended).',
  nSeqMax: 'Maximum number of concurrent request slots. Each slot handles one user request simultaneously. More slots allow greater concurrency and increase aggregate KV cache capacity; KV Cache Layout determines whether that capacity is partitioned or shared.',
  flashAttention: 'Optimized attention algorithm that reduces VRAM usage and can improve speed. "Enabled" forces it on, "Disabled" forces it off, "Auto" lets the server decide based on model compatibility.',
  activationType: 'Requested precision for intermediate calculations. F32 is the default. BF16 can change answers and falls back to F32 when unsupported. This does not change the KV cache.',
  cacheType: 'KV cache precision. f16 = 16-bit float, f8_e4m3 = 8-bit float (FP8, distinct from q8_0), q8_0 = blockwise 8-bit integer quantization, q4_0 = 4-bit quantization. Lower precision reduces cache memory but can affect quality. FP8 requires model/backend support; see the manual for restrictions. Automatic tuning does not select FP8.',
  kvCacheMode: 'KV cache layout. Partitioned (default) gives each request slot a dedicated partition; Shared uses a common pool across slots. Requests remain isolated in both layouts, and per-request context limits are unchanged. Performance depends on the model and workload; neither layout is universally faster.',
  kvCacheOffload: 'Back the KV cache with files on disk. Off by default. Only supported sparse models on Linux and macOS can use this option. Cached pages can still use RAM.',
  kvCacheOffloadDirectory: 'Directory on the server for KV cache files. Leave blank to use <Kronk base>/kv-cache-offload. Disabling offload keeps this path but ignores it.',
  kvCacheOffloadBytes: 'Estimated space for KV cache files on disk. This is not a measure of RAM saved; cached pages can still use RAM.',
  cacheMode: 'Caching strategy. None = clears KV state after each request. IMC (Incremental Message Cache) = keeps the conversation\'s KV state in a dedicated slot for fast multi-turn follow-ups.',

  // MoE configuration
  moeMode: 'How to distribute expert weights between GPU and CPU. "Recommended" auto-detects the best option for your hardware. "Save GPU Memory" moves experts to CPU (most common for consumer GPUs). "Maximum Speed" keeps everything on GPU (requires very large VRAM; exact need depends on model, quantization, context, and slots). "Balanced" lets you choose how many layers stay on GPU.',
  moeKeepExpertsTopN: 'Slide right for more speed (keeps more expert layers on GPU), slide left to save VRAM (offloads to CPU). The highest-numbered layers stay on GPU first. 0 = all experts on CPU.',
  moeCacheSize: 'Experimental GPU cache for MoE expert weights kept in host memory. 0 leaves it disabled. The byte budget is per context and shared across GPUs; original host weights remain. Intended for small-batch generation. Ignored for non-MoE models; tensor parallelism is unsupported.',
  moeCacheCPUShare: 'Fraction of eligible expert-cache misses computed on CPU instead of uploaded once the cache is full, from 0 to 1 (default 0). Requires an active MoE expert cache. This does not reduce the GPU cache budget or memory reservation. Benchmark before assuming a speedup.',
  moeTipBatch: 'For MoE models with CPU experts, a Prefill Batch Size of at least 4096 is recommended for optimal prompt processing speed.',
  moeTipFlashAttention: 'Flash Attention is strongly recommended for MoE models — it significantly reduces VRAM usage and improves performance.',
  moeTipComputeBuffer: 'A larger Prefill Batch Size increases compute buffer VRAM usage. Monitor with the VRAM calculator when tuning it.',
  availableVRAM: 'Total GPU VRAM available (in GiB). When set, config candidates estimated to exceed this are auto-skipped before the sweep runs. Set to 0 or leave empty to disable VRAM filtering.',

  // NUMA / model loading (Phase F2/F3)
  loadMode: 'Controls how model weights are loaded. auto uses mmap when every selected device supports it and otherwise uses ordinary loading; mmap forces memory mapping; none disables it; mlock requests resident pages without forcing mmap; mmap+mlock combines both behaviors; direct-io bypasses the OS page cache where supported.',
  numa: 'NUMA (Non-Uniform Memory Access) strategy for multi-socket systems. "distribute" spreads memory across NUMA nodes (recommended for MoE CPU-expert setups). "isolate" pins to one node. "numactl" defers to system numactl. "mirror" mirrors across nodes. Leave empty to disable.',

  // ── Shared VRAM / Config tooltips ──────────────────────────────────────────
  // These are used by both the VRAM Calculator and the Model Playground /
  // Chat settings panels. Keep descriptions hardware-neutral and applicable
  // to both contexts.

  // Controls (shared)
  kvCacheOnCPU: 'Moves the KV cache from GPU VRAM to system RAM. Frees GPU memory but may reduce generation speed — significant on discrete GPUs (PCIe bottleneck), minimal on Apple Silicon (unified memory).',
  gpuCount: 'Number of GPUs to distribute the model across. Weights are split between GPUs using tensor parallelism. More GPUs reduce per-GPU VRAM but add inter-GPU communication overhead.',
  tensorSplit: 'Proportional distribution of model weights across GPUs (e.g. "0.6,0.4" puts 60% on GPU 0 and 40% on GPU 1). Leave empty for equal distribution. Useful when GPUs have different VRAM capacities.',
  expertLayersOnGPU: 'For MoE models: how many transformer block expert layers to keep on GPU. More layers on GPU = faster inference but more VRAM. Layers are kept top-down (highest-numbered first). 0 = all experts on CPU.',
  autoFit: 'Finds the fastest layer and expert placement that fits the selected hardware. The calculator changes placement only when you choose this action. On unified-memory systems, CPU offload does not reduce the total physical memory required.',
  gpuLayers: 'Number of layers offloaded to GPU (-ngl), including the output layer. The output moves first, followed by the highest-numbered transformer blocks. Full offload requires block count + 1. Reducing layers saves VRAM on discrete GPUs; CPU offload does not reduce the physical weight footprint on unified-memory systems.',

  // Model header / metadata
  modelSize: 'Total size of the quantized GGUF model file. For dense models this approximates the GPU VRAM needed for weights alone; for MoE models the actual GPU portion depends on how many expert layers are offloaded to CPU.',
  blockCount: 'Number of transformer blocks (layers) in the model. More layers = larger model. KV cache scales linearly with this value.',
  headCountKV: 'Number of key-value attention heads. Along with key/value lengths, determines the per-token KV cache size. Some models use fewer KV heads than query heads (grouped-query attention) to save memory.',
  keyLength: 'Dimension of each attention key vector (in elements). Together with value length and head count, determines the per-token-per-layer KV cache size.',
  valueLength: 'Dimension of each attention value vector (in elements). Together with key length and head count, determines the per-token-per-layer KV cache size.',
  expertCount: 'Total number of expert sub-networks in a Mixture-of-Experts model. Only a subset (top-k) are activated per token, but all must be stored in memory.',
  activeExperts: 'Number of experts activated per token (top-k routing). Fewer active experts = faster inference per token but the full expert set still occupies memory.',
  sharedExperts: 'Whether the model has shared (always-active) experts in addition to routed ones. Shared experts run on every token and their weights are always loaded on GPU.',

  // VRAM breakdown
  modelWeights: 'GPU memory consumed by the model\'s weight tensors. For dense models this equals the model file size; for MoE models it includes only the always-active weights plus any expert layers kept on GPU.',
  alwaysActiveWeights: 'Memory for non-expert weights that are always loaded on GPU: embeddings, attention layers, normalization, output head, and any shared experts.',
  expertWeightsGPU: 'Memory for the expert layers kept on GPU. Increasing "Expert Layers on GPU" moves more expert blocks from CPU to GPU for faster inference at the cost of VRAM.',
  expertWeightsCPU: 'Memory for expert layers kept in system RAM (CPU-resident). Saves VRAM but typically reduces throughput vs keeping those layers on GPU.',
  kvCache: 'Total KV cache memory across all slots. Formula: slots × context_window × block_count × head_count_kv × (key_length + value_length) × bytes_per_element.',
  kvPerSlot: 'KV cache memory for a single inference slot. Each concurrent request gets its own slot with a full KV cache allocation.',
  kvPerTokenPerLayer: 'KV cache memory for one token in one transformer layer. This is the fundamental unit — total KV = this × context_window × block_count × slots.',
  computeBuffer: 'Estimated temporary GPU memory for scratch/intermediate tensors during inference. This calculator uses a heuristic based on model size and embedding dimensions; actual usage may vary with backend and batch settings.',

  // Hero / summary
  totalEstimatedVRAM: 'Sum of model weights on GPU, KV cache (if on GPU), and estimated compute buffer. In multi-GPU setups this is the total across all GPUs — see the per-GPU breakdown for individual allocations. On unified-memory systems, the calculator instead shows the complete shared-memory footprint.',
  totalEstimatedSystemRAM: 'Estimated system RAM usage from MoE expert weights on CPU and/or KV cache offloaded to system RAM. Does not include OS or application overhead.',

  // ── Model Card / metadata tooltips ────────────────────────────────────────
  modelArchitecture: 'The neural network architecture family (e.g. llama, qwen2, gemma). Determines how the model processes tokens and which optimizations apply.',
  sizeLabel: 'Human-readable size label from the model publisher (e.g. "8B", "70B"). Indicates the approximate parameter count.',
  quantization: 'The GGUF quantization format used to compress model weights. Lower-bit formats (Q4) save memory at some quality cost; higher-bit formats (Q8, F16) preserve more quality.',
  contextLength: 'The native context window the model was trained on. Input + output tokens must fit within this limit unless extended via YaRN/RoPE scaling.',
  embeddingDimension: 'Size of each token\'s hidden-state vector. Larger embeddings capture more information per token but increase memory and compute proportionally.',
  attentionHeadsQ: 'Number of query attention heads. More heads allow the model to attend to different representation subspaces simultaneously. Together with KV heads, determines the attention pattern.',
  ropeDimension: 'Number of dimensions used for Rotary Position Embeddings (RoPE). Controls how positional information is encoded into attention. Typically equals the head dimension.',
  feedForwardLength: 'Size of the feed-forward (MLP) intermediate layer in each transformer block. Larger values increase model capacity but also VRAM usage.',
  expertFFNLength: 'Size of the feed-forward layer inside each MoE expert sub-network. Similar to Feed Forward Length but specific to the routed expert MLPs.',
  sharedExpertFFNLength: 'Size of the feed-forward layer in shared (always-active) experts. These experts run on every token in addition to the top-k routed experts.',
  ssmInnerSize: 'Dimension of the inner state in the SSM (State Space Model) layers. Larger values increase the model\'s recurrent memory capacity.',
  ssmStateSize: 'Size of the discrete state in SSM layers. Controls how much information the recurrent state can carry between tokens.',
  ssmConvKernel: 'Convolution kernel width in SSM layers. Determines how many neighboring tokens are mixed in the local convolution before the SSM recurrence.',
  ssmTimeStepRank: 'Rank of the time-step projection in SSM layers. Controls the expressiveness of the learned discretization step.',
  ssmGroupCount: 'Number of groups in the SSM layers. Groups partition the state dimensions for more efficient computation, similar to grouped convolution.',
  fullAttentionInterval: 'In hybrid models, how often a full attention layer appears among SSM layers (e.g. every N layers). Balances the efficiency of SSM with the global context of attention.',
  tokenizerModel: 'The tokenizer algorithm used (e.g. BPE, SentencePiece, Unigram). Determines how text is split into tokens that the model processes.',
  eosTokenId: 'End-of-sequence token ID. When the model generates this token, it signals that the response is complete.',
  bosTokenId: 'Beginning-of-sequence token ID. Prepended to the input to signal the start of a new sequence to the model.',
  paddingTokenId: 'Padding token ID used to fill sequences to a uniform length in batch processing. Not used during generation.',

  // ── Model detail / config tooltips ──────────────────────────────────────────
  nthreads: "Number of CPU threads used for single-token generation. More threads can speed up CPU-bound work but may cause contention on busy systems. 0 or empty = Yzma's hardware-aware default.",
  nthreadsBatch: "Number of CPU threads used for prompt processing and other multi-token batches. 0 or empty = Yzma's hardware-aware default.",
  cacheTypeK: 'Precision format for the key portion of the KV cache. f16 = 16-bit float, f8_e4m3 = 8-bit float (FP8), q8_0 = blockwise 8-bit integer quantization, q4_0 = 4-bit quantization. FP8 requires model/backend support; see the manual for restrictions. The legacy f8 alias still means q8_0.',
  cacheTypeV: 'Precision format for the value portion of the KV cache. Same options as Cache Type K. Some models benefit from asymmetric K/V quantization.',
  cacheMinTokens: 'Minimum token count required before cache reuse kicks in. Higher values avoid caching very short prompts; lower values maximize reuse but can consume more memory for small requests.',
  imcSessionCapacity: 'Number of reusable IMC conversation identities retained by the model. Larger values reduce cache rebuilds across interleaved conversations but can retain more snapshot data in RAM or on disk.',
  offloadKQV: 'Offloads key/query/value attention operations to GPU. Can improve performance on GPU-backed inference but increases VRAM usage.',
  opOffload: 'Allows selected host-side tensor operations to be offloaded to GPU during prompt processing. Can improve throughput for large or CPU-heavy workloads.',
  projOnCpu: 'Forces the multimodal projector (mmproj) onto the CPU regardless of GPU availability. Use this for audio models hit by llama.cpp Metal kernel regressions; the main LLM still runs on GPU.',
  projDevice: 'Backend device used by the multimodal projector (mmproj), such as CUDA1 or MTL0. Automatic lets the runtime choose. Cannot be combined with proj-on-cpu enabled.',
  mainGpu: 'Primary GPU index used in multi-GPU configurations. Relevant when using split mode or explicit device placement. Leave empty on single-GPU systems.',
  devices: 'Explicit list of devices for inference (e.g. CUDA0,CUDA1). Leave empty to let the runtime auto-select.',

  ropeFreqScale: 'RoPE frequency scale multiplier for context extension. Usually left at the model default unless reproducing a known long-context configuration.',
  yarnBetaFast: 'YaRN beta-fast parameter for short-range frequency transition behavior. Advanced tuning option; usually leave unset unless matching a known config.',
  yarnBetaSlow: 'YaRN beta-slow parameter for long-range frequency transition behavior. Advanced tuning option; usually leave unset unless matching a known config.',
  draftGpuLayers: 'Number of draft-model layers offloaded to GPU. More GPU layers speed up speculative decoding but use more VRAM.',
  draftDevice: 'Device for running the draft model. Useful in multi-device setups when you want the draft model placed separately from the main model.',
  grammar: 'Grammar constraint to force output into a specific syntax (e.g. JSON or a custom GBNF grammar). Improves structured output reliability but can over-constrain generation if the grammar is too strict.',
  ngpuLayers: 'Number of model layers offloaded to GPU. 0 = all layers on GPU (default). -1 = all layers on CPU. Positive N = output layer plus the highest-numbered N−1 transformer blocks. Full offload requires block count + 1. Lower values save VRAM on discrete GPUs but reduce speed.',
  splitMode: 'How model weights are distributed across multiple GPUs. "layer" assigns whole layers per GPU, "row" splits individual tensor rows. "none" uses a single GPU.',
  swaFull: 'Use full-context KV storage for sliding-window attention (SWA) layers instead of retaining only the model-defined sliding window. This can greatly increase memory at long contexts. It has no effect on models without SWA layers. Default: on.',
  incrementalCache: 'Keeps the full conversation KV state in a dedicated slot between requests. Enables fast multi-turn follow-ups by only processing new tokens instead of the entire history.',
  ropeScaling: 'Type of RoPE (Rotary Position Embedding) scaling used to extend the model\'s context window beyond its native training length. "yarn" is the most common method.',
  yarnOrigCtx: 'The model\'s original (native) context length before YaRN extension. YaRN uses this as the baseline to calculate scaling factors. "auto" reads it from the model metadata.',
  ropeFreqBase: 'Base frequency for RoPE position embeddings. Higher values stretch the positional encoding, allowing longer contexts. Typically set automatically by YaRN configuration.',
  yarnExtFactor: 'YaRN extension factor controlling how aggressively context is extended. -1 = auto-calculate based on context ratio. Higher values extend more but may reduce quality.',
  yarnAttnFactor: 'YaRN attention scaling factor that adjusts attention weight magnitude at extended positions. Fine-tunes quality at long context lengths.',
  draftModel: 'Speculative decoding draft model — a smaller, faster model that proposes candidate tokens which the main model then verifies. Speeds up generation when acceptance rate is high.',
  draftTokens: 'Number of tokens the draft model proposes per speculative decoding step. More tokens = potentially faster generation, but too many reduces acceptance rate. DFlash2 defaults to 3, capped by the companion\'s trained proposal limit.',
  mtpNDraft: 'Fixed number of draft tokens per round for the auto-detected MTP head baked into this model. Leave empty to use the default of 3.',
  draftMainGpu: 'Primary GPU index for the draft model in multi-GPU setups. Leave empty to use the same GPU as the main model.',
  draftTensorSplit: 'Proportional weight distribution for the draft model across GPUs. Same format as the main model tensor-split.',
  tensorBuftOverrides: 'Manual tensor buffer type overrides for specific layers. Advanced option for fine-grained control of where individual tensors are placed.',
  hasProjection: 'Whether the model includes a multi-modal projection file (mmproj). Required for vision or audio input — the projection maps image/audio embeddings into the model\'s token space.',
  validated: 'Whether the model has been validated against the Kronk catalog. Validated models have confirmed-working configurations, templates, and recommended settings.',
  mtpSource: 'How the model supplies its multi-token prediction drafter: embedded in the model GGUF or provided as a separate companion GGUF file.',
  draftCapability: 'Model/catalog drafting capability: MTP, DFlash2, DSpark, or conventional. This describes what the model supports. Embedded MTP does not require a companion file. Set speculation to disabled to turn off drafting.',
  catalogDraft: 'Declared draft companion or embedded MTP. A declared companion must be downloaded and compatible with the target model and bundled llama.cpp before it can be used. Without an explicit choice, discovery prefers MTP, then DFlash2, then DSpark.',
  catalogDraftMethod: 'Declared draft method: mtp, dflash2, dspark, or conventional. This metadata does not enable a runtime speculation mode. DFlash2 supports text-only requests with greedy or supported positive-temperature sampling; grammar, adaptive-p, DRY, frequency/presence penalties, non-default repeat penalty, and XTC fall back to target-only generation.',
  catalogDraftSource: 'Original source of the draft companion, which may be in a different repository from the target model.',
  catalogDraftFile: 'Declared filename of the separate draft companion. Embedded MTP has no separate draft file.',
  catalogDraftURL: 'Resolved download URL of the draft companion, including companions hosted in another repository.',
  catalogDraftSize: 'Size of the separate draft companion in bytes. A missing or zero size is treated as unknown.',
  draftOverrideURL: 'Explicit draft companion URL. Replaces the catalog companion and installs it using the selected method and target model name.',
  draftOverrideMethod: 'Choose the method that matches the companion file. Automatic discovery prefers MTP, then DFlash2, then DSpark. An explicit download overrides discovery. DFlash2 defaults to 3 draft tokens per round and supports text-only requests with greedy or supported positive-temperature sampling.',

  // ── Pool / resource budget tooltips ──────────────────────────────────────
  budgetDeviceTotal: 'Total physical memory the device reports. For GPUs this is dedicated VRAM; for the System RAM row this is the host\'s total RAM. On Apple Silicon (unified memory), the GPU shares this same pool.',
  budgetDeviceBudget: 'Memory the model pool can reserve on this device. Dedicated GPUs use their full VRAM if budget-percent is unset. With an explicit setting, each separately budgeted GPU uses that percentage minus 256 MiB. System RAM defaults to 85%.',
  budgetDeviceUsed: 'Currently reserved bytes on this device, summed across all live model reservations.',
  budgetDevicePctOfBudget: 'Used ÷ Budget. Approaches 100% as more models are kept warm; passing 100% would have triggered eviction first.',
  budgetDeviceFree: 'Bytes still available within the budget on this device. New models that exceed this trigger eviction of an idle model before loading.',
  budgetUsageBar: 'Scaled to the device’s total memory. The filled segment shows reserved bytes (green below 60% of the budget, amber from 60% to 85%, and red above 85%). The tick marks the budget. The dim segment beyond it, if any, is outside the budget.',
  budgetReservationKey: 'Cache/reservation key. For catalog loads this is the model ID; playground sessions use modelID/playground/<session-id> so each session is tracked separately.',
  budgetReservationTotal: 'Total bytes the resman has charged for this reservation, summed across VRAM and system memory. This is the number that counts against the overall budget.',
  budgetReservationVRAM: 'Bytes charged against discrete GPU VRAM budgets. Zero on systems with no GPU and on Apple Silicon unified memory (where the GPU shares the system pool).',
  budgetReservationSystem: 'Bytes charged against the system-memory budget. On unified-memory systems (Apple Silicon Metal) the entire model footprint is charged here because the GPU and CPU share one physical pool.',
  budgetReservationPerDevice: 'Per-device byte allocation for this reservation. Populated when the reservation was split across multiple GPUs via tensor-split. Empty (—) when the reservation is on a single device or on system memory.',
  budgetReservationUnified: 'Bytes charged against the unified memory budget. On Apple Silicon the GPU (Metal) and CPU share a single physical pool, so the resman tracks one combined number instead of splitting VRAM from system memory (which would double-count the same bytes).',

  // Running models grid tooltips
  runningModelID: 'Cache key for the loaded model. Catalog models use the model ID directly; playground/custom sessions use modelID/playground/<session-id>.',
  runningModelBackend: 'Which pool owns this entry. "kronk" is the llama.cpp pool (chat / embed / rerank / vision / audio LLMs); "bucky" is the whisper.cpp pool (speech-to-text via /v1/audio/transcriptions). Both pools share the same resource manager.',
  runningModelOwner: 'Publisher namespace from the model file path (e.g. unsloth, google, meta-llama).',
  runningModelFamily: 'Model family / repo name as it appears in the catalog.',
  runningModelSize: 'On-disk size of the GGUF file(s) backing this model.',
  runningModelVRAMTotal: 'Predicted total memory footprint computed by CalculateVRAM: model weights + KV cache + estimated compute buffer. Hardware-agnostic — on Apple unified memory this same number lives in system RAM.',
  runningModelKVCache: 'Memory consumed by the KV cache across all slots at the current context window and slot count.',
  runningModelSlots: 'Number of parallel sequences (NSeqMax) configured for this model. Each slot can host one in-flight request.',
  runningModelExpiresAt: 'Wall-clock time at which the pool will idle-evict this model unless it is touched again. Shows Never when pool TTL is 0.',
  runningModelActiveStreams: 'Number of in-flight chat/embed/rerank streams currently using this model. The pool refuses to evict a model with active streams.',
  runningModelStatus: 'Lifecycle stage in the pool. "loaded" means the GGUF is open in llama.cpp and the model can serve requests. "loading" means the resource manager has reserved memory for the load but the GGUF is still being SHA-verified and read from disk; the model is not servable yet but the budget already accounts for it.',

  // Batch engine slot diagnostics
  slotIteration: 'Latest scheduler loop iteration published by this model. It advances while requests are active or waiting.',
  slotBatchSizing: 'Configured prefill contribution, effective physical micro-batch capacity (NUBatch), and effective logical batch capacity (NBatch) used by the loaded model.',
  slotQueue: 'Requests in the engine input channel plus requests already drained into the engine that are waiting for a free slot.',
  slotPrefillSelector: 'Prefill stage 2 decodes the remaining request-owned tokens that were not available in the IMC session. The large value is the active slot; Next always shows the next eligible slot or round-robin cursor; Waiting lists all currently eligible slots.',
  slotIMCSelector: 'Prefill stage 1 decodes new stable-prefix tokens, such as completed tool calls, to extend an IMC session. The active slot retains ownership until its extension is complete; Next always shows the next eligible slot or round-robin cursor; Waiting lists all slots with extensions to decode.',
  slotEligible: 'Slot IDs with uncached request-tail tokens waiting for prefill stage 2. They remain listed while generation priority or another stage 2 owner delays their work.',
  slotID: 'Stable inference slot and llama.cpp sequence index within this loaded model.',
  slotPhase: 'Current request phase. Prefill stage 1 restores reusable IMC sequence state into the slot. Prefill stage 2 decodes new tokens into that sequence. Generation produces output tokens.',
  slotRequest: 'Current request identifier. Empty for an idle slot.',
  slotAge: 'Elapsed wall-clock time since this request entered the slot. Useful for identifying unusually long or stalled work.',
  slotPrefillProgress: 'Tokens decoded into the slot during prefill stage 2. This includes stable-prefix IMC extensions such as completed tool calls and remaining request-tail tokens.',
  slotIMCProgress: 'Prefill stage 1 copies reusable sequence state from an IMC session into the slot. This is a state restore, not token decoding, and may complete between screen refreshes.',
  slotGeneration: 'Generated output-token count plus this slot’s generation mode and row contribution to the latest scheduler iteration.',
  slotPastTokens: 'Current next position in this slot’s model KV sequence.',

  // IMC session tooltips
  imcModelID: 'Cache key for the loaded model that owns this bounded set of Incremental Message Cache entries.',
  imcSessionID: 'Stable index of this entry in the model\'s bounded IMC cache pool. It is not an inference slot or a historical request ID.',
  imcState: 'Current cache-entry state. Active means a request holds the entry; Idle means it contains a reusable snapshot; Empty means it has no cached snapshot.',
  imcContext: 'Tokens represented by the current working cache. Kronk normally extends this snapshot when the next rendered prompt has the same prefix.',
  imcAllocated: 'Largest physical context retained by the current working cache. It does not include the System cache allocation.',
  imcSnapshotBytes: 'Peak RAM retained by the working cache for its target snapshot, compatible draft snapshot, and saved MTP hidden row.',
  imcSystemCacheID: 'Stable index of this entry in the model\'s bounded System cache pool.',
  imcSystemContext: 'Tokens represented by this immutable system-only cache. Kronk can preload a working cache from it when no working cache matches.',
  imcSystemAllocated: 'Largest token context represented by this System cache entry.',
  imcSystemSnapshotBytes: 'RAM occupied by the target snapshot, compatible draft snapshot, and saved MTP hidden row.',
  imcSystemRestores: 'Number of working caches preloaded from this System cache entry.',
  imcSystemActiveRestores: 'Number of requests currently restoring this entry. An entry in use cannot be replaced.',
  imcPeakContext: 'All-time largest live context observed for this cache entry across every request, including input and generated output. It may come from an earlier request.',
  imcMessages: 'Number of complete messages represented by the current working cache.',
  imcInputMessages: 'Number of messages in the latest completed request. The current snapshot is published during prompt setup, so it can temporarily contain more messages while a newer request is generating.',
  imcInputTokens: 'Complete input tokens in the latest completed request, including the stable conversation render and generation-template tail. Current tokens can temporarily be larger while a newer request is generating.',
  imcOutputTokens: 'Reasoning and completion tokens generated by the latest completed request.',
  imcRequestTotal: 'Total live context reached by the latest completed request: complete input tokens, including the generation-template tail, plus generated output tokens.',
  imcRequestUtilization: 'Latest completed request input plus output tokens divided by the configured context window.',
  imcContextWindow: 'Maximum configured context window for the model that owns this entry.',
  imcUtilization: 'The session\'s largest observed live context, including generated output, divided by the configured context window.',
  imcLastUsed: 'Current eviction/LRU timestamp for this cache entry.',
  imcMedia: 'Whether the retained cache snapshot includes image or audio content.',

  // Library bundles
  bundleArch: 'Target CPU architecture for this library bundle download (amd64 or arm64). Each bundle lives in its own folder under the libraries root and does not replace the active install.',
  bundleOS: 'Target operating system for this library bundle download (linux, bookworm, trixie, darwin, windows). Each bundle lives in its own folder under the libraries root and does not replace the active install.',
  bundleProcessor: 'Target processor backend for this library bundle download (cpu, cuda, metal, openvino, rocm, vulkan). OpenVINO is a preview backend supported only for Intel CPU, GPU, and NPU targets on published Linux/Windows amd64 combinations. Only published combinations can be chosen.',
  bundleVersion: 'Exact upstream library version to install. Leave empty to use the version pinned by this Kronk release.',
  bundleRemove: 'Delete this bundle directory. Does not affect the active install unless this bundle is the active one.',
  peerLibsHost: 'Address of another Kronk server on the local network in the form ip:port. The peer must be running with download enabled. Useful in workshop environments where Internet access is slow or unavailable.',
  peerLibsConnect: 'Query the peer Kronk server for the list of library bundles it has installed and is willing to share.',
  peerLibsDownload: 'Download this library bundle from the peer over the local network. The peer builds a zip on demand on first request, sends it with a sha256 digest for integrity verification, and the zip is unpacked into the matching bundle directory on this server.',
  peerKMSHost: 'Address of another Kronk server on the local network in the form ip:port. Connect to list the models that peer has downloaded and pull any of them into this server. The peer must be running with the download endpoint enabled.',

  // Translator
  translatorModel: 'Installed whisper.cpp model to use for this run. Multilingual models (e.g. ggml-large-v3) can transcribe many languages and translate any of them to English. English-only models (filenames containing ".en") only accept English audio and cannot translate.',
  translatorSourceLanguage: 'Hint for the language spoken in the audio. Leave on "Auto-detect" to let whisper identify the language from the first ~30 seconds. Set explicitly for short clips, heavy accents, or when auto-detect picks the wrong language.',
  translatorTranslate: 'When on, whisper translates the source audio to English instead of transcribing in the source language. Whisper can only translate to English — no other target languages are supported by the model. Disabled for English-only models.',
  translatorPrompt: 'Optional text passed to whisper as decoder context. Useful to bias spelling of proper nouns, technical terms, or to provide style/punctuation hints. Keep it short (a sentence or two).',
  translatorRealtimeFactor: 'Audio duration divided by wall-clock time. A value of 5x means the run processed 5 seconds of audio per second of real time. Higher is faster.',
  translatorNoSpeechProb: 'Whisper\'s estimated probability that this segment contains no speech. Values close to 1 typically indicate silence or background noise.',

  // Image Generator
  imageGeneratorModel: 'Installed Malina stable-diffusion model bundle used to generate the image.',
  imageGeneratorMode: 'Text to image creates an image from the prompt alone. Image to image uses an uploaded PNG or JPEG as the starting composition.',
  imageGeneratorPrompt: 'Text description of the image to generate. Include the subject, setting, composition, lighting, and style details that matter.',
  imageGeneratorSource: 'PNG or JPEG used as the starting image or editing reference. Generic img2img resizes it to the output dimensions; reference-based models retain it as a reference.',
  imageGeneratorNegativePrompt: 'Features to discourage in the generated image, such as blur, artifacts, or unwanted objects.',
  imageGeneratorSize: 'Automatic uses 512×512 for text generation and fits edits within 1024×1024. MiniT2I always produces 512×512. Dimensions align to multiples of 16 for Mage-Flow and MOSS Image Edit HQ, otherwise 8.',
  imageGeneratorSteps: 'Number of denoising iterations. More steps take longer. Defaults to 4 for Mage-Flow and distilled Klein 4B, 100 for MiniT2I and 20 otherwise.',
  imageGeneratorCFGScale: 'How strongly generation follows the prompt. Defaults to 1 for Mage-Flow and distilled Klein 4B, 4 for Klein Base 4B, 6 for MiniT2I and 7 otherwise.',
  imageGeneratorSeed: 'Positive values reproduce a result. Values of 0 or below choose a random seed for each generation.',
  imageGeneratorStrength: 'How much the generated result may depart from the uploaded image. Lower values preserve more of the source; 1 allows the largest transformation.',

  // Security
  speechEndpoint: 'Allows text-to-speech requests to /v1/audio/speech. This permission and its rate limit are independent of audio transcription and translation.',

  // Decision
  decisionModel: 'Decision-capable model from the catalog. It must be downloaded and pass integrity validation before it can evaluate questions.',
  decisionState: 'The customer message included in the shared state evaluated by every question.',
  decisionAccountTier: 'Account tier included in the shared state. Change it to see whether customer context affects the answers.',
} as const satisfies Record<string, string>;

export type TooltipKey = keyof typeof PARAM_TOOLTIPS;

type ParamTooltipProps =
  | { tooltipKey: TooltipKey; text?: never }
  | { text: string; tooltipKey?: never };

export function ParamTooltip(props: ParamTooltipProps) {
  const text = props.tooltipKey ? PARAM_TOOLTIPS[props.tooltipKey] : props.text!;
  const wrapperRef = useRef<HTMLSpanElement>(null);
  const tipRef = useRef<HTMLSpanElement>(null);

  const reposition = useCallback(() => {
    const wrapper = wrapperRef.current;
    const tip = tipRef.current;
    if (!wrapper || !tip) return;
    const iconRect = wrapper.getBoundingClientRect();
    const tipWidth = tip.offsetWidth;
    const tipHeight = tip.offsetHeight;

    // Position above the icon using viewport coordinates (fixed positioning).
    const top = iconRect.top - tipHeight - 8;

    // Align left edge of tooltip with the icon, then clamp to viewport.
    let left = iconRect.left;
    const rightOverflow = left + tipWidth - window.innerWidth + 8;
    if (rightOverflow > 0) {
      left -= rightOverflow;
    }
    if (left < 8) {
      left = 8;
    }
    tip.style.left = `${left}px`;
    tip.style.top = `${top}px`;

    // Position the arrow to point at the icon.
    const arrowLeft = Math.max(10, Math.min(tipWidth - 10, iconRect.left - left + iconRect.width / 2));
    tip.style.setProperty('--arrow-left', `${arrowLeft}px`);
  }, []);

  return (
    <span className="param-tooltip-wrapper" ref={wrapperRef} onMouseEnter={reposition}>
      <span className="param-tooltip-icon">ⓘ</span>
      <span className="param-tooltip-text" ref={tipRef}>{text}</span>
    </span>
  );
}

export function labelWithTip(label: string, tooltipKey: TooltipKey): ReactNode {
  return <>{label} <ParamTooltip tooltipKey={tooltipKey} /></>;
}

type FieldLabelProps = React.LabelHTMLAttributes<HTMLLabelElement> & {
  children: ReactNode;
  tooltipKey?: TooltipKey;
  after?: ReactNode;
};

export function FieldLabel({ children, tooltipKey, after, ...props }: FieldLabelProps) {
  return (
    <label {...props}>
      {children}
      {tooltipKey && <ParamTooltip tooltipKey={tooltipKey} />}
      {after}
    </label>
  );
}
