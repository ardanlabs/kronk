import type {
  ListModelInfoResponse,
  ModelDetailsResponse,
  IMCSessionsResponse,
  IMCSystemCachesResponse,
  BatchEngineSlotsResponse,
  ModelInfoResponse,
  PoolBudgetResponse,
  CatalogModelsResponse,
  CatalogModelResponse,
  KeysResponse,
  TokenRequest,
  TokenResponse,
  PullResponse,
  DraftMetadata,
  AsyncPullResponse,
  VersionResponse,
  ChatRequest,
  ChatStreamResponse,
  AutoTuneRequest,
  AutoTuneResponse,
  VRAMRequest,
  VRAMCalculatorResponse,
  HFLookupResponse,
  ResolveSourceResponse,
  PlaygroundTemplateInfo,
  PlaygroundTemplateListResponse,
  PlaygroundTemplateResponse,
  PlaygroundSessionRequest,
  PlaygroundSessionResponse,
  PlaygroundChatRequest,
  DevicesResponse,
  DiagnoseResponse,
  LibsCombinationsResponse,
  LibsBundleListResponse,
  LibsBundleActionResponse,
  LibsPeerBundleListResponse,
  LibsPeerPullEvent,
  PeerModelListResponse,
  BuckyCatalogResponse,
  BuckyModelsResponse,
  BuckyModelActionResponse,
  BuckyModelDetails,
  TranscriptionResponse,
  MalinaModelsResponse,
  MalinaCatalogResponse,
  MalinaModelActionResponse,
  ImageGenerationRequest,
  ImageEditRequest,
  ImageGenerationResponse,
  ImageProgressEvent,
  AccuracyFunctionsResponse,
  AccuracyResponse,
  EfficiencyResponse,
  DecisionRequest,
  DecisionResponse,
  NewTrainingRun,
  PreparationDataset,
  TrainingUpload,
  TrainingRun,
  TrainingEvaluation,
  TrainingRunsResponse,
  RunDeletionPreview,
  ContinueTrainingPreview,
  TrainingDecisionReceipt,
  PreparationControl,
  PreparationControlReceipt,
} from '../types';

export const SESSION_EXPIRED_EVENT = 'kronk:session-expired';

export class ApiError extends Error {
  constructor(public readonly status: number, message: string) {
    super(message);
    this.name = 'ApiError';
  }
}

class ApiService {
  private baseUrl = '/v1';

  private headers(headers?: HeadersInit): Headers {
    return new Headers(headers);
  }

  private async fetch(input: RequestInfo | URL, init: RequestInit = {}): Promise<Response> {
    const response = await fetch(input, { credentials: 'same-origin', ...init });
    if (response.status === 401) {
      window.dispatchEvent(new Event(SESSION_EXPIRED_EVENT));
    }
    return response;
  }

  private async parseErrorMessage(response: Response): Promise<string> {
    let message = `HTTP ${response.status}`;
    try {
      const raw = await response.text();
      try {
        const body = JSON.parse(raw);
        message = body?.error?.message ?? message;
      } catch {
        if (raw) message = `${message}: ${raw.slice(0, 200)}`;
      }
    } catch { /* empty */ }
    return message;
  }

  private async request<T>(
    endpoint: string,
    options: RequestInit = {}
  ): Promise<T> {
    const headers = this.headers(options.headers);
    if (!headers.has('Content-Type')) {
      headers.set('Content-Type', 'application/json');
    }

    const response = await this.fetch(`${this.baseUrl}${endpoint}`, {
      ...options,
      headers,
    });

    if (!response.ok) {
      throw new ApiError(response.status, await this.parseErrorMessage(response));
    }

    if (response.status === 204) {
      return undefined as T;
    }

    return response.json();
  }

  async getLiveness(): Promise<{ build?: string }> {
    return this.request<{ build?: string }>('/liveness', { cache: 'no-store' });
  }

  async listModels(): Promise<ListModelInfoResponse> {
    return this.request<ListModelInfoResponse>('/kronk/models');
  }

  async rebuildModelIndex(): Promise<void> {
    const response = await this.fetch(`${this.baseUrl}/kronk/models/index`, {
      method: 'POST',
      headers: this.headers(),
    });
    if (!response.ok) {
      throw new Error(await this.parseErrorMessage(response));
    }
  }

  async listRunningModels(): Promise<ModelDetailsResponse> {
    return this.request<ModelDetailsResponse>('/kronk/models/ps');
  }

  async listIMCSessions(): Promise<IMCSessionsResponse> {
    return this.request<IMCSessionsResponse>('/kronk/models/imc-sessions');
  }

  async listIMCSystemCaches(): Promise<IMCSystemCachesResponse> {
    return this.request<IMCSystemCachesResponse>('/kronk/models/imc-system-caches');
  }

  async listBatchEngineSlots(): Promise<BatchEngineSlotsResponse> {
    return this.request<BatchEngineSlotsResponse>('/kronk/models/slots');
  }

  async getPoolBudget(): Promise<PoolBudgetResponse> {
    return this.request<PoolBudgetResponse>('/pool/budget');
  }

  async getDiagnose(bench = false, processor = ''): Promise<DiagnoseResponse> {
    const params = new URLSearchParams();
    if (bench) params.set('bench', 'true');
    if (processor) params.set('processor', processor);
    const qs = params.toString();
    return this.request<DiagnoseResponse>(`/diagnose${qs ? `?${qs}` : ''}`);
  }

  async unloadModel(id: string): Promise<void> {
    await this.request('/kronk/models/unload', {
      method: 'POST',
      body: JSON.stringify({ id }),
    });
  }

  async showModel(id: string): Promise<ModelInfoResponse> {
    return this.request<ModelInfoResponse>(`/kronk/models/${encodeURIComponent(id)}`);
  }

