import { useEffect } from 'react';
import { useLocation } from 'react-router-dom';

export default function DocsSDKPool() {
  const location = useLocation();

  useEffect(() => {
    const container = document.querySelector('.main-content');
    if (!container) return;
    if (!location.hash) {
      container.scrollTo({ top: 0 });
      return;
    }
    const id = location.hash.slice(1);
    requestAnimationFrame(() => {
      const element = document.getElementById(id);
      if (!element) return;
      const containerRect = container.getBoundingClientRect();
      const elementRect = element.getBoundingClientRect();
      const offset = elementRect.top - containerRect.top + container.scrollTop;
      container.scrollTo({ top: offset - 20, behavior: 'smooth' });
    });
  }, [location.key, location.hash]);

  return (
    <div>
      <div className="page-header">
        <h2>Pool Package</h2>
        <p>Package pool manages a pool of kronk APIs for specific llama models. Used by the model server to manage the number of models that are maintained in memory at any given time.</p>
        <p>The pool is a thin, llama-typed wrapper around the generic engine in sdk/pool. The cache, eviction policy, budget reservations, and concurrent-load deduplication live in the core; the llama-specific planning, loading, and display logic lives in this package's llama.go (which implements loader.Loader[*kronk.Kronk]). Sibling wrappers in sdk/bucky/pool (whisper) follow the same shape and share the resman.Manager passed in via Config.Resman so VRAM/RAM budgeting is unified across every backend.</p>
      </div>

      <div className="doc-layout">
        <div className="doc-content">
          <div className="card">
            <h3>Import</h3>
            <pre className="code-block">
              <code>import "github.com/ardanlabs/kronk/sdk/kronk/pool"</code>
            </pre>
          </div>

          <div className="card" id="functions">
            <h3>Functions</h3>

            <div className="doc-section" id="func-humanbytes">
              <h4>HumanBytes</h4>
              <pre className="code-block">
                <code>func HumanBytes(n int64) string</code>
              </pre>
              <p className="doc-description">HumanBytes formats a byte count using binary (IEC) units. It aliases the core helper so existing callers of pool.HumanBytes keep working.</p>
            </div>

            <div className="doc-section" id="func-isplacementoverrideerror">
              <h4>IsPlacementOverrideError</h4>
              <pre className="code-block">
                <code>func IsPlacementOverrideError(err error, overrides model.Config) bool</code>
              </pre>
              <p className="doc-description">IsPlacementOverrideError reports whether an explicit target override was involved in a placement failure. Pass only overrides, without base defaults.</p>
            </div>

            <div className="doc-section" id="func-new">
              <h4>New</h4>
              <pre className="code-block">
                <code>func New(cfg Config) (*Pool, error)</code>
              </pre>
              <p className="doc-description">New constructs the pool for use.</p>
            </div>
          </div>

          <div className="card" id="types">
            <h3>Types</h3>

            <div className="doc-section" id="type-batchenginedetail">
              <h4>BatchEngineDetail</h4>
              <pre className="code-block">
                <code>{`type BatchEngineDetail struct {
	ModelID string
	model.BatchEngineSnapshot
}`}</code>
              </pre>
              <p className="doc-description">BatchEngineDetail provides the current generation scheduler state for one loaded model.</p>
            </div>

            <div className="doc-section" id="type-config">
              <h4>Config</h4>
              <pre className="code-block">
                <code>{`type Config struct {
	Log    kronk.Logger
	Models *models.Models
	Resman *resman.Manager
	// StartupDevices is the immutable hardware snapshot AutoTune uses for
	// pooled catalog models. When nil, New captures devices.List once.
	StartupDevices  *devices.Devices
	ModelConfigFile string
	ModelConfig     map[string]models.ModelConfig
	ModelsInPool    int
	TTL             time.Duration
	InsecureLogging bool
}`}</code>
              </pre>
              <p className="doc-description">Config represents settings for the kronk (llama) pool.</p>
              <p className="doc-description">Models is the pre-built catalog the pool consults for path / size resolution. Required.</p>
              <p className="doc-description">Resman is the shared resource manager. Building it outside the pool lets every backend (kronk, bucky, …) charge the same byte budget. Required.</p>
              <p className="doc-description">ModelConfigFile is the optional per-model override file. Empty means no overrides.</p>
              <p className="doc-description">ModelConfig supplies already parsed per-model overrides. When non-nil it takes precedence over ModelConfigFile.</p>
              <p className="doc-description">ModelsInPool is the safety-net cap on the number of distinct entries the pool keeps, independent of the byte budget. Defaults to 10 when zero.</p>
              <p className="doc-description">TTL is the time an existing model can live in the pool without being used. Zero disables idle expiration. Negative values are invalid.</p>
              <p className="doc-description">InsecureLogging, when true, logs potentially sensitive data such as message content and detailed model configuration.</p>
            </div>

            <div className="doc-section" id="type-imcsessiondetail">
              <h4>IMCSessionDetail</h4>
              <pre className="code-block">
                <code>{`type IMCSessionDetail struct {
	ModelID string
	model.IMCSessionDetail
}`}</code>
              </pre>
              <p className="doc-description">IMCSessionDetail provides the current state of one allocated IMC cache entry belonging to a loaded model.</p>
            </div>

            <div className="doc-section" id="type-imcsystemcachedetail">
              <h4>IMCSystemCacheDetail</h4>
              <pre className="code-block">
                <code>{`type IMCSystemCacheDetail struct {
	ModelID string
	model.IMCSystemCacheDetail
}`}</code>
              </pre>
              <p className="doc-description">IMCSystemCacheDetail provides one immutable System preload belonging to a loaded model.</p>
            </div>

            <div className="doc-section" id="type-llama">
              <h4>Llama</h4>
              <pre className="code-block">
                <code>{`type Llama struct {
	// Has unexported fields.
}`}</code>
              </pre>
              <p className="doc-description">Llama is the loader.Loader[*kronk.Kronk] implementation for the llama.cpp backend. It is constructed by sdk/pool and any future programs that want to build a pool around llama models manually.</p>
            </div>

            <div className="doc-section" id="type-modeldetail">
              <h4>ModelDetail</h4>
              <pre className="code-block">
                <code>{`type ModelDetail struct {
	ID            string
	Backend       string
	OwnedBy       string
	ModelFamily   string
	Size          int64
	VRAMTotal     int64
	KVCache       int64
	Slots         int
	ExpiresAt     time.Time
	ActiveStreams int
	Status        string
}`}</code>
              </pre>
              <p className="doc-description">ModelDetail provides details for the models in the pool.</p>
              <p className="doc-description">Backend identifies which pool produced the entry ("kronk" for llama.cpp models, "bucky" for whisper models). The BUI uses it to tag rows and tailor the unload path.</p>
            </div>

            <div className="doc-section" id="type-pool">
              <h4>Pool</h4>
              <pre className="code-block">
                <code>{`type Pool struct {
	// Has unexported fields.
}`}</code>
              </pre>
              <p className="doc-description">Pool manages a set of Kronk APIs for use. It maintains a pool of these APIs and will unload them over time if not in use.</p>
            </div>
          </div>

          <div className="card" id="methods">
            <h3>Methods</h3>

            <div className="doc-section" id="method-llama-display">
              <h4>Llama.Display</h4>
              <pre className="code-block">
                <code>func (l *Llama) Display(krn *kronk.Kronk, _ string) loader.Display</code>
              </pre>
              <p className="doc-description">Display implements loader.Loader.Display for the llama backend.</p>
              <p className="doc-description">It returns the KV cache and total VRAM values to surface in BUI/observability output for a loaded model. The SDK calculated and stored these values while loading the model, so status queries do not need to read and parse the GGUF header again.</p>
            </div>

            <div className="doc-section" id="method-llama-load">
              <h4>Llama.Load</h4>
              <pre className="code-block">
                <code>func (l *Llama) Load(ctx context.Context, req loader.LoadRequest) (*kronk.Kronk, error)</code>
              </pre>
              <p className="doc-description">Load implements loader.Loader.Load for the llama backend.</p>
            </div>

            <div className="doc-section" id="method-llama-modelconfig">
              <h4>Llama.ModelConfig</h4>
              <pre className="code-block">
                <code>func (l *Llama) ModelConfig() map[string]models.ModelConfig</code>
              </pre>
              <p className="doc-description">ModelConfig returns the loaded per-model configuration overrides.</p>
            </div>

            <div className="doc-section" id="method-llama-models">
              <h4>Llama.Models</h4>
              <pre className="code-block">
                <code>func (l *Llama) Models() *models.Models</code>
              </pre>
              <p className="doc-description">Models returns the underlying models system. Pool wrappers expose this for catalog-flavored APIs (ModelStatus, ModelConfig lookup).</p>
            </div>

            <div className="doc-section" id="method-llama-plan">
              <h4>Llama.Plan</h4>
              <pre className="code-block">
                <code>func (l *Llama) Plan(ctx context.Context, req loader.LoadRequest) (resman.PlanRequest, error)</code>
              </pre>
              <p className="doc-description">Plan implements loader.Loader.Plan for the llama backend.</p>
              <p className="doc-description">It charges the predicted VRAM and system-RAM footprints to the resman independently so MoE models — whose routed experts can live on either side depending on the runtime placement — are accounted for accurately. Charging only the GPU side silently drops the CPU-resident expert weights, producing under-counts of the real resident footprint and exposing the pool to OOM on multi-load scenarios.</p>
            </div>

            <div className="doc-section" id="method-llama-prepare">
              <h4>Llama.Prepare</h4>
              <pre className="code-block">
                <code>func (l *Llama) Prepare(ctx context.Context, req loader.LoadRequest) (any, error)</code>
              </pre>
              <p className="doc-description">Prepare resolves the model configuration once for both planning and loading.</p>
            </div>

            <div className="doc-section" id="method-llama-resolvedkronkconfig">
              <h4>Llama.ResolvedKronkConfig</h4>
              <pre className="code-block">
                <code>func (l *Llama) ResolvedKronkConfig(modelID string) (model.Config, error)</code>
              </pre>
              <p className="doc-description">ResolvedKronkConfig returns the same budgeted runtime configuration used to prepare a model for planning and loading.</p>
            </div>

            <div className="doc-section" id="method-llama-resolvedmodelconfig">
              <h4>Llama.ResolvedModelConfig</h4>
              <pre className="code-block">
                <code>func (l *Llama) ResolvedModelConfig(modelID string) (models.ModelConfig, error)</code>
              </pre>
              <p className="doc-description">ResolvedModelConfig returns the same budgeted configuration used to prepare a model for planning and loading.</p>
            </div>

            <div className="doc-section" id="method-llama-validate">
              <h4>Llama.Validate</h4>
              <pre className="code-block">
                <code>func (l *Llama) Validate(ctx context.Context, req loader.LoadRequest, _ *kronk.Kronk) error</code>
              </pre>
              <p className="doc-description">Validate checks live backend headroom after every native context has been created but before the pool publishes the handle. CUDA and HIP report runtime device memory. Metal remains advisory because GGML reports recommendedMaxWorkingSetSize rather than physical unified-memory capacity. Vulkan also remains advisory because drivers without VK_EXT_memory_budget report the whole heap as free.</p>
            </div>

            <div className="doc-section" id="method-pool-aquirecustom">
              <h4>Pool.AquireCustom</h4>
              <pre className="code-block">
                <code>func (p *Pool) AquireCustom(ctx context.Context, key string, cfg model.Config) (*kronk.Kronk, error)</code>
              </pre>
              <p className="doc-description">AquireCustom will provide a kronk API for a model using a pre-built config. This bypasses the normal catalog resolution path. The key includes the canonical model ID followed by the custom workload name.</p>
            </div>

            <div className="doc-section" id="method-pool-aquiremodel">
              <h4>Pool.AquireModel</h4>
              <pre className="code-block">
                <code>func (p *Pool) AquireModel(ctx context.Context, modelID string) (*kronk.Kronk, error)</code>
              </pre>
              <p className="doc-description">AquireModel will provide a kronk API for the specified model. If the model is not in the pool, an API for the model will be created.</p>
            </div>

            <div className="doc-section" id="method-pool-batchenginesnapshots">
              <h4>Pool.BatchEngineSnapshots</h4>
              <pre className="code-block">
                <code>func (p *Pool) BatchEngineSnapshots() []BatchEngineDetail</code>
              </pre>
              <p className="doc-description">BatchEngineSnapshots returns the latest generation scheduler state for each loaded language model. Embedding and reranking models are omitted.</p>
            </div>

            <div className="doc-section" id="method-pool-getexisting">
              <h4>Pool.GetExisting</h4>
              <pre className="code-block">
                <code>func (p *Pool) GetExisting(key string) (*kronk.Kronk, bool)</code>
              </pre>
              <p className="doc-description">GetExisting returns a pooled model if it exists, without creating one. A hit refreshes the idle timeout.</p>
            </div>

            <div className="doc-section" id="method-pool-imcsessions">
              <h4>Pool.IMCSessions</h4>
              <pre className="code-block">
                <code>func (p *Pool) IMCSessions() []IMCSessionDetail</code>
              </pre>
              <p className="doc-description">IMCSessions returns the current IMC cache entries for loaded models. It does not load models or retain session history.</p>
            </div>

            <div className="doc-section" id="method-pool-imcsystemcaches">
              <h4>Pool.IMCSystemCaches</h4>
              <pre className="code-block">
                <code>func (p *Pool) IMCSystemCaches() []IMCSystemCacheDetail</code>
              </pre>
              <p className="doc-description">IMCSystemCaches returns System cache pool entries for loaded models.</p>
            </div>

            <div className="doc-section" id="method-pool-idle">
              <h4>Pool.Idle</h4>
              <pre className="code-block">
                <code>func (p *Pool) Idle(key string) (idle, tracked bool)</code>
              </pre>
              <p className="doc-description">Idle reports whether key is cached without active streams and whether the pool still tracks it, without refreshing its idle timeout. An evicting model is tracked but not idle until restored or released.</p>
            </div>

            <div className="doc-section" id="method-pool-invalidate">
              <h4>Pool.Invalidate</h4>
              <pre className="code-block">
                <code>func (p *Pool) Invalidate(key string)</code>
              </pre>
              <p className="doc-description">Invalidate removes a single entry from the pool, triggering unload.</p>
              <p className="doc-description">This is fire-and-forget: the eviction callback runs asynchronously, so the resource manager's reservation may not be released by the time this returns. Callers that need a consistent post-eviction view of the pool should use InvalidateSync instead.</p>
            </div>

            <div className="doc-section" id="method-pool-invalidatesync">
              <h4>Pool.InvalidateSync</h4>
              <pre className="code-block">
                <code>func (p *Pool) InvalidateSync(ctx context.Context, key string) error</code>
              </pre>
              <p className="doc-description">InvalidateSync invalidates a cache entry and waits for the eviction callback to release the underlying resource manager reservation. If unloading fails, the model and reservation remain in the pool and the error is returned.</p>
            </div>

            <div className="doc-section" id="method-pool-modelconfig">
              <h4>Pool.ModelConfig</h4>
              <pre className="code-block">
                <code>func (p *Pool) ModelConfig() map[string]models.ModelConfig</code>
              </pre>
              <p className="doc-description">ModelConfig returns the loaded per-model configuration overrides.</p>
            </div>

            <div className="doc-section" id="method-pool-modelstatus">
              <h4>Pool.ModelStatus</h4>
              <pre className="code-block">
                <code>func (p *Pool) ModelStatus() ([]ModelDetail, error)</code>
              </pre>
              <p className="doc-description">ModelStatus returns information about the current models in the pool.</p>
              <p className="doc-description">The result includes both fully loaded models (entries currently in the cache) and in-flight loads (memory reservations that have not yet completed their GGUF read). The latter are returned with Status=ModelStatusLoading so BUI/observability can show them as occupying budget while still being unavailable to serve requests.</p>
              <p className="doc-description">IDs retain profiles and workload suffixes. ModelStatus treats an unreadable or malformed index as empty. If listing indexed files fails, it returns the pool details without catalog metadata alongside the error.</p>
            </div>

            <div className="doc-section" id="method-pool-resolvedkronkconfig">
              <h4>Pool.ResolvedKronkConfig</h4>
              <pre className="code-block">
                <code>func (p *Pool) ResolvedKronkConfig(modelID string) (model.Config, error)</code>
              </pre>
              <p className="doc-description">ResolvedKronkConfig returns the same budgeted runtime configuration used to prepare a model for planning and loading.</p>
            </div>

            <div className="doc-section" id="method-pool-resolvedmodelconfig">
              <h4>Pool.ResolvedModelConfig</h4>
              <pre className="code-block">
                <code>func (p *Pool) ResolvedModelConfig(modelID string) (models.ModelConfig, error)</code>
              </pre>
              <p className="doc-description">ResolvedModelConfig returns the same budgeted configuration used to prepare a model for planning and loading.</p>
            </div>

            <div className="doc-section" id="method-pool-resourcemanager">
              <h4>Pool.ResourceManager</h4>
              <pre className="code-block">
                <code>func (p *Pool) ResourceManager() *resman.Manager</code>
              </pre>
              <p className="doc-description">ResourceManager returns the pool's underlying resource manager.</p>
            </div>

            <div className="doc-section" id="method-pool-shutdown">
              <h4>Pool.Shutdown</h4>
              <pre className="code-block">
                <code>func (p *Pool) Shutdown(ctx context.Context) error</code>
              </pre>
              <p className="doc-description">Shutdown releases all apis from the pool and performs a proper unloading.</p>
            </div>
          </div>

          <div className="card" id="constants">
            <h3>Constants</h3>

            <div className="doc-section" id="const-modelstatusloaded">
              <h4>ModelStatusLoaded</h4>
              <pre className="code-block">
                <code>{`const (
	// ModelStatusLoaded means the model is fully loaded into the cache and
	// ready to serve requests.
	ModelStatusLoaded = "loaded"

	// ModelStatusLoading means the resource manager has reserved memory for
	// the model but the GGUF is still being read from disk and prepared by
	// llama.cpp. It is not yet servable.
	ModelStatusLoading = "loading"
)`}</code>
              </pre>
              <p className="doc-description">Model status values surfaced to BUI/observability.</p>
            </div>
          </div>

          <div className="card" id="variables">
            <h3>Variables</h3>

            <div className="doc-section" id="var-errmodelinuse">
              <h4>ErrModelInUse</h4>
              <pre className="code-block">
                <code>{`var ErrModelInUse = engine.ErrModelInUse`}</code>
              </pre>
              <p className="doc-description">ErrModelInUse reports that an active request prevented model eviction.</p>
            </div>

            <div className="doc-section" id="var-errnocapacity">
              <h4>ErrNoCapacity</h4>
              <pre className="code-block">
                <code>{`var ErrNoCapacity = errors.New("pool: insufficient memory budget")`}</code>
              </pre>
              <p className="doc-description">ErrNoCapacity is returned when a request's memory footprint can never fit in the configured budget on this hardware, even on an empty pool (e.g. an over-spec'd context window). It is the pool's public translation of the internal resman.ErrNoCapacity so callers can match on a pool-level sentinel without importing resman.</p>
            </div>

            <div className="doc-section" id="var-errserverbusy">
              <h4>ErrServerBusy</h4>
              <pre className="code-block">
                <code>{`var ErrServerBusy = engine.ErrServerBusy`}</code>
              </pre>
              <p className="doc-description">ErrServerBusy is returned when the pool cannot make room for a new entry because no idle pool entry is available to evict. It aliases the core sentinel so errors.Is works across both packages.</p>
            </div>
          </div>
        </div>

        <nav className="doc-sidebar">
          <div className="doc-sidebar-content">
            <div className="doc-index-section">
              <a href="#functions" className="doc-index-header">Functions</a>
              <ul>
                <li><a href="#func-humanbytes">HumanBytes</a></li>
                <li><a href="#func-isplacementoverrideerror">IsPlacementOverrideError</a></li>
                <li><a href="#func-new">New</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#types" className="doc-index-header">Types</a>
              <ul>
                <li><a href="#type-batchenginedetail">BatchEngineDetail</a></li>
                <li><a href="#type-config">Config</a></li>
                <li><a href="#type-imcsessiondetail">IMCSessionDetail</a></li>
                <li><a href="#type-imcsystemcachedetail">IMCSystemCacheDetail</a></li>
                <li><a href="#type-llama">Llama</a></li>
                <li><a href="#type-modeldetail">ModelDetail</a></li>
                <li><a href="#type-pool">Pool</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#methods" className="doc-index-header">Methods</a>
              <ul>
                <li><a href="#method-llama-display">Llama.Display</a></li>
                <li><a href="#method-llama-load">Llama.Load</a></li>
                <li><a href="#method-llama-modelconfig">Llama.ModelConfig</a></li>
                <li><a href="#method-llama-models">Llama.Models</a></li>
                <li><a href="#method-llama-plan">Llama.Plan</a></li>
                <li><a href="#method-llama-prepare">Llama.Prepare</a></li>
                <li><a href="#method-llama-resolvedkronkconfig">Llama.ResolvedKronkConfig</a></li>
                <li><a href="#method-llama-resolvedmodelconfig">Llama.ResolvedModelConfig</a></li>
                <li><a href="#method-llama-validate">Llama.Validate</a></li>
                <li><a href="#method-pool-aquirecustom">Pool.AquireCustom</a></li>
                <li><a href="#method-pool-aquiremodel">Pool.AquireModel</a></li>
                <li><a href="#method-pool-batchenginesnapshots">Pool.BatchEngineSnapshots</a></li>
                <li><a href="#method-pool-getexisting">Pool.GetExisting</a></li>
                <li><a href="#method-pool-imcsessions">Pool.IMCSessions</a></li>
                <li><a href="#method-pool-imcsystemcaches">Pool.IMCSystemCaches</a></li>
                <li><a href="#method-pool-idle">Pool.Idle</a></li>
                <li><a href="#method-pool-invalidate">Pool.Invalidate</a></li>
                <li><a href="#method-pool-invalidatesync">Pool.InvalidateSync</a></li>
                <li><a href="#method-pool-modelconfig">Pool.ModelConfig</a></li>
                <li><a href="#method-pool-modelstatus">Pool.ModelStatus</a></li>
                <li><a href="#method-pool-resolvedkronkconfig">Pool.ResolvedKronkConfig</a></li>
                <li><a href="#method-pool-resolvedmodelconfig">Pool.ResolvedModelConfig</a></li>
                <li><a href="#method-pool-resourcemanager">Pool.ResourceManager</a></li>
                <li><a href="#method-pool-shutdown">Pool.Shutdown</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#constants" className="doc-index-header">Constants</a>
              <ul>
                <li><a href="#const-modelstatusloaded">ModelStatusLoaded</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#variables" className="doc-index-header">Variables</a>
              <ul>
                <li><a href="#var-errmodelinuse">ErrModelInUse</a></li>
                <li><a href="#var-errnocapacity">ErrNoCapacity</a></li>
                <li><a href="#var-errserverbusy">ErrServerBusy</a></li>
              </ul>
            </div>
          </div>
        </nav>
      </div>
    </div>
  );
}
