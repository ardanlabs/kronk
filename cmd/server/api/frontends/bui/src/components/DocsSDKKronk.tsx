import { useEffect } from 'react';
import { useLocation } from 'react-router-dom';

export default function DocsSDKKronk() {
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
        <h2>Kronk Package</h2>
        <p>Package kronk provides support for working with models using llama.cpp via yzma.</p>
      </div>

      <div className="doc-layout">
        <div className="doc-content">
          <div className="card">
            <h3>Import</h3>
            <pre className="code-block">
              <code>import "github.com/ardanlabs/kronk/sdk/kronk"</code>
            </pre>
          </div>

          <div className="card" id="functions">
            <h3>Functions</h3>

            <div className="doc-section" id="func-autotuneconfig">
              <h4>AutoTuneConfig</h4>
              <pre className="code-block">
                <code>func AutoTuneConfig(ctx context.Context, cfg model.Config) model.Config</code>
              </pre>
              <p className="doc-description">AutoTuneConfig seeds unset settings from a hardware-aware analysis of the model and returns the resulting Config. It uses the same shared models.AutoTune logic as the model pool so the SDK and pool seed defaults identically; the only SDK-specific part is preserving all settings outside AutoTune's ownership. On failure this preview returns cfg unchanged. New checks the error before loading. Speech models resolve supported runtime limits instead of hardware-derived recommendations; speech memory-aware tuning is not supported.</p>
            </div>

            <div className="doc-section" id="func-autotuneconfigwithbudget">
              <h4>AutoTuneConfigWithBudget</h4>
              <pre className="code-block">
                <code>func AutoTuneConfigWithBudget(ctx context.Context, cfg model.Config, budget models.AutoTuneBudget) model.Config</code>
              </pre>
              <p className="doc-description">AutoTuneConfigWithBudget seeds unset settings using a stable memory budget. Like AutoTuneConfig, it returns cfg unchanged if analysis fails.</p>
            </div>

            <div className="doc-section" id="func-init">
              <h4>Init</h4>
              <pre className="code-block">
                <code>func Init(opts ...InitOption) error</code>
              </pre>
              <p className="doc-description">Init initializes the Kronk backend support. If initialization fails, subsequent calls will retry, allowing libraries to be downloaded and loaded without restarting the server. When also using Bucky or Malina, call Kronk's Init first. If either has already loaded its native library before llama.cpp, Init returns an error and the process must be restarted.</p>
            </div>

            <div className="doc-section" id="func-initialized">
              <h4>Initialized</h4>
              <pre className="code-block">
                <code>func Initialized() bool</code>
              </pre>
              <p className="doc-description">Initialized reports whether the Kronk backend has been successfully initialized. This can be used to determine if the server is running in a degraded state due to missing libraries.</p>
            </div>

            <div className="doc-section" id="func-resolveautotuneconfig">
              <h4>ResolveAutoTuneConfig</h4>
              <pre className="code-block">
                <code>func ResolveAutoTuneConfig(ctx context.Context, cfg model.Config, budget *models.AutoTuneBudget) (model.Config, error)</code>
              </pre>
              <p className="doc-description">ResolveAutoTuneConfig fills unset settings or returns an error before loading when analysis fails or the requested placement does not fit. A nil budget uses the current device snapshot.</p>
            </div>

            <div className="doc-section" id="func-setfmtloggertraceid">
              <h4>SetFmtLoggerTraceID</h4>
              <pre className="code-block">
                <code>func SetFmtLoggerTraceID(ctx context.Context, traceID string) context.Context</code>
              </pre>
              <p className="doc-description">SetFmtLoggerTraceID allows you to set a trace id in the content that can be part of the output of the FmtLogger.</p>
            </div>

            <div className="doc-section" id="func-new">
              <h4>New</h4>
              <pre className="code-block">
                <code>func New(opts ...model.Option) (*Kronk, error)</code>
              </pre>
              <p className="doc-description">New provides the ability to use models in a concurrently safe way.</p>
            </div>

            <div className="doc-section" id="func-newwithcontext">
              <h4>NewWithContext</h4>
              <pre className="code-block">
                <code>func NewWithContext(ctx context.Context, opts ...model.Option) (*Kronk, error)</code>
              </pre>
              <p className="doc-description">NewWithContext provides the ability to use models in a concurrently safe way. The context is used to support logging trace ids during model loading.</p>
            </div>
          </div>

          <div className="card" id="types">
            <h3>Types</h3>

            <div className="doc-section" id="type-incompletedetail">
              <h4>IncompleteDetail</h4>
              <pre className="code-block">
                <code>{`type IncompleteDetail struct {
	Reason string \`json:"reason"\`
}`}</code>
              </pre>
              <p className="doc-description">IncompleteDetail provides details about why a response is incomplete.</p>
            </div>

            <div className="doc-section" id="type-initoption">
              <h4>InitOption</h4>
              <pre className="code-block">
                <code>{`type InitOption func(*initOptions)`}</code>
              </pre>
              <p className="doc-description">InitOption represents options for configuring Init.</p>
            </div>

            <div className="doc-section" id="type-inputtokensdetails">
              <h4>InputTokensDetails</h4>
              <pre className="code-block">
                <code>{`type InputTokensDetails struct {
	CachedTokens int \`json:"cached_tokens"\`
}`}</code>
              </pre>
              <p className="doc-description">InputTokensDetails provides breakdown of input tokens.</p>
            </div>

            <div className="doc-section" id="type-kronk">
              <h4>Kronk</h4>
              <pre className="code-block">
                <code>{`type Kronk struct {
	// Has unexported fields.
}`}</code>
              </pre>
              <p className="doc-description">Kronk provides a concurrently safe api for using llama.cpp to access models.</p>
            </div>

            <div className="doc-section" id="type-loglevel">
              <h4>LogLevel</h4>
              <pre className="code-block">
                <code>{`type LogLevel = applog.LogLevel`}</code>
              </pre>
              <p className="doc-description">LogLevel represents the logging level.</p>
            </div>

            <div className="doc-section" id="type-logger">
              <h4>Logger</h4>
              <pre className="code-block">
                <code>{`type Logger = applog.Logger`}</code>
              </pre>
              <p className="doc-description">Logger provides a function for logging messages from different APIs.</p>
            </div>

            <div className="doc-section" id="type-outputtokensdetails">
              <h4>OutputTokensDetails</h4>
              <pre className="code-block">
                <code>{`type OutputTokensDetails struct {
	ReasoningTokens int \`json:"reasoning_tokens"\`
}`}</code>
              </pre>
              <p className="doc-description">OutputTokensDetails provides breakdown of output tokens.</p>
            </div>

            <div className="doc-section" id="type-responsecontentitem">
              <h4>ResponseContentItem</h4>
              <pre className="code-block">
                <code>{`type ResponseContentItem struct {
	Type        string   \`json:"type"\`
	Text        string   \`json:"text"\`
	Annotations []string \`json:"annotations"\`
}`}</code>
              </pre>
              <p className="doc-description">ResponseContentItem represents a content item within an output message.</p>
            </div>

            <div className="doc-section" id="type-responseerror">
              <h4>ResponseError</h4>
              <pre className="code-block">
                <code>{`type ResponseError struct {
	Code    string \`json:"code"\`
	Message string \`json:"message"\`
}`}</code>
              </pre>
              <p className="doc-description">ResponseError represents an error in the response.</p>
            </div>

            <div className="doc-section" id="type-responseformattype">
              <h4>ResponseFormatType</h4>
              <pre className="code-block">
                <code>{`type ResponseFormatType struct {
	Type        string   \`json:"type"\`
	Name        string   \`json:"name,omitempty"\`
	Description string   \`json:"description,omitempty"\`
	Schema      *model.D \`json:"schema,omitempty"\`
	Strict      *bool    \`json:"strict,omitempty"\`
}`}</code>
              </pre>
              <p className="doc-description">ResponseFormatType specifies the format type.</p>
            </div>

            <div className="doc-section" id="type-responseoutputitem">
              <h4>ResponseOutputItem</h4>
              <pre className="code-block">
                <code>{`type ResponseOutputItem struct {
	Type      string                \`json:"type"\`
	ID        string                \`json:"id"\`
	Status    string                \`json:"status,omitempty"\`
	Role      string                \`json:"role,omitempty"\`
	Content   []ResponseContentItem \`json:"content,omitempty"\`
	CallID    string                \`json:"call_id,omitempty"\`
	Name      string                \`json:"name,omitempty"\`
	Arguments *string               \`json:"arguments,omitempty"\`
	Summary   []ResponseSummaryPart \`json:"summary,omitempty"\`
}`}</code>
              </pre>
              <p className="doc-description">ResponseOutputItem represents an item in the output array. For type="message": ID, Status, Role, Content are used. For type="function_call": ID, Status, CallID, Name, Arguments are used. For type="reasoning": ID, Status, Summary are used. Arguments uses *string so function_call items always emit the field (even when empty) while message items omit it entirely.</p>
            </div>

            <div className="doc-section" id="type-responsereasoning">
              <h4>ResponseReasoning</h4>
              <pre className="code-block">
                <code>{`type ResponseReasoning struct {
	Effort  *string \`json:"effort"\`
	Summary *string \`json:"summary"\`
}`}</code>
              </pre>
              <p className="doc-description">ResponseReasoning contains reasoning configuration, not generated text.</p>
            </div>

            <div className="doc-section" id="type-responseresponse">
              <h4>ResponseResponse</h4>
              <pre className="code-block">
                <code>{`type ResponseResponse struct {
	ID               string               \`json:"id"\`
	Object           string               \`json:"object"\`
	CreatedAt        int64                \`json:"created_at"\`
	Status           string               \`json:"status"\`
	CompletedAt      *int64               \`json:"completed_at"\`
	Error            *ResponseError       \`json:"error"\`
	IncompleteDetail *IncompleteDetail    \`json:"incomplete_details"\`
	Instructions     *string              \`json:"instructions"\`
	MaxOutputTokens  *int                 \`json:"max_output_tokens"\`
	Model            string               \`json:"model"\`
	Output           []ResponseOutputItem \`json:"output"\`
	ParallelToolCall bool                 \`json:"parallel_tool_calls"\`
	PrevResponseID   *string              \`json:"previous_response_id"\`
	Reasoning        ResponseReasoning    \`json:"reasoning"\`
	Store            bool                 \`json:"store"\`
	Temperature      float64              \`json:"temperature"\`
	Text             ResponseTextFormat   \`json:"text"\`
	ToolChoice       any                  \`json:"tool_choice"\`
	Tools            []any                \`json:"tools"\`
	TopP             float64              \`json:"top_p"\`
	Truncation       string               \`json:"truncation"\`
	Usage            ResponseUsage        \`json:"usage"\`
	User             *string              \`json:"user"\`
	Metadata         map[string]any       \`json:"metadata"\`
}`}</code>
              </pre>
              <p className="doc-description">ResponseResponse represents the OpenAI Responses API response format.</p>
            </div>

            <div className="doc-section" id="type-responsestreamevent">
              <h4>ResponseStreamEvent</h4>
              <pre className="code-block">
                <code>{`type ResponseStreamEvent struct {
	Type           string               \`json:"type"\`
	SequenceNumber int                  \`json:"sequence_number"\`
	Code           *string              \`json:"code,omitempty"\`
	Message        string               \`json:"message,omitempty"\`
	Param          *string              \`json:"param,omitempty"\`
	Response       *ResponseResponse    \`json:"response,omitempty"\`
	OutputIndex    *int                 \`json:"output_index,omitempty"\`
	ContentIndex   *int                 \`json:"content_index,omitempty"\`
	SummaryIndex   *int                 \`json:"summary_index,omitempty"\`
	ItemID         string               \`json:"item_id,omitempty"\`
	Item           *ResponseOutputItem  \`json:"item,omitempty"\`
	Part           *ResponseContentItem \`json:"part,omitempty"\`
	Delta          string               \`json:"delta,omitempty"\`
	Text           string               \`json:"text,omitempty"\`
	Arguments      string               \`json:"arguments,omitempty"\`
	Name           string               \`json:"name,omitempty"\`
}`}</code>
              </pre>
              <p className="doc-description">ResponseStreamEvent represents a streaming event for the Responses API.</p>
            </div>

            <div className="doc-section" id="type-responsesummarypart">
              <h4>ResponseSummaryPart</h4>
              <pre className="code-block">
                <code>{`type ResponseSummaryPart struct {
	Type string \`json:"type"\`
	Text string \`json:"text"\`
}`}</code>
              </pre>
              <p className="doc-description">ResponseSummaryPart contains model-generated reasoning text.</p>
            </div>

            <div className="doc-section" id="type-responsetextformat">
              <h4>ResponseTextFormat</h4>
              <pre className="code-block">
                <code>{`type ResponseTextFormat struct {
	Format ResponseFormatType \`json:"format"\`
}`}</code>
              </pre>
              <p className="doc-description">ResponseTextFormat specifies the text format configuration.</p>
            </div>

            <div className="doc-section" id="type-responseusage">
              <h4>ResponseUsage</h4>
              <pre className="code-block">
                <code>{`type ResponseUsage struct {
	InputTokens        int                 \`json:"input_tokens"\`
	InputTokensDetails InputTokensDetails  \`json:"input_tokens_details"\`
	OutputTokens       int                 \`json:"output_tokens"\`
	OutputTokenDetail  OutputTokensDetails \`json:"output_tokens_details"\`
	TotalTokens        int                 \`json:"total_tokens"\`
}`}</code>
              </pre>
              <p className="doc-description">ResponseUsage contains token usage information.</p>
            </div>
          </div>

          <div className="card" id="methods">
            <h3>Methods</h3>

            <div className="doc-section" id="method-kronk-activestreams">
              <h4>Kronk.ActiveStreams</h4>
              <pre className="code-block">
                <code>func (krn *Kronk) ActiveStreams() int</code>
              </pre>
              <p className="doc-description">ActiveStreams returns the number of active streams.</p>
            </div>

            <div className="doc-section" id="method-kronk-batchenginesnapshot">
              <h4>Kronk.BatchEngineSnapshot</h4>
              <pre className="code-block">
                <code>func (krn *Kronk) BatchEngineSnapshot() (model.BatchEngineSnapshot, bool)</code>
              </pre>
              <p className="doc-description">BatchEngineSnapshot returns the latest generation scheduler state. Models used only for embeddings or reranking do not expose a batch engine.</p>
            </div>

            <div className="doc-section" id="method-kronk-chat">
              <h4>Kronk.Chat</h4>
              <pre className="code-block">
                <code>func (krn *Kronk) Chat(ctx context.Context, d model.D) (model.ChatResponse, error)</code>
              </pre>
              <p className="doc-description">Chat returns a complete chat response. Text, image and audio inputs share one model. NSeqMax sets the number of parallel sequence slots without duplicating the model weights.</p>
            </div>

            <div className="doc-section" id="method-kronk-chatstreaming">
              <h4>Kronk.ChatStreaming</h4>
              <pre className="code-block">
                <code>func (krn *Kronk) ChatStreaming(ctx context.Context, d model.D) (&lt;-chan model.ChatResponse, error)</code>
              </pre>
              <p className="doc-description">ChatStreaming streams a chat response using the same NSeqMax sequence slots as Chat. When stream_options.include_usage is true, the terminal choice is followed by a usage response with an empty Choices slice. Drain the channel to close or cancel ctx if you stop reading early. To reuse the slot immediately, wait for the channel to close after cancellation; admission is released only after the model finishes cleanup.</p>
            </div>

            <div className="doc-section" id="method-kronk-chatstreaminghttp">
              <h4>Kronk.ChatStreamingHTTP</h4>
              <pre className="code-block">
                <code>func (krn *Kronk) ChatStreamingHTTP(ctx context.Context, w http.ResponseWriter, d model.D) (model.ChatResponse, error)</code>
              </pre>
              <p className="doc-description">ChatStreamingHTTP writes a chat completion as JSON or server-sent events. It shares the model's NSeqMax sequence slots with Chat.</p>
            </div>

            <div className="doc-section" id="method-kronk-decision">
              <h4>Kronk.Decision</h4>
              <pre className="code-block">
                <code>func (krn *Kronk) Decision(ctx context.Context, req model.DecisionRequest) (model.DecisionResponse, error)</code>
              </pre>
              <p className="doc-description">Decision evaluates typed questions against shared state using a supported decision model.</p>
            </div>

            <div className="doc-section" id="method-kronk-decisionhttp">
              <h4>Kronk.DecisionHTTP</h4>
              <pre className="code-block">
                <code>func (krn *Kronk) DecisionHTTP(ctx context.Context, log Logger, w http.ResponseWriter, req model.DecisionRequest) (model.DecisionResponse, error)</code>
              </pre>
              <p className="doc-description">DecisionHTTP provides HTTP handler support for a decision call.</p>
            </div>

            <div className="doc-section" id="method-kronk-embeddings">
              <h4>Kronk.Embeddings</h4>
              <pre className="code-block">
                <code>func (krn *Kronk) Embeddings(ctx context.Context, d model.D) (model.EmbedReponse, error)</code>
              </pre>
              <p className="doc-description">Embeddings provides support to interact with an embedding model.</p>
              <p className="doc-description">Supported options in d: - input (string, []string, or []any of strings): the text or texts to embed (required) - truncate (bool): if true, truncate input to fit context window (default: false) - truncate_direction (string): "right" (default) or "left" - dimensions (int): reduce output to first N dimensions (for Matryoshka models)</p>
              <p className="doc-description">One model instance uses a shared context and sequence-batch engine. NSeqMax limits admitted requests and the number of complete inputs in each batch; QueueDepth does not multiply this admission limit. A multi-input request can span batches, and overlapping calls can share a batch. PrefillBatchSize limits combined batch tokens independently of NSeqMax. Each input must fit the context window and effective native batch limits, or use truncation.</p>
            </div>

            <div className="doc-section" id="method-kronk-embeddingshttp">
              <h4>Kronk.EmbeddingsHTTP</h4>
              <pre className="code-block">
                <code>func (krn *Kronk) EmbeddingsHTTP(ctx context.Context, log Logger, w http.ResponseWriter, d model.D) (model.EmbedReponse, error)</code>
              </pre>
              <p className="doc-description">EmbeddingsHTTP provides http handler support for an embeddings call.</p>
            </div>

            <div className="doc-section" id="method-kronk-imcsessions">
              <h4>Kronk.IMCSessions</h4>
              <pre className="code-block">
                <code>func (krn *Kronk) IMCSessions() []model.IMCSessionDetail</code>
              </pre>
              <p className="doc-description">IMCSessions returns the current state of the model's allocated IMC cache entries. An unloaded model has no sessions.</p>
            </div>

            <div className="doc-section" id="method-kronk-imcsystemcaches">
              <h4>Kronk.IMCSystemCaches</h4>
              <pre className="code-block">
                <code>func (krn *Kronk) IMCSystemCaches() []model.IMCSystemCacheDetail</code>
              </pre>
              <p className="doc-description">IMCSystemCaches returns the model's immutable System cache pool entries.</p>
            </div>

            <div className="doc-section" id="method-kronk-inputcapabilities">
              <h4>Kronk.InputCapabilities</h4>
              <pre className="code-block">
                <code>func (krn *Kronk) InputCapabilities() model.InputCapabilities</code>
              </pre>
              <p className="doc-description">InputCapabilities returns cached runtime input capabilities for the loaded model.</p>
            </div>

            <div className="doc-section" id="method-kronk-modelconfig">
              <h4>Kronk.ModelConfig</h4>
              <pre className="code-block">
                <code>func (krn *Kronk) ModelConfig() model.Config</code>
              </pre>
              <p className="doc-description">ModelConfig returns a copy of the configuration being used. This may be different from the configuration passed to New() if the model has overridden any of the settings.</p>
            </div>

            <div className="doc-section" id="method-kronk-modelid">
              <h4>Kronk.ModelID</h4>
              <pre className="code-block">
                <code>func (krn *Kronk) ModelID() string</code>
              </pre>
              <p className="doc-description">ModelID returns the identifier emitted by public inference responses.</p>
            </div>

            <div className="doc-section" id="method-kronk-modelinfo">
              <h4>Kronk.ModelInfo</h4>
              <pre className="code-block">
                <code>func (krn *Kronk) ModelInfo() model.ModelInfo</code>
              </pre>
              <p className="doc-description">ModelInfo returns the model information.</p>
            </div>

            <div className="doc-section" id="method-kronk-ready">
              <h4>Kronk.Ready</h4>
              <pre className="code-block">
                <code>func (krn *Kronk) Ready() bool</code>
              </pre>
              <p className="doc-description">Ready reports whether the handle and its inference engine accept requests. A timeout waiting for active requests leaves a healthy model ready. A terminal engine failure or failed model shutdown makes it unavailable.</p>
            </div>

            <div className="doc-section" id="method-kronk-rerank">
              <h4>Kronk.Rerank</h4>
              <pre className="code-block">
                <code>func (krn *Kronk) Rerank(ctx context.Context, d model.D) (model.RerankResponse, error)</code>
              </pre>
              <p className="doc-description">Rerank provides support to interact with a reranker model.</p>
              <p className="doc-description">Supported options in d: - query (string): the query to rank documents against (required) - documents ([]string or []any of strings): the documents to rank (required) - top_n (int): return only the top N results (optional, default: all) - return_documents (bool): include document text in results (default: false)</p>
              <p className="doc-description">One model instance uses a shared context and sequence-batch engine. NSeqMax limits admitted requests and the number of complete query-document pairs in each batch; QueueDepth does not multiply this admission limit. A request with multiple documents can span batches, and overlapping calls can share a batch. PrefillBatchSize limits combined batch tokens independently of NSeqMax. Each formatted query-document pair must fit the context window and effective native batch limits; oversized pairs are rejected rather than truncated.</p>
            </div>

            <div className="doc-section" id="method-kronk-rerankhttp">
              <h4>Kronk.RerankHTTP</h4>
              <pre className="code-block">
                <code>func (krn *Kronk) RerankHTTP(ctx context.Context, log Logger, w http.ResponseWriter, d model.D) (model.RerankResponse, error)</code>
              </pre>
              <p className="doc-description">RerankHTTP provides http handler support for a rerank call.</p>
            </div>

            <div className="doc-section" id="method-kronk-response">
              <h4>Kronk.Response</h4>
              <pre className="code-block">
                <code>func (krn *Kronk) Response(ctx context.Context, d model.D) (ResponseResponse, error)</code>
              </pre>
              <p className="doc-description">Response returns a complete Responses API result using the same NSeqMax sequence slots as Chat.</p>
            </div>

            <div className="doc-section" id="method-kronk-responsestreaming">
              <h4>Kronk.ResponseStreaming</h4>
              <pre className="code-block">
                <code>func (krn *Kronk) ResponseStreaming(ctx context.Context, d model.D) (&lt;-chan ResponseStreamEvent, error)</code>
              </pre>
              <p className="doc-description">ResponseStreaming streams Responses API events using the same NSeqMax sequence slots as Chat. Drain the channel to close or cancel ctx if you stop reading early. For immediate slot reuse, wait for the channel to close after cancellation; admission is held until model cleanup finishes.</p>
              <p className="doc-description">A response ends with response.completed, response.incomplete, or response.failed (generation failed or no finish reason; see Response.Error). Forwarding failures may instead emit an error event with a top-level Message. Closure without a terminal event means the stream was interrupted.</p>
            </div>

            <div className="doc-section" id="method-kronk-responsestreaminghttp">
              <h4>Kronk.ResponseStreamingHTTP</h4>
              <pre className="code-block">
                <code>func (krn *Kronk) ResponseStreamingHTTP(ctx context.Context, w http.ResponseWriter, d model.D) (ResponseResponse, error)</code>
              </pre>
              <p className="doc-description">ResponseStreamingHTTP writes a Responses API result as JSON or server-sent events. It shares the model's NSeqMax sequence slots with Chat. A response.failed event carries a generation failure in response.error and is a valid result, not an HTTP error. A forwarding failure may send an error event with a top-level message. That event or EOF before a terminal event returns an error wrapping ErrResponseCommitted; the stream was interrupted.</p>
            </div>

            <div className="doc-section" id="method-kronk-speech">
              <h4>Kronk.Speech</h4>
              <pre className="code-block">
                <code>func (krn *Kronk) Speech(ctx context.Context, req model.SpeechRequest) (model.SpeechResponse, error)</code>
              </pre>
              <p className="doc-description">Speech generates a complete PCM16 WAV using a speech model and matching audio decoder. The returned audio belongs to the caller; failed calls return no audio. Cancellation may wait for an in-flight native call.</p>
              <p className="doc-description">See model.SpeechRequest for input and conditioning, model.SpeechConfig for generation limits, and model.SpeechResponse for output details. Reaching the frame limit returns model.ErrSpeechLimit.</p>
            </div>

            <div className="doc-section" id="method-kronk-systeminfo">
              <h4>Kronk.SystemInfo</h4>
              <pre className="code-block">
                <code>func (krn *Kronk) SystemInfo() map[string]string</code>
              </pre>
              <p className="doc-description">SystemInfo returns system information.</p>
            </div>

            <div className="doc-section" id="method-kronk-tokenize">
              <h4>Kronk.Tokenize</h4>
              <pre className="code-block">
                <code>func (krn *Kronk) Tokenize(ctx context.Context, d model.D) (model.TokenizeResponse, error)</code>
              </pre>
              <p className="doc-description">Tokenize returns the token count for a text input.</p>
              <p className="doc-description">Supported options in d: - input (string): the text to tokenize (required) - apply_template (bool): if true, wrap input as a user message and apply the model's chat template before tokenizing (default: false) - add_generation_prompt (bool): when apply_template is true, controls whether the assistant role prefix is appended (model default, otherwise true)</p>
              <p className="doc-description">Templated counts use Chat's configured template arguments, thinking and reasoning effort for a single user message. Raw counts ignore the prefix flag.</p>
            </div>

            <div className="doc-section" id="method-kronk-tokenizehttp">
              <h4>Kronk.TokenizeHTTP</h4>
              <pre className="code-block">
                <code>func (krn *Kronk) TokenizeHTTP(ctx context.Context, log Logger, w http.ResponseWriter, d model.D) (model.TokenizeResponse, error)</code>
              </pre>
              <p className="doc-description">TokenizeHTTP provides http handler support for a tokenize call.</p>
            </div>

            <div className="doc-section" id="method-kronk-tokenizeids">
              <h4>Kronk.TokenizeIDs</h4>
              <pre className="code-block">
                <code>func (krn *Kronk) TokenizeIDs(ctx context.Context, input string) ([]int32, error)</code>
              </pre>
              <p className="doc-description">TokenizeIDs returns the model vocabulary's token IDs for non-empty input. It preserves whitespace, applies no chat template, and adds no BOS or other special tokens. Model control tokens already in input are parsed as special tokens, allowing callers to supply already-formatted Gemma text. It uses normal request admission and lifecycle handling. Cancellation is checked before and after tokenization, but cannot interrupt the native call.</p>
            </div>

            <div className="doc-section" id="method-kronk-unload">
              <h4>Kronk.Unload</h4>
              <pre className="code-block">
                <code>func (krn *Kronk) Unload(ctx context.Context) error</code>
              </pre>
              <p className="doc-description">Unload closes admission, waits for active requests to finish and releases the model. If the wait times out, admission reopens. If model shutdown fails, retry Unload with a fresh context to finish cleanup.</p>
            </div>

            <div className="doc-section" id="method-kronk-unloadifidle">
              <h4>Kronk.UnloadIfIdle</h4>
              <pre className="code-block">
                <code>func (krn *Kronk) UnloadIfIdle(ctx context.Context) (bool, error)</code>
              </pre>
              <p className="doc-description">UnloadIfIdle releases the model only when no requests or other unloads are active. It returns (false, nil) when busy and (true, nil) if cleanup already completed. A failed cleanup can be retried.</p>
            </div>
          </div>

          <div className="card" id="constants">
            <h3>Constants</h3>

            <div className="doc-section" id="const-version">
              <h4>Version</h4>
              <pre className="code-block">
                <code>{`const Version = "1.33.6-rc"`}</code>
              </pre>
              <p className="doc-description">Version contains the current version of the kronk package. Bump this in the same commit that prepares a `v&lt;X.Y.Z&gt;` release tag — CI guards the release pipeline (.github/workflows/release.yaml and docker.yml, via .github/scripts/check-version.sh) and refuses to publish a tag whose value does not match this constant.</p>
            </div>
          </div>

          <div className="card" id="variables">
            <h3>Variables</h3>

            <div className="doc-section" id="var-variable">
              <h4>Variable</h4>
              <pre className="code-block">
                <code>{`var (`}</code>
              </pre>
              <p className="doc-description">LogSilent = applog.LogSilent LogNormal = applog.LogNormal</p>
            </div>

            <div className="doc-section" id="var-discardlogger">
              <h4>DiscardLogger</h4>
              <pre className="code-block">
                <code>{`var DiscardLogger = applog.DiscardLogger`}</code>
              </pre>
              <p className="doc-description">DiscardLogger discards logging.</p>
            </div>

            <div className="doc-section" id="var-erradmissiontimeout">
              <h4>ErrAdmissionTimeout</h4>
              <pre className="code-block">
                <code>{`var ErrAdmissionTimeout = errors.New("admission timeout")`}</code>
              </pre>
              <p className="doc-description">ErrAdmissionTimeout indicates that a request could not obtain an admission permit within the configured admission timeout.</p>
            </div>

            <div className="doc-section" id="var-errmodelunavailable">
              <h4>ErrModelUnavailable</h4>
              <pre className="code-block">
                <code>{`var ErrModelUnavailable = errors.New("model is unloading or has been unloaded")`}</code>
              </pre>
              <p className="doc-description">ErrModelUnavailable indicates that the handle has closed admission for shutdown. Pool callers must acquire a fresh handle before retrying.</p>
            </div>

            <div className="doc-section" id="var-errresponsecommitted">
              <h4>ErrResponseCommitted</h4>
              <pre className="code-block">
                <code>{`var ErrResponseCommitted = errors.New("response already committed")`}</code>
              </pre>
              <p className="doc-description">ErrResponseCommitted indicates that an HTTP streaming response was already committed before the operation failed.</p>
            </div>

            <div className="doc-section" id="var-fmtlogger">
              <h4>FmtLogger</h4>
              <pre className="code-block">
                <code>{`var FmtLogger = applog.FmtLogger`}</code>
              </pre>
              <p className="doc-description">FmtLogger provides a basic logger that writes to stdout.</p>
            </div>
          </div>
        </div>

        <nav className="doc-sidebar">
          <div className="doc-sidebar-content">
            <div className="doc-index-section">
              <a href="#functions" className="doc-index-header">Functions</a>
              <ul>
                <li><a href="#func-autotuneconfig">AutoTuneConfig</a></li>
                <li><a href="#func-autotuneconfigwithbudget">AutoTuneConfigWithBudget</a></li>
                <li><a href="#func-init">Init</a></li>
                <li><a href="#func-initialized">Initialized</a></li>
                <li><a href="#func-resolveautotuneconfig">ResolveAutoTuneConfig</a></li>
                <li><a href="#func-setfmtloggertraceid">SetFmtLoggerTraceID</a></li>
                <li><a href="#func-new">New</a></li>
                <li><a href="#func-newwithcontext">NewWithContext</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#types" className="doc-index-header">Types</a>
              <ul>
                <li><a href="#type-incompletedetail">IncompleteDetail</a></li>
                <li><a href="#type-initoption">InitOption</a></li>
                <li><a href="#type-inputtokensdetails">InputTokensDetails</a></li>
                <li><a href="#type-kronk">Kronk</a></li>
                <li><a href="#type-loglevel">LogLevel</a></li>
                <li><a href="#type-logger">Logger</a></li>
                <li><a href="#type-outputtokensdetails">OutputTokensDetails</a></li>
                <li><a href="#type-responsecontentitem">ResponseContentItem</a></li>
                <li><a href="#type-responseerror">ResponseError</a></li>
                <li><a href="#type-responseformattype">ResponseFormatType</a></li>
                <li><a href="#type-responseoutputitem">ResponseOutputItem</a></li>
                <li><a href="#type-responsereasoning">ResponseReasoning</a></li>
                <li><a href="#type-responseresponse">ResponseResponse</a></li>
                <li><a href="#type-responsestreamevent">ResponseStreamEvent</a></li>
                <li><a href="#type-responsesummarypart">ResponseSummaryPart</a></li>
                <li><a href="#type-responsetextformat">ResponseTextFormat</a></li>
                <li><a href="#type-responseusage">ResponseUsage</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#methods" className="doc-index-header">Methods</a>
              <ul>
                <li><a href="#method-kronk-activestreams">Kronk.ActiveStreams</a></li>
                <li><a href="#method-kronk-batchenginesnapshot">Kronk.BatchEngineSnapshot</a></li>
                <li><a href="#method-kronk-chat">Kronk.Chat</a></li>
                <li><a href="#method-kronk-chatstreaming">Kronk.ChatStreaming</a></li>
                <li><a href="#method-kronk-chatstreaminghttp">Kronk.ChatStreamingHTTP</a></li>
                <li><a href="#method-kronk-decision">Kronk.Decision</a></li>
                <li><a href="#method-kronk-decisionhttp">Kronk.DecisionHTTP</a></li>
                <li><a href="#method-kronk-embeddings">Kronk.Embeddings</a></li>
                <li><a href="#method-kronk-embeddingshttp">Kronk.EmbeddingsHTTP</a></li>
                <li><a href="#method-kronk-imcsessions">Kronk.IMCSessions</a></li>
                <li><a href="#method-kronk-imcsystemcaches">Kronk.IMCSystemCaches</a></li>
                <li><a href="#method-kronk-inputcapabilities">Kronk.InputCapabilities</a></li>
                <li><a href="#method-kronk-modelconfig">Kronk.ModelConfig</a></li>
                <li><a href="#method-kronk-modelid">Kronk.ModelID</a></li>
                <li><a href="#method-kronk-modelinfo">Kronk.ModelInfo</a></li>
                <li><a href="#method-kronk-ready">Kronk.Ready</a></li>
                <li><a href="#method-kronk-rerank">Kronk.Rerank</a></li>
                <li><a href="#method-kronk-rerankhttp">Kronk.RerankHTTP</a></li>
                <li><a href="#method-kronk-response">Kronk.Response</a></li>
                <li><a href="#method-kronk-responsestreaming">Kronk.ResponseStreaming</a></li>
                <li><a href="#method-kronk-responsestreaminghttp">Kronk.ResponseStreamingHTTP</a></li>
                <li><a href="#method-kronk-speech">Kronk.Speech</a></li>
                <li><a href="#method-kronk-systeminfo">Kronk.SystemInfo</a></li>
                <li><a href="#method-kronk-tokenize">Kronk.Tokenize</a></li>
                <li><a href="#method-kronk-tokenizehttp">Kronk.TokenizeHTTP</a></li>
                <li><a href="#method-kronk-tokenizeids">Kronk.TokenizeIDs</a></li>
                <li><a href="#method-kronk-unload">Kronk.Unload</a></li>
                <li><a href="#method-kronk-unloadifidle">Kronk.UnloadIfIdle</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#constants" className="doc-index-header">Constants</a>
              <ul>
                <li><a href="#const-version">Version</a></li>
              </ul>
            </div>
            <div className="doc-index-section">
              <a href="#variables" className="doc-index-header">Variables</a>
              <ul>
                <li><a href="#var-variable">Variable</a></li>
                <li><a href="#var-discardlogger">DiscardLogger</a></li>
                <li><a href="#var-erradmissiontimeout">ErrAdmissionTimeout</a></li>
                <li><a href="#var-errmodelunavailable">ErrModelUnavailable</a></li>
                <li><a href="#var-errresponsecommitted">ErrResponseCommitted</a></li>
                <li><a href="#var-fmtlogger">FmtLogger</a></li>
              </ul>
            </div>
          </div>
        </nav>
      </div>
    </div>
  );
}