  async getLibsVersion(): Promise<VersionResponse> {
    return this.request<VersionResponse>('/kronk/libs');
  }

  async pullModelAsync(modelUrl: string): Promise<AsyncPullResponse> {
    const response = await this.fetch(`${this.baseUrl}/kronk/models/pull`, {
      method: 'POST',
      headers: this.headers({ 'Content-Type': 'application/json' }),
      body: JSON.stringify({ model_url: modelUrl, async: true }),
    });

    if (!response.ok) {
      throw new Error(await this.parseErrorMessage(response));
    }

    return response.json();
  }

  streamPullSession(
    sessionId: string,
    onMessage: (data: PullResponse) => void,
    onError: (error: string) => void,
    onComplete: () => void
  ): () => void {
    const controller = new AbortController();

    this.fetch(`${this.baseUrl}/kronk/models/pull/${encodeURIComponent(sessionId)}`, {
      method: 'GET',
      headers: this.headers(),
      signal: controller.signal,
    })
      .then(async (response) => {
        if (response.status === 400) {
          onError('Session closed');
          return;
        }
        if (!response.ok) {
          onError(`HTTP ${response.status}`);
          return;
        }

        const reader = response.body?.getReader();
        if (!reader) {
          onError('Streaming not supported');
          return;
        }

        const decoder = new TextDecoder();
        let buffer = '';

        while (true) {
          const { done, value } = await reader.read();
          if (done) break;

          buffer += decoder.decode(value, { stream: true });
          const lines = buffer.split('\n');
          buffer = lines.pop() || '';

          for (const line of lines) {
            if (!line.trim()) continue;
            const jsonStr = line.startsWith('data: ') ? line.slice(6) : line;
            if (!jsonStr.trim()) continue;
            try {
              const data = JSON.parse(jsonStr) as PullResponse;
              onMessage(data);
              if (data.status === 'downloaded' || data.downloaded) {
                onComplete();
                return;
              }
            } catch {
              onError('Failed to parse response');
            }
          }
        }

        onComplete();
      })
      .catch((err) => {
        if (err.name !== 'AbortError') {
          onError('Connection error');
        }
      });

    return () => controller.abort();
  }

  pullModel(
    modelUrl: string,
    projUrl: string | undefined,
    onMessage: (data: PullResponse) => void,
    onError: (error: string) => void,
    onComplete: () => void,
    downloadServer?: string,
    draft?: DraftMetadata,
    update = false
  ): () => void {
    const controller = new AbortController();

    const body: { model_url: string; proj_url?: string; draft?: DraftMetadata; download_server?: string; update?: boolean } = { model_url: modelUrl };
    if (update) {
      body.update = true;
    }
    if (projUrl) {
      body.proj_url = projUrl;
    }
    if (draft) {
      body.draft = draft;
    }
    if (downloadServer) {
      body.download_server = downloadServer;
    }

    this.fetch(`${this.baseUrl}/kronk/models/pull`, {
      method: 'POST',
      headers: this.headers({ 'Content-Type': 'application/json' }),
      body: JSON.stringify(body),
      signal: controller.signal,
    })
      .then(async (response) => {
        if (!response.ok) {
          const msg = await this.parseErrorMessage(response);
          onError(msg);
          return;
        }

        const reader = response.body?.getReader();
        if (!reader) {
          onError('Streaming not supported');
          return;
        }

        const decoder = new TextDecoder();
        let buffer = '';
        let receivedSuccess = false;

        while (true) {
          const { done, value } = await reader.read();
          if (done) break;

          buffer += decoder.decode(value, { stream: true });
          const lines = buffer.split('\n');
          buffer = lines.pop() || '';

          for (const line of lines) {
            if (!line.trim()) continue;
            const jsonStr = line.startsWith('data: ') ? line.slice(6) : line;
            if (!jsonStr.trim()) continue;
            try {
              const data = JSON.parse(jsonStr) as PullResponse;
              onMessage(data);
              if (data.status === 'complete' || data.downloaded) {
                receivedSuccess = true;
                onComplete();
                return;
              }
            } catch {
              onError('Failed to parse response');
            }
          }
        }

        if (!receivedSuccess && !controller.signal.aborted) {
          onError('Stream ended before completion');
        }
      })
      .catch((err) => {
        if (err.name !== 'AbortError') {
          onError('Connection error');
        }
      });

    return () => controller.abort();
  }

  async removeModel(id: string): Promise<void> {
    await this.request(`/kronk/models/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    });
  }

  async listCatalog(): Promise<CatalogModelsResponse> {
    return this.request<CatalogModelsResponse>('/kronk/catalog');
  }

  async showCatalogModel(id: string): Promise<CatalogModelResponse> {
    return this.request<CatalogModelResponse>(`/kronk/catalog/${encodeURIComponent(id)}`);
  }

  async removeCatalogModel(id: string): Promise<void> {
    await this.request(`/kronk/catalog/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    });
  }

  async reconcileCatalog(): Promise<void> {
    await this.request('/kronk/catalog/reconcile', {
      method: 'POST',
    });
  }

  pullLibs(
    onMessage: (data: VersionResponse) => void,
    onError: (error: string) => void,
    onComplete: () => void,
    opts?: {
      allowUpgrade?: boolean;
      version?: string;
      arch?: string;
      os?: string;
      processor?: string;
    }
  ): () => void {
    const controller = new AbortController();

    const params = new URLSearchParams();
    if (opts?.allowUpgrade) {
      params.set('allow-upgrade', 'true');
    }
    if (opts?.version) {
      params.set('version', opts.version);
    }
    if (opts?.arch) {
      params.set('arch', opts.arch);
    }
    if (opts?.os) {
      params.set('os', opts.os);
    }
    if (opts?.processor) {
      params.set('processor', opts.processor);
    }
    const qs = params.toString();
    const url = qs ? `${this.baseUrl}/kronk/libs/pull?${qs}` : `${this.baseUrl}/kronk/libs/pull`;

    this.fetch(url, {
      method: 'POST',
      headers: this.headers(),
      signal: controller.signal,
    })
      .then(async (response) => {
        if (!response.ok) {
          onError(`HTTP ${response.status}`);
          return;
        }

        const reader = response.body?.getReader();
        if (!reader) {
          onError('Streaming not supported');
          return;
        }

        const decoder = new TextDecoder();
        let buffer = '';

        while (true) {
          const { done, value } = await reader.read();
          if (done) break;

          buffer += decoder.decode(value, { stream: true });
          const lines = buffer.split('\n');
          buffer = lines.pop() || '';

          for (const line of lines) {
            if (!line.trim()) continue;
            const jsonStr = line.startsWith('data: ') ? line.slice(6) : line;
            if (!jsonStr.trim()) continue;
            try {
              const data = JSON.parse(jsonStr) as VersionResponse;
              onMessage(data);
              if (data.status === 'complete') {
                onComplete();
                return;
              }
            } catch {
              onError('Failed to parse response');
            }
          }
        }

        onComplete();
      })
      .catch((err) => {
        if (err.name !== 'AbortError') {
          onError('Connection error');
        }
      });

    return () => controller.abort();
  }

  async listKeys(): Promise<KeysResponse> {
    return this.request<KeysResponse>('/security/keys');
  }

  async createKey(): Promise<void> {
    await this.request<void>('/security/keys/add', {
      method: 'POST',
    });
  }

  async deleteKey(keyId: string): Promise<void> {
    await this.request(`/security/keys/remove/${encodeURIComponent(keyId)}`, {
      method: 'POST',
    });
  }

  async createToken(request: TokenRequest): Promise<TokenResponse> {
    return this.request<TokenResponse>('/security/token/create', {
      method: 'POST',
      body: JSON.stringify(request),
    });
  }

  streamChat(
    request: ChatRequest,
    onMessage: (data: ChatStreamResponse) => void,
    onError: (error: string) => void,
    onComplete: () => void,
  ): () => void {
    const controller = new AbortController();

    this.fetch(`${this.baseUrl}/chat/completions`, {
      method: 'POST',
      headers: this.headers({ 'Content-Type': 'application/json' }),
      body: JSON.stringify({ ...request, stream: true }),
      signal: controller.signal,
    })
      .then(async (response) => {
        if (!response.ok) {
          onError(await this.parseErrorMessage(response));
          return;
        }

        const reader = response.body?.getReader();
        if (!reader) {
          onError('Streaming not supported');
          return;
        }

        const decoder = new TextDecoder();
        let buffer = '';

        while (true) {
          const { done, value } = await reader.read();
          if (done) break;

          buffer += decoder.decode(value, { stream: true });
          const lines = buffer.split('\n');
          buffer = lines.pop() || '';

          for (const line of lines) {
            if (!line.trim() || line === 'data: [DONE]') continue;
            const jsonStr = line.startsWith('data: ') ? line.slice(6) : line;
            if (!jsonStr.trim()) continue;
            try {
              const data = JSON.parse(jsonStr) as ChatStreamResponse;
              onMessage(data);
            } catch {
              // Skip malformed JSON
            }
          }
        }

        onComplete();
      })
      .catch((err) => {
        if (err.name !== 'AbortError') {
          onError(err.message || 'Connection error');
        }
      });

    return () => controller.abort();
  }

  async lookupHuggingFace(input: string): Promise<HFLookupResponse> {
    return this.request<HFLookupResponse>('/kronk/catalog/lookup', {
      method: 'POST',
      body: JSON.stringify({ input }),
    });
  }

  async resolveSource(source: string): Promise<ResolveSourceResponse> {
    return this.request<ResolveSourceResponse>('/kronk/catalog/resolve', {
      method: 'POST',
      body: JSON.stringify({ source }),
    });
  }

  async calculateVRAM(request: VRAMRequest): Promise<VRAMCalculatorResponse> {
    return this.request<VRAMCalculatorResponse>('/kronk/models/vram', {
      method: 'POST',
      body: JSON.stringify(request),
    });
  }

  async autoTuneModel(request: AutoTuneRequest): Promise<AutoTuneResponse> {
    return this.request<AutoTuneResponse>('/kronk/models/autotune', {
      method: 'POST',
      body: JSON.stringify(request),
    });
  }

  async listTemplates(): Promise<{ files: string[] }> {
    return this.request<{ files: string[] }>('/templates');
  }

  async listPlaygroundTemplates(): Promise<PlaygroundTemplateInfo[]> {
    const resp = await this.request<PlaygroundTemplateListResponse>('/playground/templates');
    return resp.templates;
  }

  async getPlaygroundTemplate(name: string): Promise<PlaygroundTemplateResponse> {
    return this.request<PlaygroundTemplateResponse>(`/playground/templates/${encodeURIComponent(name)}`);
  }

  async savePlaygroundTemplate(name: string, script: string): Promise<void> {
    await this.request('/playground/templates/save', {
      method: 'POST',
      body: JSON.stringify({ name, script }),
    });
  }

  async createPlaygroundSession(request: PlaygroundSessionRequest): Promise<PlaygroundSessionResponse> {
    return this.request<PlaygroundSessionResponse>('/playground/sessions', {
      method: 'POST',
      body: JSON.stringify(request),
    });
  }

  async deletePlaygroundSession(id: string): Promise<void> {
    await this.request(`/playground/sessions/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    });
  }

  streamPlaygroundChat(
    request: PlaygroundChatRequest,
    onMessage: (data: ChatStreamResponse) => void,
    onError: (error: string) => void,
    onComplete: () => void
  ): () => void {
    const controller = new AbortController();

    this.fetch(`${this.baseUrl}/playground/chat/completions`, {
      method: 'POST',
      headers: this.headers({ 'Content-Type': 'application/json' }),
      body: JSON.stringify({ ...request, stream: true }),
      signal: controller.signal,
    })
      .then(async (response) => {
        if (!response.ok) {
          onError(await this.parseErrorMessage(response));
          return;
        }

        const reader = response.body?.getReader();
        if (!reader) {
          onError('Streaming not supported');
          return;
        }

        const decoder = new TextDecoder();
        let buffer = '';
        let receivedDone = false;

        const processLine = (raw: string) => {
          const trimmed = raw.trim();
          if (!trimmed) return;
          if (trimmed.startsWith('event:')) return;
          if (trimmed.startsWith(':')) return; // SSE comment / keep-alive
          const jsonStr = trimmed.startsWith('data:') ? trimmed.slice(5).trim() : trimmed;
          if (!jsonStr) return;
          if (jsonStr === '[DONE]') { receivedDone = true; return; }
          try {
            onMessage(JSON.parse(jsonStr) as ChatStreamResponse);
          } catch {
            // Skip malformed JSON
          }
        };

        while (true) {
          const { done, value } = await reader.read();
          if (done) break;

          buffer += decoder.decode(value, { stream: true });
          const lines = buffer.split('\n');
          buffer = lines.pop() || '';

          for (const line of lines) {
            processLine(line);
          }
        }

        buffer += decoder.decode(); // flush remaining multi-byte sequence
        if (buffer) processLine(buffer);

        if (receivedDone) {
          onComplete();
        } else {
          onError('Stream terminated: server closed connection before completion');
        }
      })
      .catch((err) => {
        if (err.name !== 'AbortError') {
          onError(err.message || 'Connection error');
        }
      });

    return () => controller.abort();
  }

  async getDevices(): Promise<DevicesResponse> {
    return this.request<DevicesResponse>('/devices');
  }

  private streamBackendRequest<T extends { status?: string }>(
    endpoint: string,
    init: RequestInit,
    onMessage: (data: T) => void,
    onError: (error: string) => void,
    onComplete: () => void,
    complete: (data: T) => boolean,
  ): () => void {
    const controller = new AbortController();

    this.fetch(`${this.baseUrl}${endpoint}`, { ...init, signal: controller.signal })
      .then(async (response) => {
        if (!response.ok) {
          onError(await this.parseErrorMessage(response));
          return;
        }

        const reader = response.body?.getReader();
        if (!reader) {
          onError('Streaming not supported');
          return;
        }

        const decoder = new TextDecoder();
        let buffer = '';
        let lastStatus = '';

        while (true) {
          const { done, value } = await reader.read();
          if (done) break;

          buffer += decoder.decode(value, { stream: true });
          const lines = buffer.split('\n');
          buffer = lines.pop() || '';

          for (const line of lines) {
            if (!line.trim()) continue;
            const jsonStr = line.startsWith('data: ') ? line.slice(6) : line;
            if (!jsonStr.trim()) continue;

            try {
              const data = JSON.parse(jsonStr) as T;
              lastStatus = data.status || lastStatus;
              onMessage(data);
              if (complete(data)) {
                onComplete();
                return;
              }
            } catch {
              onError('Failed to parse response');
              return;
            }
          }
        }

        onError(lastStatus || 'Download ended before completion');
      })
      .catch((err) => {
        if (err.name !== 'AbortError') {
          onError(err.message || 'Connection error');
        }
      });

    return () => controller.abort();
  }

  private pullBackendLibs(
    backend: string,
    onMessage: (data: VersionResponse) => void,
    onError: (error: string) => void,
    onComplete: () => void,
    opts?: { version?: string; arch?: string; os?: string; processor?: string },
  ): () => void {
    const params = new URLSearchParams();
    if (opts?.version) params.set('version', opts.version);
    if (opts?.arch) params.set('arch', opts.arch);
    if (opts?.os) params.set('os', opts.os);
    if (opts?.processor) params.set('processor', opts.processor);
    const query = params.toString();

    return this.streamBackendRequest<VersionResponse>(
      `/${backend}/libs/pull${query ? `?${query}` : ''}`,
      { method: 'POST', headers: this.headers() },
      onMessage,
      onError,
      onComplete,
      (data) => data.status === 'downloaded',
    );
  }

  private pullBackendModel(
    backend: string,
    source: string,
    onMessage: (data: PullResponse) => void,
    onError: (error: string) => void,
    onComplete: () => void,
  ): () => void {
    return this.streamBackendRequest<PullResponse>(
      `/${backend}/models/pull`,
      {
        method: 'POST',
        headers: this.headers({ 'Content-Type': 'application/json' }),
        body: JSON.stringify({ source }),
      },
      onMessage,
      onError,
      onComplete,
      (data) => !!data.status?.startsWith('downloaded'),
    );
  }

  async getLibsCombinations(): Promise<LibsCombinationsResponse> {
    return this.request<LibsCombinationsResponse>('/kronk/libs/combinations');
  }

  async listLibsInstalls(): Promise<LibsBundleListResponse> {
    return this.request<LibsBundleListResponse>('/kronk/libs/installs');
  }

  async removeLibsInstall(arch: string, os: string, processor: string): Promise<LibsBundleActionResponse> {
    const params = new URLSearchParams({ arch, os, processor });
    return this.request<LibsBundleActionResponse>(`/kronk/libs/installs?${params.toString()}`, { method: 'DELETE' });
  }

  async getBuckyLibsVersion(): Promise<VersionResponse> {
    return this.request<VersionResponse>('/bucky/libs');
  }

  async getBuckyLibsCombinations(): Promise<LibsCombinationsResponse> {
    return this.request<LibsCombinationsResponse>('/bucky/libs/combinations');
  }

  async listBuckyLibsInstalls(): Promise<LibsBundleListResponse> {
    return this.request<LibsBundleListResponse>('/bucky/libs/installs');
  }

  async removeBuckyLibsInstall(arch: string, os: string, processor: string): Promise<LibsBundleActionResponse> {
    const params = new URLSearchParams({ arch, os, processor });
    return this.request<LibsBundleActionResponse>(`/bucky/libs/installs?${params.toString()}`, { method: 'DELETE' });
  }

  pullBuckyLibs(
    onMessage: (data: VersionResponse) => void,
    onError: (error: string) => void,
    onComplete: () => void,
    opts?: {
      version?: string;
      arch?: string;
      os?: string;
      processor?: string;
    }
  ): () => void {
    const controller = new AbortController();

    const params = new URLSearchParams();
    if (opts?.version) {
      params.set('version', opts.version);
    }
    if (opts?.arch) {
      params.set('arch', opts.arch);
    }
    if (opts?.os) {
      params.set('os', opts.os);
    }
    if (opts?.processor) {
      params.set('processor', opts.processor);
    }
    const qs = params.toString();
    const url = qs ? `${this.baseUrl}/bucky/libs/pull?${qs}` : `${this.baseUrl}/bucky/libs/pull`;

    this.fetch(url, {
      method: 'POST',
      headers: this.headers(),
      signal: controller.signal,
    })
      .then(async (response) => {
        if (!response.ok) {
          onError(`HTTP ${response.status}`);
          return;
        }

        const reader = response.body?.getReader();
        if (!reader) {
          onError('Streaming not supported');
          return;
        }

        const decoder = new TextDecoder();
        let buffer = '';

        while (true) {
          const { done, value } = await reader.read();
          if (done) break;

          buffer += decoder.decode(value, { stream: true });
          const lines = buffer.split('\n');
          buffer = lines.pop() || '';

          for (const line of lines) {
            if (!line.trim()) continue;
            const jsonStr = line.startsWith('data: ') ? line.slice(6) : line;
            if (!jsonStr.trim()) continue;
            try {
              const data = JSON.parse(jsonStr) as VersionResponse;
              onMessage(data);
              if (data.status === 'complete') {
                onComplete();
                return;
              }
            } catch {
              onError('Failed to parse response');
            }
          }
        }

        onComplete();
      })
      .catch((err) => {
        if (err.name !== 'AbortError') {
          onError('Connection error');
        }
      });

    return () => controller.abort();
  }

  async listBuckyModels(): Promise<BuckyModelsResponse> {
    return this.request<BuckyModelsResponse>('/bucky/models');
  }

  async listBuckyCatalog(): Promise<BuckyCatalogResponse> {
    return this.request<BuckyCatalogResponse>('/bucky/models/catalog');
  }

  async getBuckyModelDetails(id: string): Promise<BuckyModelDetails> {
    return this.request<BuckyModelDetails>(`/bucky/models/${encodeURIComponent(id)}/details`);
  }

  async removeBuckyModel(id: string): Promise<BuckyModelActionResponse> {
    return this.request<BuckyModelActionResponse>(`/bucky/models/${encodeURIComponent(id)}`, { method: 'DELETE' });
  }

  pullBuckyModel(
    source: string,
    onMessage: (data: PullResponse) => void,
    onError: (error: string) => void,
    onComplete: () => void,
  ): () => void {
    const controller = new AbortController();

    this.fetch(`${this.baseUrl}/bucky/models/pull`, {
      method: 'POST',
      headers: this.headers({ 'Content-Type': 'application/json' }),
      body: JSON.stringify({ source }),
      signal: controller.signal,
    })
      .then(async (response) => {
        if (!response.ok) {
          const msg = await this.parseErrorMessage(response);
          onError(msg);
          return;
        }

        const reader = response.body?.getReader();
        if (!reader) {
          onError('Streaming not supported');
          return;
        }

        const decoder = new TextDecoder();
        let buffer = '';

        while (true) {
          const { done, value } = await reader.read();
          if (done) break;

          buffer += decoder.decode(value, { stream: true });
          const lines = buffer.split('\n');
          buffer = lines.pop() || '';

          for (const line of lines) {
            if (!line.trim()) continue;
            const jsonStr = line.startsWith('data: ') ? line.slice(6) : line;
            if (!jsonStr.trim()) continue;
            try {
              const data = JSON.parse(jsonStr) as PullResponse;
              onMessage(data);
              if (data.status && data.status.startsWith('downloaded')) {
                onComplete();
                return;
              }
            } catch {
              onError('Failed to parse response');
            }
          }
        }

        onComplete();
      })
      .catch((err) => {
        if (err.name !== 'AbortError') {
          onError('Connection error');
        }
      });

    return () => controller.abort();
  }

  async listPeerLibsBundles(host: string): Promise<LibsPeerBundleListResponse> {
    const params = new URLSearchParams({ host });
    return this.request<LibsPeerBundleListResponse>(`/download/libs/peer-bundles?${params.toString()}`);
  }

  async listPeerModels(host: string): Promise<PeerModelListResponse> {
    const params = new URLSearchParams({ host });
    return this.request<PeerModelListResponse>(`/download/models/peer-models?${params.toString()}`);
  }

  pullLibsFromPeer(
    host: string,
    arch: string,
    os: string,
    processor: string,
    onMessage: (data: LibsPeerPullEvent) => void,
    onError: (error: string) => void,
    onComplete: () => void,
  ): () => void {
    const controller = new AbortController();

    const params = new URLSearchParams({ host, arch, os, processor });
    const url = `${this.baseUrl}/download/libs/pull-from-peer?${params.toString()}`;

    this.fetch(url, {
      method: 'POST',
      headers: this.headers(),
      signal: controller.signal,
    })
      .then(async (response) => {
        if (!response.ok) {
          onError(`HTTP ${response.status}`);
          return;
        }

        const reader = response.body?.getReader();
        if (!reader) {
          onError('Streaming not supported');
          return;
        }

        const decoder = new TextDecoder();
        let buffer = '';
        let receivedComplete = false;

        while (true) {
          const { done, value } = await reader.read();
          if (done) break;

          buffer += decoder.decode(value, { stream: true });
          const lines = buffer.split('\n');
          buffer = lines.pop() || '';

          for (const line of lines) {
            if (!line.trim()) continue;
            const jsonStr = line.startsWith('data: ') ? line.slice(6) : line;
            if (!jsonStr.trim()) continue;
            try {
              const data = JSON.parse(jsonStr) as LibsPeerPullEvent;
              onMessage(data);
              if (data.status === 'error') {
                onError(data.error || 'Peer pull failed');
                return;
              }
              if (data.status === 'complete') {
                receivedComplete = true;
                onComplete();
                return;
              }
            } catch {
              // Ignore malformed lines.
            }
          }
        }

        if (!receivedComplete && !controller.signal.aborted) {
          onError('Stream ended before completion');
        }
      })
      .catch((err) => {
        if (err.name !== 'AbortError') {
          onError(err.message || 'Connection error');
        }
      });

    return () => controller.abort();
  }

  async transcribe(
    modelID: string,
    file: Blob,
    opts: {
      filename?: string;
      language?: string;
      translate?: boolean;
      prompt?: string;
    } = {},
  ): Promise<TranscriptionResponse> {
    const form = new FormData();
    form.append('model', modelID);
    form.append('file', file, opts.filename || 'audio');
    form.append('response_format', 'verbose_json');
    if (opts.language) form.append('language', opts.language);
    if (opts.translate) form.append('translate', 'true');
    if (opts.prompt) form.append('prompt', opts.prompt);

    const response = await this.fetch(`${this.baseUrl}/audio/transcriptions`, {
      method: 'POST',
      headers: this.headers(),
      body: form,
    });

    if (!response.ok) {
      throw new Error(await this.parseErrorMessage(response));
    }

    return response.json();
  }

  async listMalinaModels(): Promise<MalinaModelsResponse> {
    return this.request<MalinaModelsResponse>('/malina/models');
  }

  async listMalinaCatalog(): Promise<MalinaCatalogResponse> {
    return this.request<MalinaCatalogResponse>('/malina/models/catalog');
  }

  async removeMalinaModel(id: string): Promise<MalinaModelActionResponse> {
    return this.request<MalinaModelActionResponse>(`/malina/models/${encodeURIComponent(id)}`, { method: 'DELETE' });
  }

  async getMalinaLibsVersion(): Promise<VersionResponse> {
    return this.request<VersionResponse>('/malina/libs');
  }

  async getMalinaLibsCombinations(): Promise<LibsCombinationsResponse> {
    return this.request<LibsCombinationsResponse>('/malina/libs/combinations');
  }

  async listMalinaLibsInstalls(): Promise<LibsBundleListResponse> {
    return this.request<LibsBundleListResponse>('/malina/libs/installs');
  }

  async removeMalinaLibsInstall(arch: string, os: string, processor: string): Promise<LibsBundleActionResponse> {
    const params = new URLSearchParams({ arch, os, processor });
    return this.request<LibsBundleActionResponse>(`/malina/libs/installs?${params.toString()}`, { method: 'DELETE' });
  }

  pullMalinaLibs(
    onMessage: (data: VersionResponse) => void,
    onError: (error: string) => void,
    onComplete: () => void,
    opts?: { version?: string; arch?: string; os?: string; processor?: string },
  ): () => void {
    return this.pullBackendLibs('malina', onMessage, onError, onComplete, opts);
  }

  pullMalinaModel(
    source: string,
    onMessage: (data: PullResponse) => void,
    onError: (error: string) => void,
    onComplete: () => void,
  ): () => void {
    return this.pullBackendModel('malina', source, onMessage, onError, onComplete);
  }

  private async readImageResponse(
    response: Response,
    onProgress?: (event: ImageProgressEvent) => void,
  ): Promise<ImageGenerationResponse> {
    if (!response.ok) throw new Error(await this.parseErrorMessage(response));
    if (!response.headers.get('Content-Type')?.includes('text/event-stream')) return response.json();
    const reader = response.body?.getReader();
    if (!reader) throw new Error('Streaming not supported');
    const decoder = new TextDecoder();
    let buffer = '';
    try {
      while (true) {
        const { done, value } = await reader.read();
        if (done) throw new Error('Image stream ended before a result was received');
        buffer += decoder.decode(value, { stream: true });
        const frames = buffer.split(/\r?\n\r?\n/);
        buffer = frames.pop() || '';
        for (const frame of frames) {
          const lines = frame.split(/\r?\n/);
          const name = lines.find((line) => line.startsWith('event: '))?.slice(7);
          const data = lines.filter((line) => line.startsWith('data: ')).map((line) => line.slice(6)).join('\n');
          if (!data) continue;
          const event = JSON.parse(data);
          if (name === 'progress') onProgress?.(event as ImageProgressEvent);
          if (name === 'result') return event as ImageGenerationResponse;
          if (name === 'error') throw new Error(event?.error?.message || event?.message || 'Image generation failed');
        }
      }
    } finally {
      await reader.cancel();
      reader.releaseLock();
    }
  }

  async generateImage(
    request: ImageGenerationRequest,
    onProgress?: (event: ImageProgressEvent) => void,
    signal?: AbortSignal,
  ): Promise<ImageGenerationResponse> {
    const response = await this.fetch(`${this.baseUrl}/images/generations`, {
      method: 'POST',
      headers: this.headers({ 'Content-Type': 'application/json' }),
      body: JSON.stringify({ ...request, stream: !!onProgress }),
      signal,
    });
    return this.readImageResponse(response, onProgress);
  }

  async decide(request: DecisionRequest): Promise<DecisionResponse> {
    return this.request<DecisionResponse>('/decide', {
      method: 'POST',
      body: JSON.stringify(request),
    });
  }

  async editImage(
    request: ImageEditRequest,
    image: File,
    onProgress?: (event: ImageProgressEvent) => void,
    signal?: AbortSignal,
  ): Promise<ImageGenerationResponse> {
    const form = new FormData();
    form.append('model', request.model);
    form.append('prompt', request.prompt);
    form.append('image', image, image.name);
    form.append('response_format', 'b64_json');
    form.append('stream', String(!!onProgress));
    if (request.negative_prompt) form.append('negative_prompt', request.negative_prompt);
    if (request.size) form.append('size', request.size);
    if (request.steps !== undefined) form.append('steps', String(request.steps));
    if (request.cfg_scale !== undefined) form.append('cfg_scale', String(request.cfg_scale));
    if (request.seed !== undefined) form.append('seed', String(request.seed));
    if (request.strength !== undefined) form.append('strength', String(request.strength));

    const response = await this.fetch(`${this.baseUrl}/images/edits`, {
      method: 'POST',
      headers: this.headers(),
      body: form,
      signal,
    });
    return this.readImageResponse(response, onProgress);
  }

  // ── Accuracy app ──

  async listAccuracyFunctions(): Promise<AccuracyFunctionsResponse> {
    return this.request<AccuracyFunctionsResponse>('/accuracy/functions');
  }

  async runAccuracy(
    model: string,
    fn: string,
    signal?: AbortSignal,
  ): Promise<AccuracyResponse> {
    return this.request<AccuracyResponse>('/accuracy/test', {
      method: 'POST',
      body: JSON.stringify({ model, function: fn }),
      signal,
    });
  }

  // ── Efficiency app ──

  async runEfficiency(
    model: string,
    prompt: string,
    maxTokens: number,
    signal?: AbortSignal,
  ): Promise<EfficiencyResponse> {
    return this.request<EfficiencyResponse>('/efficiency/run', {
      method: 'POST',
      body: JSON.stringify({ model, prompt, max_tokens: maxTokens }),
      signal,
    });
  }

  // ── Training app ──

  async preparationInstructions(datasetID: string, signal?: AbortSignal): Promise<{ instructions: string; default_instructions: string }> {
    const path = datasetID ? `/training/datasets/${encodeURIComponent(datasetID)}/instructions` : '/training/preparation/instructions';
    return this.request(path, { signal, cache: 'no-store' });
  }

  async savePreparationInstructions(datasetID: string, instructions: string): Promise<{ instructions: string }> {
    return this.request(`/training/datasets/${encodeURIComponent(datasetID)}/instructions`, { method: 'PUT', body: JSON.stringify({ instructions }) });
  }

  async trainingDatasets(signal?: AbortSignal): Promise<{ datasets: PreparationDataset[] }> {
    return this.request('/training/datasets', { signal, cache: 'no-store' });
  }

  async createPreparationDataset(name: string, requestID: string): Promise<PreparationDataset> {
    return this.request('/training/datasets', { method: 'POST', body: JSON.stringify({ name, request_id: requestID }) });
  }

  async preparationDataset(id: string, signal?: AbortSignal, version?: number): Promise<PreparationDataset> {
    const query = new URLSearchParams();
    if (version) query.set('version', String(version));
    return this.request(`/training/datasets/${encodeURIComponent(id)}${query.size ? `?${query}` : ''}`, { signal, cache: 'no-store' });
  }

  async preparationSource(id: string, documentID: string, baseVersion: number, signal: AbortSignal): Promise<{ sha256: string; upload?: TrainingUpload; model?: string; goal?: string }> {
    return this.request(`/training/datasets/${encodeURIComponent(id)}/documents/${encodeURIComponent(documentID)}/source?base_version=${baseVersion}`, { signal, cache: 'no-store' });
  }

  async removePreparationDocument(id: string, documentID: string, baseVersion: number): Promise<PreparationDataset> {
    return this.request(`/training/datasets/${encodeURIComponent(id)}/documents/${encodeURIComponent(documentID)}?base_version=${baseVersion}`, { method: 'DELETE' });
  }

  async uploadTrainingDataset(file: File, signal?: AbortSignal): Promise<TrainingUpload> {
    const form = new FormData();
    form.append('file', file, file.name);

    const response = await this.fetch(`${this.baseUrl}/training/uploads`, {
      method: 'POST',
      body: form,
      signal,
    });
    if (!response.ok) {
      throw new Error(await this.parseErrorMessage(response));
    }
    return response.json();
  }

  async startTrainingRun(request: NewTrainingRun): Promise<TrainingRun> {
    return this.request<TrainingRun>('/training/runs', {
      method: 'POST',
      body: JSON.stringify(request),
    });
  }

  async recoverExtraction(run: TrainingRun, action: 'retry' | 'skip'): Promise<TrainingRun> {
    return this.request(`/training/runs/${encodeURIComponent(run.workflow_id)}/${encodeURIComponent(run.run_id)}/extraction/${action}`, {
      method: 'POST', signal: AbortSignal.timeout(30_000),
    });
  }

  async continueTrainingPreview(workflowID: string, runID: string, review: ContinueTrainingPreview): Promise<TrainingDecisionReceipt> {
    return this.request<TrainingDecisionReceipt>(`/training/runs/${encodeURIComponent(workflowID)}/${encodeURIComponent(runID)}/preview/continue`, {
      method: 'POST',
      body: JSON.stringify(review),
      signal: AbortSignal.timeout(30_000),
    });
  }

  async trainingRuns(nextPageToken = '', signal?: AbortSignal, since = '', filter: { mode?: string; targetDatasetID?: string; statuses?: string[]; pageSize?: number; order?: 'newest' | 'oldest' | 'status' | 'status_desc' } = {}): Promise<TrainingRunsResponse> {
    const query = new URLSearchParams();
    if (nextPageToken) query.set('next_page_token', nextPageToken);
    if (since) query.set('since', since);
    if (filter.mode) query.set('mode', filter.mode);
    if (filter.targetDatasetID) query.set('target_dataset_id', filter.targetDatasetID);
    if (filter.pageSize) query.set('page_size', String(filter.pageSize));
    if (filter.order) query.set('order', filter.order);
    for (const status of filter.statuses ?? []) query.append('status', status);
    return this.request<TrainingRunsResponse>(`/training/runs${query.size ? `?${query}` : ''}`, {
      signal,
      cache: 'no-store',
    });
  }

  async trainingRun(workflowID: string, runID: string, signal?: AbortSignal): Promise<TrainingRun> {
    return this.request<TrainingRun>(`/training/runs/${encodeURIComponent(workflowID)}/${encodeURIComponent(runID)}`, {
      signal,
      cache: 'no-store',
    });
  }

  async previewRunDeletion(workflowID: string, runID: string, signal?: AbortSignal): Promise<RunDeletionPreview> {
    return this.request<RunDeletionPreview>(`/training/runs/${encodeURIComponent(workflowID)}/${encodeURIComponent(runID)}/deletion`, {
      signal,
      cache: 'no-store',
    });
  }

  async deleteTrainingRun(workflowID: string, runID: string, revision: string): Promise<RunDeletionPreview> {
    const query = new URLSearchParams({ revision });
    return this.request<RunDeletionPreview>(`/training/runs/${encodeURIComponent(workflowID)}/${encodeURIComponent(runID)}?${query}`, {
      method: 'DELETE',
      signal: AbortSignal.timeout(30_000),
    });
  }

  async stopTrainingRun(workflowID: string, runID: string): Promise<void> {
    await this.request<void>(`/training/runs/${encodeURIComponent(workflowID)}/${encodeURIComponent(runID)}/stop`, {
      method: 'POST',
      signal: AbortSignal.timeout(30_000),
    });
  }

  async controlTraining(workflowID: string, runID: string, action: 'pause' | 'resume', control: PreparationControl): Promise<PreparationControlReceipt> {
    return this.request<PreparationControlReceipt>(`/training/runs/${encodeURIComponent(workflowID)}/${encodeURIComponent(runID)}/training/${action}`, {
      method: 'POST',
      body: JSON.stringify(control),
      signal: AbortSignal.timeout(30_000),
    });
  }

  async finishPreparation(run: TrainingRun): Promise<void> {
    return this.request<void>(`/training/runs/${encodeURIComponent(run.workflow_id)}/${encodeURIComponent(run.run_id)}/preparation/finish`, {
      method: 'POST', signal: AbortSignal.timeout(30_000),
    });
  }

  async pausePreparation(workflowID: string, runID: string, control: PreparationControl): Promise<PreparationControlReceipt> {
    return this.request<PreparationControlReceipt>(`/training/runs/${encodeURIComponent(workflowID)}/${encodeURIComponent(runID)}/preparation/pause`, {
      method: 'POST',
      body: JSON.stringify(control),
      signal: AbortSignal.timeout(30_000),
    });
  }

  async continuePreparation(workflowID: string, runID: string, control: PreparationControl): Promise<PreparationControlReceipt> {
    return this.request<PreparationControlReceipt>(`/training/runs/${encodeURIComponent(workflowID)}/${encodeURIComponent(runID)}/preparation/continue`, {
      method: 'POST',
      body: JSON.stringify(control),
      signal: AbortSignal.timeout(30_000),
    });
  }

  async trainingAdapterConfiguration(workflowID: string, runID: string, signal?: AbortSignal): Promise<{ configured: boolean }> {
    return this.request<{ configured: boolean }>(`/training/runs/${encodeURIComponent(workflowID)}/${encodeURIComponent(runID)}/adapter/configuration`, {
      signal: AbortSignal.any([AbortSignal.timeout(30_000), ...(signal ? [signal] : [])]),
    });
  }

  async useTrainingAdapter(workflowID: string, runID: string): Promise<void> {
    return this.request<void>(`/training/runs/${encodeURIComponent(workflowID)}/${encodeURIComponent(runID)}/adapter/use`, {
      method: 'POST',
      signal: AbortSignal.timeout(30_000),
    });
  }

  async trainingEvaluation(workflowID: string, runID: string, signal?: AbortSignal): Promise<TrainingEvaluation> {
    return this.request<TrainingEvaluation>(`/training/runs/${encodeURIComponent(workflowID)}/${encodeURIComponent(runID)}/evaluation`, {
      signal,
      cache: 'no-store',
    });
  }

}

export const api = new ApiService();
